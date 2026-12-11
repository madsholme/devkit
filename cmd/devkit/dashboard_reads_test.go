package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDashboardReadCommand(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if out, err := dashboardCommand(ctx, 4, "sh", "-c", "sleep 10 & wait"); err == nil || out != "" || time.Since(start) > 2*time.Second {
		t.Fatal("command cancellation failed", out, err)
	}
	for _, args := range [][]string{{"printf", "12345"}, {"sh", "-c", "echo bad; echo PRIVATE >&2; exit 1"}} {
		if out, err := dashboardCommand(context.Background(), 4, args...); err == nil || out != "" || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("incomplete or sensitive output", out, err)
		}
	}
	if out, err := dashboardCommand(context.Background(), 4, "printf", "1234"); err != nil || out != "1234" {
		t.Fatal(out, err)
	}
}

func withDashboardContainers(rows ...container) func(context.Context) ([]container, error) {
	for _, c := range rows {
		c.Config.Labels[managedLabel] = "true"
	}
	return func(context.Context) ([]container, error) { return rows, nil }
}

func TestDashboardInventoryWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var cache readCache[int]
		var calls atomic.Int32
		gate := make(chan struct{})
		load := func(ctx context.Context) (int, error) {
			calls.Add(1)
			select {
			case <-gate:
				return 7, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		canceled, other := make(chan error, 1), make(chan int, 1)
		go func() { _, err := cache.get(ctx, "repo", load); canceled <- err }()
		synctest.Wait()
		go func() { v, _ := cache.get(t.Context(), "repo", load); other <- v }()
		synctest.Wait()
		cancel()
		if err := <-canceled; err != context.Canceled {
			t.Fatal(err)
		}
		close(gate)
		if v := <-other; v != 7 || calls.Load() != 1 {
			t.Fatal(v, calls.Load())
		}
		time.Sleep(1999 * time.Millisecond)
		cache.get(t.Context(), "repo", load)
		if calls.Load() != 1 {
			t.Fatal("success expired early")
		}
		time.Sleep(time.Millisecond)
		cache.get(t.Context(), "repo", load)
		if calls.Load() != 2 {
			t.Fatal("stale success")
		}
		stopped := make(chan struct{})
		ctx, cancel = context.WithCancel(t.Context())
		go func() {
			_, err := cache.get(ctx, "stalled", func(ctx context.Context) (int, error) { <-ctx.Done(); close(stopped); return 0, ctx.Err() })
			canceled <- err
		}()
		synctest.Wait()
		cancel()
		if <-canceled != context.Canceled {
			t.Fatal("last reader ignored cancellation")
		}
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Fatal("abandoned provider still running")
		}
		for i := range dashboardCacheLimit + 1 {
			cache.get(t.Context(), strconv.Itoa(i), load)
		}
		if len(cache.entries) > dashboardCacheLimit {
			t.Fatal("unbounded cache")
		}
	})
}

func TestDashboardInventoryGeneration(t *testing.T) {
	projectHost(t, t.TempDir())
	actions := newActionHandler()
	h, err := newHandlerWithActions(actions)
	if err != nil {
		t.Fatal(err)
	}
	var scans atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	swap(t, &hostContainers, func(ctx context.Context) ([]container, error) {
		n := scans.Add(1)
		switch n {
		case 1:
			close(started)
			<-release
		case 3:
			return nil, fail("temporary failure")
		}
		return []container{{Name: "row-" + strconv.Itoa(int(n))}}, nil
	})
	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/containers"+query, nil))
		return w
	}
	finished := make(chan struct{})
	go func() { defer close(finished); get("") }()
	<-started
	actions.jobs.after(plannedAction{})
	current := get("")
	close(release)
	<-finished
	if current.Code != 200 || !strings.Contains(current.Body.String(), "row-2") || get("").Body.String() != current.Body.String() {
		t.Fatal("obsolete read replaced current inventory")
	}
	if get("?fresh=1&batch=one").Code == 200 {
		t.Fatal("silent provider failure")
	}
	if get("?fresh=1&batch=one").Code != 200 || get("?fresh=1&batch=one").Code != 200 || scans.Load() != 4 {
		t.Fatal("cached error or duplicate refresh", scans.Load())
	}
	if get("?fresh=1&batch=two").Code != 200 || scans.Load() != 5 {
		t.Fatal("manual refresh reused old data")
	}
}

func TestDashboardInventoryProjection(t *testing.T) {
	c := webContainer("app", true, "healthy", true)
	c.Config.Labels[managedLabel] = "true"
	c.Config.Env = []string{"PRIVATE"}
	c.Config.Cmd = []string{"PRIVATE"}
	c.Config.Labels["other"] = "PRIVATE"
	c.State.Health.Log = append(c.State.Health.Log, struct {
		Output   string
		ExitCode int
	}{Output: "PRIVATE"})
	projected := displayContainer(c)
	body, _ := json.Marshal(projected)
	if strings.Contains(string(body), "PRIVATE") || containerStatus(projected.State) != "healthy" || len(c.State.Health.Log) != 1 {
		t.Fatal("unsafe or destructive projection")
	}
}

func TestDashboardReadBudgets(t *testing.T) {
	root, c := registeredContainerFixture(t)
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nsleep 10 & wait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := registeredContainer(ctx, c.ID); err == nil || ctx.Err() == nil || time.Since(start) > 2*time.Second {
		t.Fatal("registration ignored cancellation", err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	cancel()
	if _, err := planActionContext(ctx, actionRequest{Action: "live", Worktree: root}); err == nil {
		t.Fatal("canceled action authorized")
	}
}

func TestDashboardInventoryStatusUnavailable(t *testing.T) {
	r := newGitRepo(t)
	projectHost(t, r.temp)
	web := runningWeb("sample-main")
	web.Config.Labels["devkit.repository"] = r.common
	web.Config.Labels["devkit.worktree"] = r.root
	web.Config.Labels["devkit.mode"] = "live"
	swap(t, &hostContainers, withDashboardContainers(web))
	swap(t, &hostFactsFn, func(context.Context, []container) (any, error) { return nil, nil })
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\ncase \" $* \" in *' status '*) echo partial; exit 1;; esac\nexec \"$REAL_GIT\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	d := newDashboardReads()
	o, err := d.overview(t.Context())
	if err != nil || len(o.Previews) != 1 || o.Previews[0].Changes != nil || len(o.Warnings) == 0 {
		t.Fatal("failed status reported clean", err)
	}
	p, err := d.projects(t.Context())
	if err != nil || len(p.Projects) != 1 || !p.Projects[0].Main.StatusUnavailable || len(p.Projects[0].Main.GitControls.Actions) > 0 {
		t.Fatal("failed status enabled Git", err)
	}
}
