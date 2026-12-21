package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// restartPolicy makes running previews, live and review, come back after a reboot; devkit stop
// still keeps them stopped. Services may override it, e.g. a one-shot seed service with restart: "no".
func restartPolicy(service map[string]any) {
	if _, ok := service["restart"]; !ok {
		service["restart"] = "unless-stopped"
	}
}

// up starts a saved preview, bringing previews saved by older versions up to date: it adds the
// restart policy, and unpins routers from the single entrypoint Traefik had before proxy.listen.
func up(path string) error {
	if err := initialBuildGuard(path); err != nil {
		return err
	}
	saved, err := readCompose(path)
	if err != nil {
		return err
	}
	services := object(saved, "services")
	missing, changed := false, false
	for _, s := range services {
		service := asObject(s)
		labels := object(service, "labels")
		if _, has := service["restart"]; !has && str(labels, "devkit.mode") != "" {
			missing = true
		}
		for key, value := range labels {
			if strings.HasPrefix(key, "traefik.http.routers.") && strings.HasSuffix(key, ".entrypoints") && value == "websecure" {
				delete(labels, key)
				changed = true
			}
		}
	}
	if missing {
		for _, s := range services {
			restartPolicy(asObject(s))
		}
	}
	if missing || changed {
		if err := writeCompose(path, saved); err != nil {
			return err
		}
	}
	return composeUp(path, saved)
}

// composeUp starts a rendered preview and waits for its health checks, as long as its web service's
// devkit.wait-timeout label allows (default 120 seconds).
// hasBuild reports whether any service of a rendered Compose project builds its image.
func hasBuild(project map[string]any) bool {
	for _, s := range object(project, "services") {
		if truthy(asObject(s)["build"]) {
			return true
		}
	}
	return false
}

func composeUp(path string, project map[string]any) error {
	timeout := "120"
	for _, s := range object(project, "services") {
		if t := str(object(asObject(s), "labels"), "devkit.wait-timeout"); t != "" {
			timeout = t
		}
	}
	return composeRun(path, "up", "-d", "--wait", "--wait-timeout", timeout)
}

var composeRun = func(path string, args ...string) error {
	dir := filepath.Dir(path)
	_, err := runCommand(append([]string{"docker", "compose", "--project-directory", dir,
		"-f", path, "-p", filepath.Base(dir)}, args...), runOpts{})
	return err
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, _ := strings.Cut(env[i], "="); k == key {
			return v
		}
	}
	return ""
}

func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func resolve(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	abs, _ := filepath.Abs(path)
	return abs
}

var render = func(root string, cfg projectConfig, mode string, env []string, metadata map[string]string) (map[string]any, error) {
	filename := cfg.Compose[mode]
	if filename == "" {
		filename = "compose." + mode + ".yaml"
	}
	source := resolve(filepath.Join(root, filename))
	if !within(source, resolve(root)) {
		return nil, fail("Compose file must be inside the worktree.")
	}
	preview := envValue(env, "DEVKIT_PREVIEW")
	out, err := runCommand([]string{"docker", "compose", "--project-directory", root, "-f", source,
		"-p", preview, "config", "--format", "json"}, runOpts{dir: root, env: env, capture: true})
	if err != nil {
		return nil, err
	}
	result, err := decodeObject([]byte(out))
	if err != nil {
		return nil, err
	}
	return decorateCompose(result, cfg, mode, env, metadata)
}

