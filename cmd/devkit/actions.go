package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Dashboard actions run the devkit binary itself, exactly as the CLI would, as background jobs whose
// output the page follows. Every target is checked against what exists on this host first: a preview
// devkit manages, or a worktree of a repository devkit knows. Explicit project creation
// instead reserves a new child of the configured projects directory.

type actionRequest struct {
	Cleanup      cleanupChoices `json:"cleanup"`
	GitHubOwner  string         `json:"github_owner"`
	GitHubRepo   string         `json:"github_repo"`
	GitHubPublic bool           `json:"github_public"`
	GitHubPush   bool           `json:"github_push"`
	Path         string         `json:"path"`
	Expected     string         `json:"expected"`
	Content      string         `json:"content"`
	Name         string         `json:"name"`
	Remote       string         `json:"remote"`
	AgentNotes   string         `json:"agent_notes"`
	VM           string         `json:"vm"`
	Container    string         `json:"container"`
	Action       string         `json:"action"`
	Preview      string         `json:"preview"`
	Worktree     string         `json:"worktree"`
	Repo         string         `json:"repo"`
	Host         string         `json:"host"`
	Hours        int            `json:"hours"`
	Confirm      string         `json:"confirm"`
}

// plannedAction is a checked request: the devkit arguments, where to run them and what they lock.
type plannedAction struct {
	checkoutID string
	timeout    time.Duration
	stdin      string
	args       []string
	dir        string
	target     string
	title      string
}

// knownRepos maps repositories from previews, project roots and harness worktrees to their checkouts.
func knownRepos(containers []container) map[string][]worktree {
	return knownReposWith(containers, watchedRepositories(), worktreesOf)
}

func knownReposWith(containers []container, watched []string, trees func(string) ([]worktree, error)) map[string][]worktree {
	repos := map[string][]worktree{}
	for _, c := range containers {
		if common := c.Config.Labels["devkit.repository"]; common != "" {
			repos[common] = nil
		}
	}
	for _, common := range watched {
		repos[common] = nil
	}
	for common := range repos {
		repos[common], _ = trees(common)
	}
	return repos
}

// repoDir is a directory inside the repository to run commands from: the preferred worktree if it
// still exists, otherwise the first one Git lists (the main worktree).
func repoDir(trees []worktree, preferred string) string {
	if _, ok := branchOf(trees, preferred); ok && preferred != "" {
		return preferred
	}
	if len(trees) > 0 {
		return trees[0].Path
	}
	return ""
}

