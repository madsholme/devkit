package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDashboardInventoryCost(t *testing.T) {
	r := newGitRepo(t)
	r.git("remote", "add", "origin", r.root)
	r.git("config", "branch.main.remote", "origin")
	r.git("config", "branch.main.merge", "refs/heads/main")
	projectHost(t, r.temp)
	swap(t, &dockerContainers, withContainers())
	swap(t, &hostFactsFn, func(context.Context, []container) (any, error) { return map[string]any{}, nil })
	var scans atomic.Int32
	swap(t, &hostContainers, func(ctx context.Context) ([]container, error) { scans.Add(1); return nil, nil })
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$GIT_COUNT\"\nexec \"$REAL_GIT\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("GIT_COUNT", count)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	reads := newDashboardReads()
	ctx := context.Background()
	start := time.Now()
	if _, err := reads.overview(ctx); err != nil {
		t.Fatal(err)
	}
	projects, err := reads.projects(ctx)
	if err != nil || len(projects.Projects) != 1 || len(projects.Projects[0].Main.GitControls.Actions) != 3 {
		t.Fatal(projects, err)
	}
	if _, err := reads.containers(ctx); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(count)
	if err != nil {
		t.Fatal(err)
	}
	total, status := strings.Count(string(calls), "\n"), strings.Count(string(calls), " status ")
	t.Logf("cold Git %d status %d Docker %d in %v", total, status, scans.Load(), time.Since(start))
	if total > 18 || status != 1 || scans.Load() != 1 {
		t.Fatal("inventory budget exceeded")
	}

	// Two simultaneous browser refreshes of all three endpoints.
	if err := os.Truncate(count, 0); err != nil {
		t.Fatal(err)
	}
	scans.Store(0)
	reads = newDashboardReads()
	start = time.Now()
	done := make(chan error, 6)
	for range 2 {
		go func() { _, err := reads.containers(ctx); done <- err }()
		go func() { _, err := reads.overview(ctx); done <- err }()
		go func() { _, err := reads.projects(ctx); done <- err }()
	}
	for range 6 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	calls, err = os.ReadFile(count)
	if err != nil {
		t.Fatal(err)
	}
	concurrent := strings.Count(string(calls), "\n")
	t.Logf("overlapping Git %d status %d Docker %d in %v", concurrent, strings.Count(string(calls), " status "), scans.Load(), time.Since(start))
	if concurrent != total || strings.Count(string(calls), " status ") != 1 || scans.Load() != 1 {
		t.Fatal("overlapping reads duplicated probes")
	}
}
