package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type worktreeInfo struct {
	StatusUnavailable bool   `json:"status_unavailable,omitempty"`
	Head              string `json:"head"`
	Changes           int    `json:"changes"`
	Upstream          string `json:"upstream"`
	Ahead             int    `json:"ahead"`
	Behind            int    `json:"behind"`
	Subject           string `json:"subject"`
	Committed         *int64 `json:"committed"`
}

func unavailableStatus() worktreeInfo {
	return worktreeInfo{StatusUnavailable: true, Subject: "Git status unavailable"}
}

// readWorktreeState reads the current commit, uncommitted changes, upstream distance and last commit of one worktree.
func readWorktreeState(ctx context.Context, path string) (worktreeInfo, error) {
	var state worktreeInfo
	out, err := dashboardGit(ctx, path, "status", "--porcelain=v2", "--branch", "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return state, err
	}
	if !strings.HasPrefix(out, "# branch.oid ") {
		return state, fail("Incomplete Git status.")
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		switch {
		case strings.HasPrefix(line, "# branch.oid ") && len(fields) > 2:
			if fields[2] != "(initial)" {
				state.Head = fields[2]
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			state.Upstream = strings.SplitN(line, " ", 3)[2]
		case strings.HasPrefix(line, "# branch.ab ") && len(fields) > 3:
			state.Ahead, _ = strconv.Atoi(strings.TrimPrefix(fields[2], "+"))
			behind, _ := strconv.Atoi(fields[3])
			state.Behind = -behind
		case line != "" && !strings.HasPrefix(line, "#"):
			state.Changes++
		}
	}
	if state.Head != "" {
		out, err := dashboardGit(ctx, path, "log", "-1", "--format=%ct%x00%s", state.Head)
		if err != nil {
			return state, err
		}
		committed, subject, ok := strings.Cut(out, "\x00")
		t, err := strconv.ParseInt(committed, 10, 64)
		if err != nil || !ok {
			return state, fail("Incomplete Git commit details.")
		}
		state.Committed, state.Subject = &t, subject
	}
	return state, nil
}

// commitsBetween counts the commits head has that base lacks; nil if either is unknown.
func commitsBetween(ctx context.Context, root, base, head string) *int {
	if base == "" || head == "" {
		return nil
	}
	count := 0
	if base != head {
		out, err := dashboardGit(ctx, root, "rev-list", "--count", base+".."+head)
		if err != nil {
			return nil
		}
		if count, err = strconv.Atoi(out); err != nil {
			return nil
		}
	}
	return &count
}

// watchedRepositories finds repositories in the projects directory and harness worktree glob.
func watchedRepositories() []string {
	return watchedRepositoriesWith(func(root string) (string, error) {
		return git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	})
}

func watchedRoots() []string {
	cfg, err := loadHostConfig()
	if err != nil {
		return nil
	}
	trees, _ := projectDirectories(cfg)
	trees = append(trees, cfg.VMProjects...)
	if cfg.Harness != nil && cfg.Harness.Worktrees != "" {
		watched, _ := filepath.Glob(expandHome(cfg.Harness.Worktrees))
		trees = append(trees, watched...)
	}
	sort.Strings(trees)
	for i, tree := range trees {
		trees[i] = resolve(expandHome(tree))
	}
	return trees
}

func watchedRepositoriesWith(commonDir func(string) (string, error)) []string {
	var found []string
	for _, tree := range watchedRoots() {
		if _, err := os.Stat(filepath.Join(tree, ".git")); err == nil {
			if common, err := commonDir(tree); err == nil {
				found = append(found, common)
			}
		}
	}
	return found
}

type service struct {
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Web     bool     `json:"web"`
	ID      string   `json:"id"`
	Image   string   `json:"image"`
	Ports   []port   `json:"ports"`
	URLs    []string `json:"urls"`
	Started *string  `json:"started"`
}

type shareView struct {
	URL     string `json:"url"`
	Host    string `json:"host"`
	Expires string `json:"expires"`
	Fixed   bool   `json:"fixed"`
}

type preview struct {
	Name          string     `json:"name"`
	Mode          string     `json:"mode"`
	Project       string     `json:"project"`
	Branch        string     `json:"branch"`
	Commit        string     `json:"commit"`
	Worktree      string     `json:"worktree"`
	URL           string     `json:"url"`
	Repository    string     `json:"repository"`
	Services      []service  `json:"services"`
	Status        string     `json:"status"`
	Started       *string    `json:"started"`
	Head          *string    `json:"head"`
	Changes       *int       `json:"changes"`
	Behind        *int       `json:"behind"`
	SourceBranch  *string    `json:"source_branch"`
	Share         *shareView `json:"share"`
	statusFromWeb bool
}

type orphan struct {
	Name     string `json:"name"`
	Mode     string `json:"mode"`
	Worktree string `json:"worktree"`
}

type worktreeRow struct {
	Path     string   `json:"path"`
	Branch   string   `json:"branch"`
	Previews []string `json:"previews"`
	worktreeInfo
}

type repositoryRow struct {
	Path      string        `json:"path"`
	Orphans   []orphan      `json:"orphans"`
	Worktrees []worktreeRow `json:"worktrees"`
}

type overviewData struct {
	Warnings     []string        `json:"warnings,omitempty"`
	Previews     []*preview      `json:"previews"`
	Repositories []repositoryRow `json:"repositories"`
	Host         any             `json:"host"`
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func startedAt(state containerState) *string {
	if !state.Running {
		return nil
	}
	started := state.StartedAt
	return &started
}

// overview gathers everything the web overview shows, read live from Docker labels and Git.
func (d *dashboardReads) overview(ctx context.Context) (overviewData, error) {
	rows, err := d.host(ctx)
	containers := managedContainers(rows)
	if err != nil {
		return overviewData{}, err
	}
	previews := map[string]*preview{}
	for _, c := range containers {
		labels := c.Config.Labels
		name := labels["devkit.preview"]
		if name == "" {
			continue
		}
		p := previews[name]
		if p == nil {
			p = &preview{Name: name, Mode: orDefault(labels["devkit.mode"], "?"), Project: orDefault(labels["devkit.project"], "?"),
				Branch: labels["devkit.branch"], Commit: labels["devkit.commit"], Worktree: labels["devkit.worktree"],
				URL: labels["devkit.url"], Repository: labels["devkit.repository"], Services: []service{}}
			previews[name] = p
		}
		status := containerStatus(c.State)
		web := isWeb(labels)
		if s, ok := shareOf(c); ok {
			p.Share = &shareView{s.URL, s.Host, s.Expires.Format(time.RFC3339), s.Fixed}
		}
		serviceLabel := orDefault(labels["com.docker.compose.service"], labels["devkit.service"])
		p.Services = append(p.Services, service{Name: orDefault(serviceLabel, "?"), Status: status,
			Web: web, ID: c.ID[:min(12, len(c.ID))], Image: c.Config.Image, Ports: containerPorts(c), URLs: routeURLs(c.Config.Labels),
			Started: startedAt(c.State)})
		if web {
			// The web container speaks for the preview, whichever container Docker listed first.
			p.Status, p.Started, p.statusFromWeb = status, startedAt(c.State), true
			p.Branch, p.Commit, p.Worktree, p.URL = labels["devkit.branch"], labels["devkit.commit"], labels["devkit.worktree"], labels["devkit.url"]
		}
	}
	commons := map[string]bool{}
	for _, p := range previews {
		if p.Repository != "" {
			commons[p.Repository] = true
		}
	}
	incomplete := false
	for _, common := range watchedRepositoriesWith(func(root string) (string, error) {
		path, err := d.common(ctx, root)
		incomplete = incomplete || err != nil
		return path, err
	}) {
		commons[common] = true
	}
	repos := []repositoryRow{}
	for _, common := range sortedKeys(commons) {
		display, inventoryErr := d.inventory(ctx, common)
		incomplete = incomplete || inventoryErr != nil || display.incomplete
		trees := display.visible
		inventory, inventoryErr := display.evidence.verifyRegistrations(common)
		incomplete = incomplete || inventoryErr != nil
		states := map[string]worktreeInfo{}
		for _, t := range trees {
			state, err := d.state(ctx, t.Path)
			if err != nil {
				incomplete = true
				state = unavailableStatus()
			}
			states[t.Path] = state
		}
		saved, _ := savedPreviews(common)
		orphans := []orphan{}
		for _, name := range sortedKeys(saved) {
			labels := saved[name]
			if path, state := gcSourceState(labels, inventory); state == sourceRemoved && gcContainersAgree(name, common, labels, inventory, containers) {
				orphans = append(orphans, orphan{name, orDefault(labels["devkit.mode"], "?"), path})
			}
		}
		byTree := map[string][]string{}
		for _, name := range sortedKeys(previews) {
			p := previews[name]
			if p.Repository != common {
				continue
			}
			path, exists, ok := sourceWorktree(map[string]string{
				"devkit.worktree": p.Worktree, "devkit.mode": p.Mode, "devkit.branch": p.Branch}, trees)
			if !ok || !exists {
				continue
			}
			byTree[path] = append(byTree[path], p.Name)
			state := states[path]
			branch, _ := branchOf(trees, path)
			p.SourceBranch = &branch
			if state.StatusUnavailable {
				continue
			}
			if p.Mode == "live" {
				// Live code is the worktree itself; the label only records the start commit.
				head, changes := state.Head, state.Changes
				p.Head, p.Changes = &head, &changes
			} else {
				p.Behind = commitsBetween(ctx, common, p.Commit, state.Head)
			}
		}
		rows := []worktreeRow{}
		for _, t := range trees {
			rows = append(rows, worktreeRow{t.Path, t.Branch, append([]string{}, byTree[t.Path]...), states[t.Path]})
		}
		repos = append(repos, repositoryRow{common, orphans, rows})
	}
	list := make([]*preview, 0, len(previews))
	for _, p := range previews {
		// The share is listed after the preview's own services.
		sort.SliceStable(p.Services, func(i, j int) bool { return p.Services[i].Name != "share" && p.Services[j].Name == "share" })
		if !p.statusFromWeb {
			p.Status = "missing"
		}
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Mode != b.Mode {
			return a.Mode < b.Mode
		}
		return a.Name < b.Name
	})
	host, err := hostFactsFn(ctx, rows)
	if err != nil {
		return overviewData{}, err
	}
	data := overviewData{Previews: list, Repositories: repos, Host: host}
	if incomplete {
		data.Warnings = []string{"Some Git checkouts or changes could not be inspected. Refresh to retry."}
	}
	return data, ctx.Err()
}

var certCache = struct {
	sync.Mutex
	values map[string]certResult
}{values: map[string]certResult{}}

type certResult struct {
	checked time.Time
	expires string
	days    *int
}

// certExpiry caches successful probes for an hour. Other readers can still
// use their own deadlines while this request negotiates TLS.
func certExpiry(ctx context.Context, host string) (string, *int) {
	certCache.Lock()
	cached, ok := certCache.values[host]
	certCache.Unlock()
	if ok && time.Since(cached.checked) < time.Hour {
		return cached.expires, cached.days
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	dialer := tls.Dialer{Config: &tls.Config{ServerName: host}}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		return fmt.Sprintf("unavailable (%s)", errorKind(err)), nil
	}
	notAfter := conn.(*tls.Conn).ConnectionState().PeerCertificates[0].NotAfter.UTC()
	conn.Close()
	days := int(math.Floor(time.Until(notAfter).Hours() / 24))
	result := certResult{checked: time.Now(), expires: notAfter.Format("Jan _2 15:04:05 2006 GMT"), days: &days}
	certCache.Lock()
	certCache.values[host] = result
	certCache.Unlock()
	return result.expires, result.days
}

func errorKind(err error) string {
	var certErr *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.As(err, &certErr):
		return "CertificateVerificationError"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "Timeout"
	}
	return "ConnectionError"
}

type serviceStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	URL    string `json:"url,omitempty"` // where the browser reaches it
}

// harnessStatus reports whether the harness answers at its local URL; any HTTP response counts as up.
func harnessStatus(h harnessConfig, dom string) serviceStatus {
	return harnessStatusContext(context.Background(), h, dom)
}

func harnessStatusContext(ctx context.Context, h harnessConfig, dom string) serviceStatus {
	status := serviceStatus{Name: h.Name, Status: "up", Detail: h.URL}
	if h.Host != "" {
		status.URL = "https://" + h.Host + "." + dom
	}
	client := http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL, nil)
	if err != nil {
		status.Status, status.Detail = "down", errorKind(err)
		return status
	}
	resp, err := client.Do(req)
	if err != nil {
		status.Status, status.Detail = "down", errorKind(err)
		return status
	}
	resp.Body.Close()
	return status
}

// Use the overview inventory for the proxy as well as the host-wide count.
func proxyStatus(rows []container) serviceStatus {
	for _, c := range rows {
		if c.Config.Labels["com.docker.compose.project"] != proxyProject {
			continue
		}
		status := containerStatus(c.State)
		if status == "running" || status == "healthy" {
			return serviceStatus{Name: "Traefik", Status: "up", Detail: status}
		}
		return serviceStatus{Name: "Traefik", Status: "down", Detail: status}
	}
	return serviceStatus{Name: "Traefik", Status: "down", Detail: "no " + proxyProject + " container"}
}