func planActionContext(ctx context.Context, req actionRequest) (plannedAction, error) {
	if req.Action == "project-cleanup" {
		plan, err := dashboardCleanupPlan(ctx, req)
		if err != nil {
			return plannedAction{}, err
		}
		if req.Confirm == "" || req.Confirm != plan.Confirmation {
			return plannedAction{}, fail("Cleanup targets changed. Review the current plan.")
		}
		c := plan.Choices
		args := []string{"project", "cleanup"}
		if c.All {
			args = append(args, "--all")
		} else {
			args = append(args, "--branch", c.Branch)
		}
		args = append(args, "--previews", c.Previews, "--vms", c.VMs, "--external", c.External, "--secrets", c.Secrets, "--confirm", req.Confirm)
		return plannedAction{args: args, dir: plan.Root, target: "repo " + plan.checkout.Common, title: "Clean up " + filepath.Base(plan.Root)}, nil
	}
	if req.Action == "document-save" {
		return planDocumentSaveContext(ctx, req)
	}
	if req.Action == "project-create" {
		return planProjectCreate(ctx, req)
	}
	if req.Action == "container-start" {
		return planContainerStart(ctx, req)
	}
	if req.Action == "container-stop" {
		return planContainerStop(ctx, req)
	}
	if strings.HasPrefix(req.Action, "git-") {
		return planGitAction(ctx, req)
	}
	if strings.HasPrefix(req.Action, "vm-") {
		return planVMAction(ctx, req)
	}

	rows, err := hostContainers(ctx)
	containers := managedContainers(rows)
	if err != nil {
		return plannedAction{}, err
	}
	repos := freshDashboardRepos(ctx, containers)
	if ctx.Err() != nil {
		return plannedAction{}, ctx.Err()
	}
	switch req.Action {
	case "start", "stop", "destroy", "share", "unshare":
		if !previewID.MatchString(req.Preview) {
			return plannedAction{}, fail("Use an exact preview ID.")
		}
		var labels map[string]string
		for _, c := range containers {
			if c.Config.Labels["devkit.preview"] == req.Preview {
				labels = c.Config.Labels
				break
			}
		}
		if labels == nil {
			return plannedAction{}, fail("No preview %s on this host.", req.Preview)
		}
		dir := repoDir(repos[labels["devkit.repository"]], labels["devkit.worktree"])
		if dir == "" {
			return plannedAction{}, fail("The repository of %s is gone.", req.Preview)
		}
		verb := req.Action
		if verb == "unshare" {
			verb = "stop sharing"
		}
		p := plannedAction{args: []string{req.Action, req.Preview}, dir: dir, checkoutID: digest(labels["devkit.repository"], dir), target: "preview " + req.Preview,
			title: verb + " " + req.Preview}
		switch req.Action {
		case "start":
			p.allowHealthWait(containers, req.Preview)
		case "destroy":
			// The page confirms with a click and sends the preview ID; a stray request without it is refused.
			if req.Confirm != req.Preview {
				return plannedAction{}, fail("Confirm destroying %s and its data.", req.Preview)
			}
		case "share":
			if req.Hours < 0 {
				return plannedAction{}, fail("Hours must be positive.")
			}
			if req.Hours > 0 {
				p.args = append(p.args, "--hours", strconv.Itoa(req.Hours))
			}
			if req.Host != "" {
				if !domainLabel.MatchString(req.Host) {
					return plannedAction{}, fail("Use a single lowercase DNS label for the share host.")
				}
				p.args = append(p.args, "--host", req.Host)
			}
		}
		return p, nil
	case "up", "live", "review":
		for common, trees := range repos {
			if _, ok := branchOf(trees, req.Worktree); ok && req.Worktree != "" {
				if req.Action == "up" && !checkoutProject(worktree{Path: req.Worktree}, nil).Docker {
					return plannedAction{}, fail("This checkout needs a valid live Compose recipe before launching containers.")
				}
				p := plannedAction{args: []string{req.Action}, dir: req.Worktree, checkoutID: digest(common, req.Worktree), target: "worktree " + req.Worktree,
					title: req.Action + " " + filepath.Base(req.Worktree)}
				p.allowHealthWait(containers, "")
				if req.Action == "review" {
					p.args = append(p.args, "HEAD")
				}
				return p, nil
			}
		}
		return plannedAction{}, fail("Not a worktree of a repository devkit knows.")
	case "gc":
		trees, ok := repos[req.Repo]
		dir := repoDir(trees, "")
		if !ok || dir == "" {
			return plannedAction{}, fail("Not a repository devkit knows.")
		}
		if req.Confirm != "remove" {
			return plannedAction{}, fail("Confirm removing the previews of removed worktrees.")
		}
		return plannedAction{args: []string{"gc", "--yes"}, dir: dir, checkoutID: digest(req.Repo, dir), target: "repo " + req.Repo,
			title: "clean up " + filepath.Base(filepath.Dir(req.Repo))}, nil
	}
	return plannedAction{}, fail("Unknown action %q.", req.Action)
}

var jobTimeout = 30 * time.Minute

// Compose may reuse saved labels even if the checkout's recipe has changed.
// Give a long health check its declared wait plus time for CLI setup and exit.
// VM restart (two 600s steps) and native stops fit within the default budget.
func (p *plannedAction) allowHealthWait(containers []container, preview string) {
	allow := func(value string) {
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil && seconds > 0 {
			p.timeout = max(p.timeout, time.Duration(seconds)*time.Second+time.Minute)
		}
	}
	if preview == "" && isFile(configFile(p.dir)) {
		if cfg, err := loadConfig(p.dir); err == nil && cfg.WaitTimeout != nil {
			allow(fmt.Sprint(cfg.WaitTimeout))
		}
	}
	for _, c := range containers {
		l := c.Config.Labels
		if (preview != "" && l["devkit.preview"] == preview) || (preview == "" && l["devkit.worktree"] == p.dir) {
			allow(l["devkit.wait-timeout"])
		}
	}
}