func decorateCompose(result map[string]any, cfg projectConfig, mode string, env []string, metadata map[string]string) (map[string]any, error) {
	preview := envValue(env, "DEVKIT_PREVIEW")
	if err := validateComposeStructure(result, cfg, mode, preview); err != nil {
		return nil, err
	}
	services := object(result, "services")
	web := cfg.webService()
	for _, value := range services {
		service := asObject(value)
		restartPolicy(service)
		labels := ensureObject(service, "labels")
		for k, v := range metadata {
			labels[k] = v
		}
		labels["traefik.enable"] = "false"
	}
	if err := exposeMedia(services, cfg.MediaPorts, env); err != nil {
		return nil, err
	}
	ensureObject(result, "networks")["proxy"] = map[string]any{"external": true, "name": "devkit-proxy"}
	host := envValue(env, "DEVKIT_HOST")
	front := asObject(services[web])
	expose(front, preview, preview, fmt.Sprintf("Host(`%s`)", host), cfg.webPort())
	object(front, "labels")["devkit.web"] = "true"
	if cfg.WaitTimeout != nil {
		object(front, "labels")["devkit.wait-timeout"] = fmt.Sprint(cfg.WaitTimeout)
	}
	for i, r := range cfg.Routes {
		service := asObject(services[r.Service])
		rule := fmt.Sprintf("Host(`%s`)", host)
		if r.Subdomains {
			rule = fmt.Sprintf("HostRegexp(`^[a-z0-9-]+\\.%s$`)", regexp.QuoteMeta(host))
		}
		if len(r.Paths) > 0 {
			prefixes := make([]string, len(r.Paths))
			for j, p := range r.Paths {
				prefixes[j] = fmt.Sprintf("PathPrefix(`%s`)", p)
			}
			rule += " && (" + strings.Join(prefixes, " || ") + ")"
		}
		router := fmt.Sprintf("%s-route%d", preview, i+1)
		expose(service, router, preview+"-"+r.Service+"-"+r.port(), rule, r.port())
		labels := object(service, "labels")
		if labels["devkit.web"] == nil {
			labels["devkit.web"] = "false"
		}
		if r.Subdomains {
			// The host's wildcard certificate covers one level below DEV_DOMAIN only; this one covers the preview's subdomains.
			labels["traefik.http.routers."+router+".tls.certresolver"] = "dns"
			labels["traefik.http.routers."+router+".tls.domains[0].main"] = host
			labels["traefik.http.routers."+router+".tls.domains[0].sans"] = "*." + host
		}
	}
	if mode == "review" {
		out, err := capture("docker", "image", "inspect", envValue(env, "DEVKIT_IMAGE"))
		if err != nil {
			return nil, err
		}
		var images []struct {
			ID string `json:"Id"`
		}
		if err := json.Unmarshal([]byte(out), &images); err != nil || len(images) == 0 {
			return nil, fail("Could not inspect the built image %s.", envValue(env, "DEVKIT_IMAGE"))
		}
		// Run precisely the built web image even if its convenient tag is later changed.
		front["image"] = images[0].ID
		front["pull_policy"] = "never"
		object(front, "labels")["devkit.image"] = images[0].ID
	}
	return result, nil
}

// expose puts a service on the proxy network and adds a Traefik router (and its service) to it.
func expose(service map[string]any, router, target, rule, port string) {
	ensureObject(service, "networks")["proxy"] = nil
	labels := object(service, "labels")
	for k, v := range map[string]string{
		"traefik.enable": "true", "traefik.docker.network": "devkit-proxy",
		"traefik.http.routers." + router + ".rule":                      rule,
		"traefik.http.routers." + router + ".tls":                       "true",
		"traefik.http.routers." + router + ".service":                   target,
		"traefik.http.services." + target + ".loadbalancer.server.port": port,
	} {
		labels[k] = v
	}
}

