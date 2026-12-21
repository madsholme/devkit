package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const dashboardBatchLimit = 2 << 20

// Keep the helper and the subprocesses it starts inside the read deadline.
func newDashboardCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 250 * time.Millisecond
	return cmd
}

func dashboardCommand(ctx context.Context, maxBytes int, args ...string) (string, error) {
	ctx, stop := dashboardActionContext(ctx)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := newDashboardCommand(ctx, args...)
	var out bytes.Buffer
	writer := &previewLogWriter{out: &out, remaining: maxBytes, cancel: cancel}
	cmd.Stdout = writer
	if err := cmd.Run(); err != nil || writer.overflow || ctx.Err() != nil {
		return "", fail("Dashboard observation failed, exceeded its output limit or timed out.")
	}
	return commandOutput(cmd.Args, out.String()), nil
}

// A handler swaps its entire read set on invalidation. An older request can
// finish, but its results can never populate the current generation.
type dashboardReads struct {
	batch     string
	docker    readCache[[]container]
	commons   readCache[string]
	worktrees readCache[dashboardInventory]
	states    readCache[worktreeInfo]
	controls  readCache[gitControls]
}

func newDashboardReads() *dashboardReads { return &dashboardReads{} }

const dashboardReadLimit = 15 * time.Second
const dashboardCacheLimit = 256

type readCache[T any] struct {
	mu      sync.Mutex
	entries map[string]*readEntry[T]
}

type readEntry[T any] struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	expires time.Time
	value   T
	err     error
}

// A slow reader shares the probe, not the lifetime of the first request.
// Discard failures and abandon work as soon as the last waiter leaves.
func (c *readCache[T]) get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]*readEntry[T])
	}
	e := c.entries[key]
	if e != nil && !e.expires.IsZero() {
		if time.Now().Before(e.expires) {
			c.mu.Unlock()
			return e.value, nil
		}
		delete(c.entries, key)
		e = nil
	}
	if e == nil {
		if len(c.entries) >= dashboardCacheLimit {
			var oldest string
			var expiration time.Time
			for k, v := range c.entries {
				if !v.expires.IsZero() && (expiration.IsZero() || v.expires.Before(expiration)) {
					oldest, expiration = k, v.expires
				}
			}
			if expiration.IsZero() {
				c.mu.Unlock()
				return zero, fail("Too many concurrent dashboard reads.")
			}
			delete(c.entries, oldest)
		}
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), dashboardReadLimit)
		e = &readEntry[T]{done: make(chan struct{}), cancel: cancel}
		c.entries[key] = e
		go func() {
			value, err := load(shared)
			if shared.Err() != nil {
				err = shared.Err()
			}
			cancel()
			c.mu.Lock()
			e.value, e.err = value, err
			e.expires = time.Now().Add(2 * time.Second)
			if err != nil && c.entries[key] == e {
				delete(c.entries, key)
			}
			close(e.done)
			c.mu.Unlock()
		}()
	}
	e.waiters++
	c.mu.Unlock()
	select {
	case <-e.done:
		return e.value, e.err
	case <-ctx.Done():
		c.mu.Lock()
		e.waiters--
		if e.waiters == 0 && e.expires.IsZero() && c.entries[key] == e {
			delete(c.entries, key)
			e.cancel()
		}
		c.mu.Unlock()
		return zero, ctx.Err()
	}
}

func dashboardGit(ctx context.Context, root string, args ...string) (string, error) {
	return dashboardCommand(ctx, dashboardBatchLimit, append([]string{"git", "--no-optional-locks", "-c", "core.fsmonitor=false", "-C", root}, args...)...)
}

func (d *dashboardReads) common(ctx context.Context, root string) (string, error) {
	return d.commons.get(ctx, root, func(ctx context.Context) (string, error) {
		path, err := dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil || !filepath.IsAbs(path) {
			return "", fail("Cannot read the Git common directory.")
		}
		return path, nil
	})
}

func dashboardWorktrees(ctx context.Context, root string) (worktreeEvidence, error) {
	out, err := dashboardGit(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return worktreeEvidence{}, err
	}
	return parseWorktreeEvidence(out)
}