// Inside a dashboard CLI child, pass termination through to commands that
// manage their own process groups. Their adapters cancel and reap those groups
// before releasing lifecycle locks. A normal CLI invocation keeps its signals.
func dashboardActionContext(parent context.Context) (context.Context, context.CancelFunc) {
	if os.Getenv("DEVKIT_BY") == "dashboard" {
		return signal.NotifyContext(parent, syscall.SIGTERM)
	}
	return context.WithCancel(parent)
}

// Only jobs planned against a Git checkout carry a pinned repository and path.
func matchesDashboardCheckout(id string) bool {
	expected := os.Getenv("DEVKIT_JOB_CHECKOUT")
	return os.Getenv("DEVKIT_BY") != "dashboard" || expected == "" || id == expected
}

// runAction is how a job executes; tests replace it.
var runAction = func(p plannedAction, out *job) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), max(jobTimeout, p.timeout))
	defer cancel()
	cmd := exec.CommandContext(ctx, self, p.args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = p.dir, out, out
	cmd.Stdin = strings.NewReader(p.stdin)
	cmd.Env = withEnv(os.Environ(), map[string]string{"DEVKIT_BY": "dashboard", "DEVKIT_JOB_CHECKOUT": p.checkoutID})
	return runJobCommand(ctx, cmd)
}

// waitJobExit observes the Linux child without reaping it. Its PID (also
// our private process group ID) cannot be reused until cmd.Wait below.
func waitJobExit(pid int) error {
	const pPID = 1 // waitid(P_PID, ...)
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid), 0, syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			return errno
		}
		return nil
	}
}

// Own the combined output pipe so a helper keeping it open cannot outlive
// cmd.Wait's I/O deadline and continue working under an unlocked target.
func runJobCommand(ctx context.Context, cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = nil            // only signal the group while the leader's PID is pinned
	cmd.WaitDelay = time.Second // CommandContext's fallback if the leader ignores TERM
	out := cmd.Stdout
	if out == nil {
		out = io.Discard
	}
	cmd.Stdout = nil
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(out, pipe)
	}()
	pid := cmd.Process.Pid
	exited := make(chan error, 1)
	go func() { exited <- waitJobExit(pid) }()
	select {
	case err = <-exited:
	case <-ctx.Done():
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		err = <-exited
	}

	// Give pending output time to drain. A still-open pipe after the leader
	// exits indicates an inherited writer, including shells ignoring TERM.
	incomplete := false
	if err == nil {
		select {
		case <-drained:
		case <-time.After(100 * time.Millisecond):
			incomplete = true
			_ = syscall.Kill(-pid, syscall.SIGTERM)
			select {
			case <-drained:
			case <-time.After(time.Second):
			}
		}
		// Only the job group. Managed guests run outside it. Never issue
		// Docker or VM stop commands or signal a discovered resource PID.
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	if err != nil || incomplete {
		// A detached process can hold a copy of the writer. Close only our
		// reader, and finish the copy before Wait closes its pipe handles.
		_ = pipe.Close()
	}
	<-drained
	waitErr := cmd.Wait()
	if ctx.Err() != nil || incomplete || err != nil {
		return fail("Dashboard action timed out or left a helper running. Work may be partial. Check the target before retrying.")
	}
	return waitErr
}

// VM targets are opaque server-discovered IDs, never caller-provided scripts/paths.
func planVMAction(ctx context.Context, req actionRequest) (plannedAction, error) {
	if strings.HasPrefix(req.VM, "live-") {
		return planLiveVMAction(ctx, req)
	}
	action := strings.TrimPrefix(req.Action, "vm-")
	if action != "start" && action != "stop" && action != "restart" {
		return plannedAction{}, fail("Unsupported VM action.")
	}
	if !strings.HasPrefix(req.VM, "vm-") || len(req.VM) > 80 {
		return plannedAction{}, fail("Use a configured VM control ID.")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	t, err := resolveVMControl(ctx, req.VM)
	if err != nil {
		return plannedAction{}, err
	}
	if t.vm.ControlID != req.VM {
		return plannedAction{}, fail("Use a configured VM control ID.")
	}
	allowed := false
	for _, a := range t.vm.Actions {
		allowed = allowed || a == action
	}
	if !allowed {
		return plannedAction{}, fail("VM state changed; refresh before acting.")
	}
	return plannedAction{args: []string{action, "--vm", req.VM}, dir: t.root, target: "vm lifecycle", title: action + " VM " + t.vm.Name}, nil
}