type hostInfo struct {
	Name               string          `json:"name"`
	Version            string          `json:"version"` // devkit's commit, e.g. "0b1bfd6" or "0b1bfd6+" with local changes
	Commit             string          `json:"commit"`
	Domain             string          `json:"domain"`
	CertificateExpires string          `json:"certificate_expires"`
	CertificateDays    *int            `json:"certificate_days"`
	Services           []serviceStatus `json:"services"`
	RunningContainers  int             `json:"running_containers"`
	Disk               []diskRow       `json:"disk"`
}

type diskRow struct {
	Type        string `json:"type"`
	Size        string `json:"size"`
	Reclaimable string `json:"reclaimable"`
}

var hostFactsFn = func(ctx context.Context, rows []container) (any, error) {
	dom, err := domain()
	if err != nil {
		return nil, err
	}
	out, err := dashboardCommand(ctx, dashboardBatchLimit, "docker", "system", "df", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	disk := []diskRow{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		var d diskRow
		if json.Unmarshal([]byte(line), &d) != nil || d.Type == "" || d.Size == "" {
			return nil, fail("Invalid Docker disk usage response.")
		}
		disk = append(disk, d)
	}
	running := 0
	for _, c := range rows {
		if c.State.Running {
			running++
		}
	}
	cfg, err := loadHostConfig()
	if err != nil {
		return nil, err
	}
	services := []serviceStatus{}
	if cfg.Harness != nil && cfg.Harness.URL != "" {
		services = append(services, harnessStatusContext(ctx, *cfg.Harness, dom))
	}
	services = append(services, proxyStatus(rows))
	expires, days := certExpiry(ctx, "devkit."+dom)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := cfg.Name
	if name == "" {
		name, _ = os.Hostname()
	}
	version, commit := buildVersion()
	return hostInfo{Name: name, Version: version, Commit: commit, Domain: dom, CertificateExpires: expires, CertificateDays: days,
		Services: services, RunningContainers: running, Disk: disk}, nil
}

var serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// Neither inspection nor logs may use cached inventory or resolve a Docker
// name in place of the requested ID. Both consume the same fresh inspection.
func dashboardContainer(parent context.Context, query url.Values) (container, error) {
	ctx, cancel := context.WithTimeout(parent, dashboardReadLimit)
	defer cancel()
	if target := query.Get("container"); target != "" {
		if !fullContainerID.MatchString(target) {
			return container{}, fail("Use a full registered container ID.")
		}
		c, err := registeredContainer(ctx, target)
		if err != nil {
			return container{}, err
		}
		if c.ID != target || ctx.Err() != nil {
			return container{}, fail("Cannot verify registered container identity.")
		}
		return c, nil
	}
	return previewContainer(ctx, query.Get("preview"), optional(query, "service"))
}

func previewContainer(ctx context.Context, name string, svc *string) (container, error) {
	if !previewID.MatchString(name) {
		return container{}, fail("Use an exact preview ID.")
	}
	service := ""
	if svc != nil {
		if !serviceName.MatchString(*svc) {
			return container{}, fail("Use an exact Compose service name.")
		}
		service = *svc
	}
	rows, err := hostContainers(ctx)
	if err != nil || ctx.Err() != nil {
		return container{}, fail("Preview inventory unavailable.")
	}
	var target observedPreviewTarget
	ids := make(map[string]int, len(rows))
	for _, c := range rows {
		ids[c.ID]++
		labels := c.Config.Labels
		if labels[managedLabel] != "true" || labels["devkit.preview"] != name || labels["devkit.service"] == "share" {
			continue
		}
		// A unique service does not establish ownership if two clones or
		// different preview modes claim the same preview name.
		repo, mode := labels["devkit.repository"], labels["devkit.mode"]
		if strings.TrimSpace(repo) == "" || (mode != "live" && mode != "review") ||
			!fullContainerID.MatchString(c.ID) || !serviceName.MatchString(labels["com.docker.compose.service"]) ||
			(target.CommonDir != "" && (target.CommonDir != repo || target.Mode != mode)) {
			return container{}, fail("Preview has conflicting or incomplete container identity.")
		}
		target.CommonDir, target.Mode = repo, mode
		target.Containers = append(target.Containers, c)
	}
	c, err := selectObservedService(target, service)
	if err != nil || ids[c.ID] != 1 {
		return container{}, fail("No unique container for that preview service.")
	}
	return c, nil
}

var (
	simpleEnvValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,252}$`)
	simpleTimezone = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2}$`)
)

