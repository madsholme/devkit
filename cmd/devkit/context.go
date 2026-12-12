package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type previewView struct {
	ID          string                 `json:"id"`
	Mode        string                 `json:"mode"`
	URL         string                 `json:"url"`
	SavedCommit string                 `json:"saved_commit"`
	SourceHead  *string                `json:"source_head"`
	Saved       bool                   `json:"saved"`
	SavedKnown  bool                   `json:"saved_known"`
	Containers  []previewContainerView `json:"containers"`
}
type previewContainerView struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	State   string `json:"state"`
	ImageID string `json:"image_id"`
}

func previewProjection(id string, l map[string]string) previewView {
	return previewView{ID: id, Mode: l["devkit.mode"], URL: l["devkit.url"], SavedCommit: l["devkit.commit"], Containers: []previewContainerView{}}
}
func projectContainerView(c container) previewContainerView {
	return previewContainerView{c.ID, c.Config.Labels["com.docker.compose.service"], containerStatus(c.State), c.Image}
}
func listingJSON() (int, error) {
	r := newReport("ls", nil)
	r.Data = map[string]any{"previews": reportPreviewViews(&r, "", "")}
	return r.write(true)
}

// ls starts with visible Docker previews. Context also includes saved models
// for the checkout, even when Docker returned no usable inventory.
func reportPreviewViews(r *operationReport, checkout, common string) []previewView {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := observeContainers(ctx)
	if err != nil {
		r.unavailable("containers.inventory", "docker", "Docker inventory is incomplete. Check Docker access and inspect containers again.")
	}
	if r.Command == "context" && common == "" {
		return []previewView{}
	}
	groups := map[string]map[string][]container{}
	if checkout != "" {
		groups[common] = map[string][]container{}
	}
	for _, c := range managedContainers(rows) {
		l := c.Config.Labels
		repo, id := l["devkit.repository"], l["devkit.preview"]
		if id == "" || (checkout != "" && repo != common) {
			continue
		}
		if groups[repo] == nil {
			groups[repo] = map[string][]container{}
		}
		groups[repo][id] = append(groups[repo][id], c)
	}
	views := []previewView{}
	for _, repo := range sortedKeys(groups) {
		views = append(views, repositoryPreviewViews(ctx, r, repo, checkout, groups[repo])...)
	}
	sort.SliceStable(views, func(i, j int) bool { return views[i].ID < views[j].ID })
	return views
}

func repositoryPreviewViews(ctx context.Context, r *operationReport, repo, checkout string, groups map[string][]container) []previewView {
	var saved map[string]map[string]string
	var trees []worktree
	if repo != "" {
		var err error
		saved, err = reportSaved(ctx, repo, groups, checkout != "")
		if err != nil {
			r.unavailable("previews.saved", "repository", "Cannot inspect saved previews. Verify Git metadata and access to the runs directory.")
		} else {
			trees, err = observationTrees(ctx, repo)
			if err != nil {
				r.unavailable("git.worktrees", "repository", "Check Git worktree registrations.")
			}
		}
	}
	belongs := func(l map[string]string) bool {
		path, _, ok := sourceWorktree(l, trees)
		return ok && path == checkout
	}
	for id, model := range saved {
		if model == nil {
			r.unavailable("previews.saved", id, "Cannot read saved configuration. Inspect its source labels and file permissions.")
		} else if checkout != "" && belongs(model) && groups[id] == nil {
			groups[id] = []container{}
		}
	}
	var views []previewView
	for _, id := range sortedKeys(groups) {
		model, exists := saved[id]
		var labels map[string]string
		containers := []previewContainerView{}
		for _, c := range groups[id] {
			l := c.Config.Labels
			if checkout != "" && !belongs(l) {
				continue
			}
			if isWeb(l) || (checkout != "" && labels == nil) {
				labels = l
			}
			containers = append(containers, projectContainerView(c))
		}
		if checkout != "" && belongs(model) {
			labels = model
		}
		if labels == nil {
			continue
		}
		view := previewProjection(id, labels)
		view.Containers = containers
		sort.Slice(view.Containers, func(i, j int) bool { return view.Containers[i].ID < view.Containers[j].ID })
		if path, present, _ := sourceWorktree(labels, trees); present && view.Mode == "live" {
			if head, err := observationGit(ctx, path, "rev-parse", "HEAD"); err == nil && head != "" {
				view.SourceHead = &head
			}
		}
		switch {
		case !previewID.MatchString(id):
			r.unavailable("previews.saved", "preview", "Invalid preview identity. Inspect container labels.")
		case repo != "" && (saved == nil || (exists && model == nil)):
			// The repository or model check already records why this is unknown.
		case !matchingPreviewSources(model, groups[id]):
			r.unavailable("previews.saved", id, "Preview source labels conflict. Inspect the owning checkout and retained containers.")
		case repo == "" || view.Mode == "" || (exists && (model["devkit.repository"] == "" || model["devkit.preview"] == "" || model["devkit.mode"] == "")):
			r.add("previews.saved", "warn", id, "Legacy preview lacks association metadata. Inspect its owning checkout.")
		default:
			view.Saved, view.SavedKnown = exists, true
		}
		views = append(views, view)
	}
	return views
}