// Keep every registration for absence checks. Only inspect status and
// recipes for checkouts that still belong to this repository.
type dashboardInventory struct {
	evidence   worktreeEvidence
	visible    []worktree
	incomplete bool
}

func (d *dashboardReads) inventory(ctx context.Context, common string) (dashboardInventory, error) {
	return d.worktrees.get(ctx, common, func(ctx context.Context) (dashboardInventory, error) {
		inv, err := dashboardWorktrees(ctx, common)
		if err != nil {
			return dashboardInventory{}, err
		}
		visible, err := verifiedTrees(ctx, common, inv, true)
		return dashboardInventory{evidence: inv, visible: visible, incomplete: err != nil}, nil
	})
}

func (d *dashboardReads) trees(ctx context.Context, common string) ([]worktree, error) {
	inv, err := d.inventory(ctx, common)
	if inv.incomplete {
		err = fail("Some registered checkouts are unavailable.")
	}
	return inv.visible, err
}

func (d *dashboardReads) state(ctx context.Context, path string) (worktreeInfo, error) {
	return d.states.get(ctx, path, func(ctx context.Context) (worktreeInfo, error) { return readWorktreeState(ctx, path) })
}

func (d *dashboardReads) host(ctx context.Context) ([]container, error) {
	return d.docker.get(ctx, "host", func(ctx context.Context) ([]container, error) {
		rows, err := hostContainers(ctx)
		if err != nil {
			return nil, fail("Could not read Docker containers. Check Docker access on the host (maximum 512 containers), then refresh.")
		}
		result := make([]container, len(rows))
		for i, c := range rows {
			result[i] = displayContainer(c)
		}
		return result, nil
	})
}

// Never retain environment, commands, health logs or arbitrary labels.
func displayContainer(c container) container {
	out := container{ID: c.ID, Name: c.Name}
	out.Config.Image, out.Config.StopSignal, out.Config.ExposedPorts = c.Config.Image, c.Config.StopSignal, c.Config.ExposedPorts
	out.HostConfig.AutoRemove, out.HostConfig.PortBindings = c.HostConfig.AutoRemove, c.HostConfig.PortBindings
	out.State.Status, out.State.Running, out.State.StartedAt = c.State.Status, c.State.Running, c.State.StartedAt
	if c.State.Health != nil {
		health := *c.State.Health
		health.Log = nil
		out.State.Health = &health
	}
	out.Config.Labels = map[string]string{}
	for k, v := range c.Config.Labels {
		switch k {
		case managedLabel, "com.docker.compose.project", "com.docker.compose.service", "com.docker.compose.project.working_dir":
		case "devkit.preview", "devkit.mode", "devkit.project", "devkit.identity", "devkit.branch", "devkit.commit", "devkit.worktree", "devkit.url", "devkit.repository", "devkit.service", "devkit.web", "devkit.share.url", "devkit.share.host", "devkit.share.fixed", "devkit.share.expires", "traefik.enable":
			if c.Config.Labels[managedLabel] != "true" {
				continue
			}
		default:
			if c.Config.Labels[managedLabel] != "true" || !(strings.HasPrefix(k, "traefik.http.routers.") && strings.HasSuffix(k, ".rule") || strings.HasPrefix(k, "traefik.http.services.") && strings.HasSuffix(k, ".loadbalancer.server.port")) {
				continue
			}
		}
		out.Config.Labels[k] = v
	}
	return out
}

func managedContainers(rows []container) []container {
	var result []container
	for _, c := range rows {
		if c.Config.Labels[managedLabel] == "true" {
			result = append(result, c)
		}
	}
	return result
}

// Git registrations can outlive a checkout or point at a replaced folder.
func verifyRegisteredCheckout(ctx context.Context, common, root string) error {
	actual, err := dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || actual != common {
		return fail("A checkout no longer matches its Git registration.")
	}
	top, err := dashboardGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil || top != root {
		return fail("A checkout no longer matches its Git registration.")
	}
	return nil
}