func safeDiagnosticEnv(key, value string) bool {
	switch key {
	case "MODE", "DB_HOST":
		return simpleEnvValue.MatchString(value)
	case "TZ":
		return len(value) <= 128 && simpleTimezone.MatchString(value)
	}
	return false
}

type envVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func containerDetailsView(c container) map[string]any {
	env := []envVar{}
	for _, item := range c.Config.Env {
		key, value, _ := strings.Cut(item, "=")
		if value != "" && !safeDiagnosticEnv(key, value) {
			value = "••••••"
		}
		env = append(env, envVar{key, value})
	}
	sort.SliceStable(env, func(i, j int) bool { return env[i].Name < env[j].Name })
	health := map[string]any{"status": nil, "failing_streak": nil, "last_exit": nil}
	if h := c.State.Health; h != nil {
		health["status"], health["failing_streak"] = h.Status, h.FailingStreak
		if len(h.Log) > 0 {
			health["last_exit"] = h.Log[len(h.Log)-1].ExitCode
		}
	}
	networks := []map[string]any{}
	for _, key := range sortedKeys(c.NetworkSettings.Networks) {
		n := c.NetworkSettings.Networks[key]
		networks = append(networks, map[string]any{"name": key, "ip": n.IPAddress, "aliases": nonNil(n.Aliases)})
	}
	mounts := []map[string]any{}
	for _, m := range c.Mounts {
		mounts = append(mounts, map[string]any{"type": m.Type, "source": orDefault(m.Name, m.Source),
			"destination": m.Destination, "rw": m.RW})
	}
	return map[string]any{
		"name":           strings.TrimPrefix(c.Name, "/"),
		"id":             c.ID,
		"image":          c.Config.Image,
		"image_id":       c.Image,
		"created":        c.Created,
		"started":        c.State.StartedAt,
		"finished":       c.State.FinishedAt,
		"status":         c.State.Status,
		"exit_code":      c.State.ExitCode,
		"restart_count":  c.RestartCount,
		"restart_policy": orDefault(c.HostConfig.RestartPolicy.Name, "no"),
		"user":           orDefault(c.Config.User, "(image default)"),
		"working_dir":    c.Config.WorkingDir,
		"health":         health,
		"ports":          containerPorts(c),
		"networks":       networks,
		"mounts":         mounts,
		"env":            env,
	}
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func logsCommand(id string, follow bool) []string {
	args := []string{"docker", "logs", "--tail", "200", "--timestamps"}
	if follow {
		args = append(args, "--follow")
	}
	return append(args, id)
}

// releaseTag is set for release builds: bundle.sh passes -ldflags "-X main.releaseTag=v0.1.0".
var releaseTag string

// buildVersion is the release tag, or else the commit devkit was built from as Go records it
// (short, with "+" for uncommitted changes), and the full commit. Builds outside Git have none.
func buildVersion() (string, string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return releaseTag, ""
	}
	var commit, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				modified = "+"
			}
		}
	}
	switch {
	case releaseTag != "":
		return releaseTag, commit
	case len(commit) < 7:
		return "", ""
	}
	return commit[:7] + modified, commit
}