func preparePreview(mode, ref string) (err error) {
	root, common, err := repository()
	if err != nil {
		return err
	}
	if os.Getenv("DEVKIT_BY") == "dashboard" && !knownGitCheckout(root) {
		return fail("The preview checkout is no longer registered with devkit.")
	}
	source := root
	cfg, err := loadConfig(root)
	if err != nil {
		return err
	}
	if ref == "" {
		ref = "HEAD"
	}
	commit, err := git(root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return err
	}
	branch, identity := "", commit
	if mode == "live" {
		if branch, identity, err = liveIdentity(root); err != nil {
			return err
		}
	}
	// A review is named after the current branch when the commit is on it; one commit has one review.
	label := branch
	if mode == "review" && exec.Command("git", "-C", root, "merge-base", "--is-ancestor", commit, "HEAD").Run() == nil {
		if label, _, err = liveIdentity(root); err != nil {
			return err
		}
	}
	saved, err := savedPreviews(common)
	if err != nil {
		return err
	}
	name := findSaved(saved, cfg.Project, mode, identity)
	if name == "" {
		// Missing or changed labels must not turn a pending retry into a
		// second allocation under a clash name.
		if mode == "live" {
			base := previewName(cfg.Project, mode, label, commit, identity)
			for _, id := range []string{base, clashName(base, common, identity, mode), legacyName(cfg.Project, identity, mode)} {
				if labels, exists := saved[id]; exists && labels == nil {
					return fail("Preview %s has conflicting saved source labels.", id)
				}
				pending, err := pendingInitialBuild(filepath.Join(runDir(common, id), "compose.json"))
				if err != nil || (pending != nil && pending.Identity == identity && pending.Project == cfg.Project) {
					return initialBuildConflict()
				}
			}
		}
		if name, err = newPreviewName(common, cfg.Project, mode, label, commit, identity); err != nil {
			return err
		}
	}
	unlock, err := lockPreview(name)
	if err != nil {
		return err
	}
	defer unlock()
	if err := previewRecoveryGuard(name, "live"); err != nil {
		return err
	}
	saved, err = savedPreviews(common)
	if err != nil {
		return err
	}
	if labels, exists := saved[name]; exists && labels == nil {
		return fail("Preview %s has conflicting saved source labels.", name)
	}
	state := runDir(common, name)
	path := filepath.Join(state, "compose.json")
	if err := assertOwner(name, common); err != nil {
		return err
	}
	pending, err := pendingInitialBuild(path)
	if err != nil {
		return err
	}
	if pending != nil {
		if mode != "live" || pending.Worktree != root || pending.Project != cfg.Project || pending.Identity != identity {
			return initialBuildConflict()
		}
		if err := finishInitialBuild(path, pending); err != nil {
			return err
		}
	}
	exists := isFile(path)
	previous := ""
	if exists {
		previous = saved[name]["devkit.worktree"]
	}
	if mode == "live" && previous != "" && previous != root {
		inventory, err := gcEvidence(root, common)
		if err != nil {
			return err
		}
		if _, state := gcSourceState(saved[name], inventory); state != sourceRemoved {
			return fail("Cannot rebind preview %s without confirming removal of worktree %s.", name, previous)
		}
		// The branch moved to a new worktree: re-render the source mount, keep the data volumes.
		fmt.Fprintf(os.Stderr, "Rebinding %s from removed worktree %s.\n", name, previous)
	} else if exists {
		// Resume the saved model without re-rendering or reallocating ports.
		if err := up(path); err != nil {
			return err
		}
		project, err := readCompose(path)
		if err != nil {
			return err
		}
		for _, s := range object(project, "services") {
			if url := str(object(asObject(s), "labels"), "devkit.url"); url != "" {
				fmt.Fprintln(stdout, url)
				break
			}
		}
		record(event{Action: mode, Preview: name, Worktree: source, Detail: "resumed", OK: true})
		return nil
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(state, 0o700); err != nil {
		return err
	}
	checkout := ""
	defer func() {
		if checkout == "" {
			return
		}
		if _, statErr := os.Stat(checkout); statErr == nil {
			// Never force removal of an altered worktree.
			if _, rmErr := runCommand([]string{"git", "--git-dir", common, "worktree", "remove", checkout}, runOpts{}); rmErr != nil && err == nil {
				err = rmErr
			}
		}
	}()
	if mode == "review" {
		target := filepath.Join(common, "devkit", "checkouts", name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if _, statErr := os.Stat(target); !errors.Is(statErr, fs.ErrNotExist) {
			return fail("Review checkout already exists: %s. Inspect it before retrying.", target)
		}
		if _, err := runCommand([]string{"git", "-C", root, "worktree", "add", "--detach", target, commit}, runOpts{}); err != nil {
			return err
		}
		checkout = target
		atCommit, err := loadConfig(checkout)
		if err != nil {
			return err
		}
		if atCommit.Project != cfg.Project {
			return fail("Selected commit has a different project name.")
		}
		cfg, root = atCommit, checkout
	}
	dom, err := domain()
	if err != nil {
		return err
	}
	host := name + "." + dom
	env := withEnv(os.Environ(), map[string]string{
		"DEVKIT_PREVIEW": name, "DEVKIT_HOST": host, "DEVKIT_URL": "https://" + host,
		"DEVKIT_COMMIT": commit, "DEVKIT_MODE": mode, "DEVKIT_IMAGE": "devkit/" + cfg.Project + ":" + commit,
		"COMPOSE_PROJECT_NAME": name,
	})
	metadata := map[string]string{
		managedLabel: "true", "devkit.preview": name, "devkit.mode": mode,
		"devkit.project": cfg.Project, "devkit.repository": common,
		"devkit.commit": commit, "devkit.branch": branch, "devkit.worktree": source,
		"devkit.identity": identity, "devkit.url": "https://" + host,
	}
	if mode == "review" {
		if _, err := hook(root, cfg, "prepare", env); err != nil {
			return err
		}
		if _, err := hook(root, cfg, "check", env); err != nil {
			return err
		}
		status, err := git(root, "status", "--porcelain", "--untracked-files=all")
		if err != nil {
			return err
		}
		if status != "" {
			return fail("prepare/check changed the review checkout. Keep build inputs committed.")
		}
		built, err := hook(root, cfg, "build", env)
		if err != nil {
			return err
		}
		if !built {
			return fail("devkit.json has no build hook; review needs one to produce $DEVKIT_IMAGE.")
		}
	} else if _, err := hook(root, cfg, "prepare", env); err != nil {
		return err
	}
	var active share
	var shared bool
	if previous != "" {
		if active, shared, err = shareFor(name); err != nil {
			return err
		}
	}
	var resolved map[string]any
	if shared {
		fmt.Fprintf(os.Stderr, "Preview %s is publicly shared. Verifying the existing share before rebinding.\n", name)
		resolved, err = rebindSharedPreview(root, cfg, env, metadata, path, active)
	} else {
		resolved, err = savePreviewCompose(root, cfg, mode, env, metadata, path)
	}
	if err != nil {
		return err
	}
	// Shared rebinds build before publication. For new previews (including
	// reused names with stale images), finish the pending build before startup.
	if !shared && hasBuild(resolved) {
		pending, err := pendingInitialBuild(path)
		if err != nil {
			return err
		}
		if err := finishInitialBuild(path, pending); err != nil {
			return err
		}
	}
	if err := composeUp(path, resolved); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "https://"+host)
	fmt.Fprintf(stdout, "preview=%s mode=%s commit=%s\n", name, mode, commit)
	detail := "created at " + shortID(commit)
	if previous != "" {
		detail = "moved from removed worktree " + previous
	} else if mode == "review" {
		detail = "built " + shortID(commit)
	}
	record(event{Action: mode, Preview: name, Worktree: source, Detail: detail, OK: true})
	return nil
}

var destroyPreview = func(path string) error { return destroyPreviewWith(path, composeRun) }

func destroyPreviewWith(path string, run func(string, ...string) error) error {
	return (previewCleanup{run: run}).destroy(context.Background(), path)
}

func (op previewCleanup) destroy(ctx context.Context, path string) error {
	pending, err := pendingInitialBuild(path)
	if err != nil {
		return previewCleanupBlocked{err}
	}
	if err := op.execute(ctx, path, "destroy"); err != nil {
		return err
	}
	if pending != nil {
		current, err := pendingInitialBuild(path)
		if err != nil || current == nil || *current != *pending {
			return initialBuildConflict()
		}
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	if pending != nil {
		if err := os.Remove(initialBuildPath(path)); err != nil {
			return err
		}
	}
	if err := releaseMediaPorts(path); err != nil {
		return err
	}
	return os.Remove(filepath.Dir(path))
}

var previewID = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

func lifecycle(action, name string) error {
	root, common, err := repository()
	if err != nil {
		return err
	}
	if name == "" {
		if name, err = currentPreview(root, common); err != nil {
			return err
		}
	} else if !previewID.MatchString(name) {
		return fail("Use an exact preview ID from devkit ls.")
	}
	unlock, err := lockPreview(name)
	if err != nil {
		return err
	}
	defer unlock()
	if err := previewRecoveryGuard(name, action); err != nil {
		return err
	}
	if err := assertOwner(name, common); err != nil {
		return err
	}
	path := filepath.Join(runDir(common, name), "compose.json")
	if !isFile(path) {
		return fail("No saved preview configuration in this repository.")
	}
	op, opErr := loadRebuildOperation(name)
	if opErr != nil {
		return opErr
	}
	recovering := op != nil && op.Phase != "complete"
	if action != "start" && !recovering {
		// A stopped or destroyed preview must not stay public.
		if err := unshareIfShared(name); err != nil {
			failed("unshare", name, err)
			if _, remoteOnly := err.(remoteShareFailure); !remoteOnly {
				return err
			}
			fmt.Fprintf(os.Stderr, "devkit: %v\n", err)
		}
	}
	switch action {
	case "stop":
		err = (previewCleanup{run: composeRun}).execute(context.Background(), path, "stop")
		if err == nil {
			err = recordRecoveryStop(name)
		}
	case "start":
		err = up(path)
	default:
		err = destroyPreview(path)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %s\n", action, name)
	happened(action, name, "")
	return nil
}

// liveHead is the current commit of a live preview's worktree; its code is the worktree, not the start commit.
func liveHead(labels map[string]string, treesByRepo map[string][]worktree) string {
	repo := labels["devkit.repository"]
	if labels["devkit.mode"] != "live" || repo == "" {
		return ""
	}
	if _, ok := treesByRepo[repo]; !ok {
		trees, _ := worktreesOf(repo)
		treesByRepo[repo] = trees
	}
	path, exists, ok := sourceWorktree(labels, treesByRepo[repo])
	if !ok || !exists {
		return ""
	}
	head, _ := git(path, "rev-parse", "HEAD")
	return head
}

func listing() error {
	containers, err := dockerContainers()
	if err != nil {
		return err
	}
	seen, trees := map[string]bool{}, map[string][]worktree{}
	fmt.Fprintln(stdout, "PREVIEW\tMODE\tSTATUS\tCOMMIT\tURL")
	for _, c := range containers {
		labels := c.Config.Labels
		if !isWeb(labels) || seen[labels["devkit.preview"]] {
			continue
		}
		seen[labels["devkit.preview"]] = true
		commit := liveHead(labels, trees)
		if commit == "" {
			commit = labels["devkit.commit"]
		}
		fmt.Fprintln(stdout, strings.Join([]string{labels["devkit.preview"], labels["devkit.mode"],
			containerStatus(c.State), commit[:min(12, len(commit))], labels["devkit.url"]}, "\t"))
	}
	return nil
}

func publish(ref string) error {
	root, common, err := repository()
	if err != nil {
		return err
	}
	cfg, err := loadConfig(root)
	if err != nil {
		return err
	}
	commit, err := git(root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return err
	}
	saved, err := savedPreviews(common)
	if err != nil {
		return err
	}
	name := findSaved(saved, cfg.Project, "review", commit)
	if name == "" {
		return fail("Build a local review first. publish requires its existing reviewed image.")
	}
	containers, err := containersFor(name)
	if err != nil {
		return err
	}
	var images []string
	for _, c := range containers {
		if image := c.Config.Labels["devkit.image"]; image != "" {
			images = append(images, image)
		}
	}
	if len(images) != 1 {
		return fail("Build a local review first. publish requires its existing reviewed image.")
	}
	if err := assertOwner(name, common); err != nil {
		return err
	}
	env := withEnv(os.Environ(), map[string]string{
		"DEVKIT_COMMIT": commit, "DEVKIT_IMAGE_ID": images[0], "DEVKIT_PREVIEW": name})
	// An explicit per-project adapter owns registry and Dokploy configuration.
	published, err := hook(root, cfg, "publish", env)
	if err != nil {
		return err
	}
	if !published {
		return fail("Team publishing is not configured: add a publish hook to devkit.json.")
	}
	happened("publish", name, "commit "+shortID(commit))
	return nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// execLive runs a command in a live preview container (the web service's by default) and returns its exit code.
func execLive(service string, command []string) (int, error) {
	id, err := verifiedExecTarget(service)
	if err != nil {
		return 1, err
	}
	// Run as the host user so files written into the bind-mounted source stay yours.
	args := []string{"exec", "-i", "-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())}
	if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		args = append(args, "-t")
	}
	cmd := exec.Command("docker", append(append(args, id), command...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

// validateComposeStructure is pure; launch and inspection share ownership constraints.
func validateComposeStructure(result map[string]any, cfg projectConfig, mode, preview string) error {
	services := object(result, "services")
	web := cfg.webService()
	if _, ok := services[web]; !ok {
		return fail("Compose file has no %q web service.", web)
	}
	for _, name := range sortedKeys(services) {
		service := asObject(services[name])
		if truthy(service["container_name"]) || truthy(service["ports"]) || truthy(service["network_mode"]) {
			return fail("Task services must not set container_name, published ports, or network_mode.")
		}
		if mode == "review" {
			bind := false
			volumes, _ := service["volumes"].([]any)
			for _, v := range volumes {
				bind = bind || str(asObject(v), "type") == "bind"
			}
			// Compose mounts referenced local config and secret files as binds.
			// The detached checkout disappears as soon as review finishes.
			for _, kind := range []string{"configs", "secrets"} {
				refs, _ := service[kind].([]any)
				for _, ref := range refs {
					source := str(asObject(ref), "source")
					bind = bind || str(object(object(result, kind), source), "file") != ""
				}
			}
			if truthy(service["build"]) || bind {
				return fail("Review services must use built images and must not bind-mount host files.")
			}
		}
	}
	for _, v := range object(result, "volumes") {
		volume := asObject(v)
		if truthy(volume["external"]) || !strings.HasPrefix(str(volume, "name"), preview+"_") {
			return fail("Task volumes must be Compose-scoped; shared/external volumes are not allowed.")
		}
	}
	for key, n := range object(result, "networks") {
		network := asObject(n)
		if key != "proxy" && (truthy(network["external"]) || !strings.HasPrefix(str(network, "name"), preview+"_")) {
			return fail("Only the proxy network may be shared between previews.")
		}
	}
	for _, r := range cfg.Routes {
		if _, ok := services[r.Service]; !ok {
			return fail("Compose file has no %q service for a route in devkit.json.", r.Service)
		}
	}
	return nil
}