func registeredProjectTrees(ctx context.Context, root string) ([]worktree, error) {
	common, err := dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !filepath.IsAbs(common) {
		return nil, fail("Cannot verify project registration.")
	}
	return freshDashboardTrees(ctx, common)
}

// Return verified paths even if another registration is unavailable. Targeted
// planning may use these paths, but aggregate ownership checks require no error.
func verifiedTrees(ctx context.Context, common string, inv worktreeEvidence, display bool) ([]worktree, error) {
	var trees []worktree
	var problem error
	for _, r := range inv.records {
		// A bare repository supplies registrations but has no checkout.
		if r.Path == common || (!r.locked && r.prunable && confirmedAbsent(r.Path, r.err)) {
			continue
		}
		if !r.present() {
			problem = fail("A registered checkout is unavailable.")
			continue
		}
		// The main checkout's own .git directory already identifies its display
		// row. Revalidate every linked path and all action targets with Git.
		if !display || filepath.Join(r.Path, ".git") != common {
			if err := verifyRegisteredCheckout(ctx, common, r.Path); err != nil {
				problem = err
				continue
			}
		}
		trees = append(trees, r.worktree)
	}
	return trees, problem
}

func registeredInventory(ctx context.Context, common string) (worktreeEvidence, error) {
	inv, err := dashboardWorktrees(ctx, common)
	if err != nil {
		return worktreeEvidence{}, err
	}
	return inv.verifyRegistrations(common)
}

// Keep registration and action planning separate from the display caches.
var freshDashboardTrees = func(ctx context.Context, common string) ([]worktree, error) {
	inv, err := registeredInventory(ctx, common)
	if err != nil {
		return nil, err
	}
	return verifiedTrees(ctx, common, inv, false)
}

func freshDashboardRepos(ctx context.Context, containers []container) map[string][]worktree {
	watched := watchedRepositoriesWith(func(root string) (string, error) {
		return dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	})
	return knownReposWith(containers, watched, func(common string) ([]worktree, error) { return freshDashboardTrees(ctx, common) })
}

func knownGitCheckoutContext(ctx context.Context, root string) bool {
	return dashboardCheckoutID(ctx, root) != ""
}

func dashboardCheckoutID(ctx context.Context, root string) string {
	return registeredGitCheckout(ctx, root, func() []container {
		rows, err := hostContainers(ctx)
		if err != nil {
			return nil
		}
		return managedContainers(rows)
	})
}

// A worktree list alone can retain a locked path after deletion or replacement.
// Start from the requested checkout, verify its repository is watched and check
// only that repository's fresh registration. Docker is a fallback source.
func registeredGitCheckout(ctx context.Context, root string, containers func() []container) string {
	if ctx.Err() != nil || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return ""
	}
	if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
		return ""
	}
	common, err := dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !filepath.IsAbs(common) {
		return ""
	}
	if !watchedCommon(ctx, common, containers) {
		return ""
	}
	inv, err := registeredInventory(ctx, common)
	if err != nil {
		return ""
	}
	for _, record := range inv.records {
		if record.Path == root && record.present() {
			if verifyRegisteredCheckout(ctx, common, root) == nil && ctx.Err() == nil {
				return digest(common, root)
			}
			return ""
		}
	}
	return ""
}

func watchedCommon(ctx context.Context, common string, containers func() []container) bool {
	for _, tree := range watchedRoots() {
		if ctx.Err() != nil {
			return false
		}
		dotGit := filepath.Join(tree, ".git")
		info, err := os.Lstat(dotGit)
		if err != nil {
			continue
		}
		// A normal checkout owns its .git directory. Only gitfiles and
		// symlinks need Git to resolve a possible common directory elsewhere.
		if info.IsDir() {
			if dotGit == common {
				return true
			}
			continue
		}
		if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			if dir, err := dashboardGit(ctx, tree, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && dir == common {
				return true
			}
		}
	}
	if ctx.Err() != nil {
		return false
	}
	for _, c := range containers() {
		if c.Config.Labels["devkit.repository"] == common {
			return true
		}
	}
	return false
}