// Optional labels absent in older models do not override conflicting
// values supplied by different retained services.
func matchingPreviewSources(model map[string]string, rows []container) bool {
	source := previewSourceLabels(model)
	for _, c := range rows {
		labels := c.Config.Labels
		if project := labels["com.docker.compose.project"]; project != "" && project != labels["devkit.preview"] {
			return false
		}
		for key, value := range previewSourceLabels(labels) {
			if value == "" {
				continue
			}
			if source[key] != "" && source[key] != value {
				return false
			}
			source[key] = value
		}
	}
	mode := source["devkit.mode"]
	return mode == "" || mode == "live" || mode == "review"
}

func contextCLI(args []string) (int, error) {
	p, v, e := splitArgs(args, nil, map[string]bool{"--json": true})
	if e != nil || len(p) > 0 {
		return 2, usageError("Use context [--json]")
	}
	_, asJSON := v["--json"]
	root := currentRecipeRoot()
	data := map[string]any{"checkout": root, "recipe": nil, "git": nil, "previews": []previewView{}, "vms": []vmOperationView{}}
	r := newReport("context", data)
	cfg, err := loadConfig(root)
	if err != nil {
		r.add("recipe.invalid", "fail", "recipe", "No valid recipe is available.")
	} else {
		data["recipe"] = configFile(root)
	}
	gitRoot, common, gitErr := repository()
	if gitErr == nil {
		head, herr := git(gitRoot, "rev-parse", "HEAD")
		branch, identity, ierr := liveIdentity(gitRoot)
		dirty, derr := sourceStatus(gitRoot)
		if herr != nil || ierr != nil || derr != nil {
			r.unavailable("git.identity", "checkout", "Git identity or worktree status is unavailable.")
		} else {
			data["git"] = map[string]any{"head": head, "branch": branch, "identity": identity, "dirty": dirty != ""}
		}
	}
	data["previews"] = reportPreviewViews(&r, gitRoot, common)
	if len(cfg.VMs) > 0 {
		validateProjectVMs(&r, root, cfg, "", false)
	}
	return r.write(asJSON)
}

// Safe messages are selected at check creation, independent of untrusted details.
func safeDoctorMessage(name, status string) string {
	subject := map[string]string{"config": "Host configuration", "docker": "Docker and Compose access", "tailscale": "Tailscale address", "dns": "Preview DNS", "network": "Proxy network", "traefik": "Traefik configuration and runtime", "dashboard": "Dashboard service", "linger": "User service persistence", "harness": "Agent harness", "share": "Public sharing configuration and resources", "history": "History storage", "vault": "Managed secrets service", "agent-context": "Project secret context", "agent-guidance": "Project agent guidance", "agent-skills": "Bundled agent skills", "agent-cli": "Devkit CLI"}[name]
	if subject == "" {
		subject = "Host diagnostic"
	}
	switch status {
	case "ok":
		return subject + " check passed."
	case "warn":
		return subject + " needs attention; inspect the local text diagnostic."
	default:
		return subject + " check failed or is unavailable; inspect the local text diagnostic."
	}
}
func doctorReport(checks []check, agents bool) operationReport {
	command := "doctor"
	if agents {
		command += " --agents"
	}
	r := newReport(command, nil)
	for _, c := range checks {
		status := c.Status
		if agents && status != "ok" {
			status = "fail"
		}
		r.add(c.Code, status, c.Name, c.SafeMessage)
		if c.Status == "fail" {
			r.Complete = false
		}
	}
	return r
}
func doctorJSON(agents bool) (int, error) {
	if !agents {
		return doctorReport(append(doctorChecks(), vaultDoctorChecks()...), false).write(true)
	}
	checks := []check{}
	home, err := os.UserHomeDir()
	if err != nil {
		checks = append(checks, bad("agent-skills", "Home unavailable"))
	} else {
		for _, agent := range []string{".agents", ".claude"} {
			for _, skill := range bundledAgentSkills() {
				status := agentSkillStatus(filepath.Join(home, agent, "skills", skill.name), skill.version, skill.content)
				c := ok("agent-skills", "current")
				if status != "current" {
					c = warn("agent-skills", "Needs repair")
				}
				c.Code = "agents." + strings.TrimPrefix(agent, ".") + "." + skill.name
				c.SafeMessage = "Bundled skill status: " + status
				checks = append(checks, c)
			}
		}
	}
	if _, err := exec.LookPath("devkit"); err != nil {
		checks = append(checks, bad("agent-cli", "Missing"))
	} else {
		checks = append(checks, ok("agent-cli", "Available"))
	}
	if root, err := os.Getwd(); err == nil {
		checks = append(checks, agentProjectChecks(root)...)
	}
	return doctorReport(checks, true).write(true)
}

func sourceStatus(root string) (string, error) {
	return git(root, "--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain", "--ignore-submodules=all")
}
