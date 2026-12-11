package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestJobBounds(t *testing.T) {
	for _, size := range []int{2 << 20, 127} {
		var j job
		payload := append(bytes.Repeat([]byte("x"), (2<<20)-4), []byte("tail")...)
		for part := range slices.Chunk(payload, size) {
			if n, err := j.Write(part); err != nil || n != len(part) {
				t.Fatalf("short write: %d bytes, %v", n, err)
			}
		}
		retained, next, _, _, gap := j.since(0)
		if len(retained) != 1<<20 || !gap || next != int64(len(payload)) || retained != string(payload[1<<20:]) {
			t.Errorf("chunk size %d: retained %d of %d bytes at cursor %d", size, len(retained), len(payload), next)
		}
		if tail, n, _, _, gap := j.since(next - 4); tail != "tail" || n != next || gap {
			t.Fatalf("current poll %q %d %v", tail, n, gap)
		}
		if text, _, _, _, gap := j.since(1 << 20); text != retained || gap {
			t.Fatal("wrong gap at ring boundary")
		}
	}
	var j job
	j.Write([]byte("a\xe2\x82"))
	if text, next, _, _, _ := j.since(0); text != "a" || next != 1 {
		t.Errorf("published a partial rune %q at cursor %d", text, next)
	}
	j.Write([]byte("\xac"))
	if text, next, _, _, gap := j.since(1); text != "€" || next != 4 || gap {
		t.Fatal(text, next, gap)
	}
	j.Write(bytes.Repeat([]byte("y"), (1<<20)-2))
	if text, next, _, _, gap := j.since(0); !gap || len(text) != (1<<20)-2 || text[0] != 'y' || next != (1<<20)+2 {
		t.Fatal(len(text), next, gap)
	}
}

func TestJobIdleExpiryAndRetention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newActionHandler().jobs
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go s.cleanup(ctx)
		swap(t, &runAction, func(plannedAction, *job) error { return fail("final failure") })
		for i := 1; i <= 33; i++ {
			j, err := s.start(plannedAction{target: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			text, _, done, ok, _ := j.since(0)
			if !done || ok || !strings.HasSuffix(text, "final failure\n") {
				t.Fatalf("incomplete final state %q %v %v", text, done, ok)
			}
			time.Sleep(time.Millisecond)
		}
		if s.get("1") != nil || s.get("2") == nil || s.get("33") == nil {
			t.Fatal("wrong finished jobs retained")
		}
		time.Sleep(time.Hour - time.Minute)
		synctest.Wait()
		if s.get("33") == nil {
			t.Fatal("job expired early")
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if s.get("33") != nil {
			t.Fatal("job retained after idle expiry")
		}
	})
}

func TestJobActiveLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newActionHandler().jobs
		release := make(chan struct{})
		defer close(release)
		swap(t, &runAction, func(plannedAction, *job) error { <-release; return nil })
		for i := 0; i < 8; i++ {
			if _, err := s.start(plannedAction{target: strconv.Itoa(i)}); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if _, err := s.start(plannedAction{target: "other"}); err == nil {
			t.Error("accepted ninth active job")
		}
		synctest.Wait()
	})
}

func TestJobDeadlineHelper(t *testing.T) {
	if os.Getenv("DEVKIT_TEST_JOB") == "" {
		t.Skip("disposable child only")
	}
	// The production Git adapter starts a separate group for Git and SSH.
	if err := controlGit(".", "fetch"); err == nil {
		t.Fatal("unexpected success")
	}
	fmt.Println("nested group reaped")
}

func TestJobDeadline(t *testing.T) {
	swap(t, &jobTimeout, 750*time.Millisecond)
	root := t.TempDir()
	t.Setenv("DEVKIT_TEST_JOB", "yes")
	t.Setenv("HOME", root)
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(root, "git"), []byte("#!/bin/sh\necho started >> starts\n(sleep 1.5; touch late) & wait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var j job
	err := runAction(plannedAction{dir: root, args: []string{"-test.run=^TestJobDeadlineHelper$"}}, &j)
	if err == nil || !strings.Contains(err.Error(), "partial") {
		t.Errorf("expected partial work warning, got %v", err)
	}
	output, _, _, _, _ := j.since(0)
	if !strings.Contains(output, "nested group reaped") {
		t.Errorf("child didn't reap group: %s", output)
	}
	time.Sleep(1600 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "late")); !os.IsNotExist(err) {
		t.Error("nested helper survived deadline")
	}
	if data, err := os.ReadFile(filepath.Join(root, "starts")); err != nil || string(data) != "started\n" {
		t.Errorf("unexpected attempts %q, %v", data, err)
	}
}

func TestJobPreviewBudget(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "devkit.json"), []byte(`{"project":"demo","wait_timeout":3600}`), 0600); err != nil {
		t.Fatal(err)
	}
	web := runningWeb("demo-main")
	web.Config.Labels["devkit.repository"] = root + "/.git"
	web.Config.Labels["devkit.worktree"] = root
	web.Config.Labels["devkit.wait-timeout"] = "3000"
	swap(t, &hostContainers, withDashboardContainers(web))
	swap(t, &freshDashboardTrees, func(context.Context, string) ([]worktree, error) { return []worktree{{root, "main"}}, nil })
	p, err := planAction(actionRequest{Action: "live", Worktree: root})
	if err != nil || p.timeout < time.Hour {
		t.Fatal(p.timeout, err)
	}
	p, err = planAction(actionRequest{Action: "start", Preview: "demo-main"})
	if err != nil || p.timeout < 50*time.Minute {
		t.Fatal(p.timeout, err)
	}
}

func TestJobGroupGraceKeepsTargetBusy(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The leader exits on TERM. Its child ignores TERM and could otherwise
	// run after the leader's target becomes available to another action.
	cmd := exec.CommandContext(ctx, "sh", "-c", `
trap 'echo stopping; exit 0' TERM
(trap '' TERM; echo ready; sleep 1.6; echo late > late) &
wait`)
	cmd.Dir = root
	swap(t, &runAction, func(_ plannedAction, j *job) error {
		cmd.Stdout, cmd.Stderr = j, j
		return runJobCommand(ctx, cmd)
	})
	s := newActionHandler().jobs
	p := plannedAction{target: "fixture"}
	j, err := s.start(p)
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(marker string) {
		t.Helper()
		until := time.Now().Add(4 * time.Second)
		for time.Now().Before(until) {
			text, _, done, _, _ := j.since(0)
			if strings.Contains(text, marker) {
				return
			}
			if done {
				t.Fatalf("missing %s: %q", marker, text)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("job didn't report", marker)
	}
	waitFor("ready")
	cancel()
	waitFor("stopping")
	if _, err := s.start(p); err == nil {
		t.Fatal("released target while cancellation was pending")
	}
	waitFor("partial")
	time.Sleep(700 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "late")); !os.IsNotExist(err) {
		t.Error("command helper survived group cancellation")
	}
}

func TestJobResidualChildAfterLeaderExit(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "(trap '' TERM; echo ready; sleep 1.6; echo late > late) & exit 0")
	cmd.Dir = root
	var j job
	cmd.Stdout, cmd.Stderr = &j, &j
	if err := runJobCommand(ctx, cmd); err == nil || !strings.Contains(err.Error(), "partial") {
		t.Errorf("expected incomplete command warning: %v", err)
	}
	if text, _, _, _, _ := j.since(0); !strings.Contains(text, "ready") {
		t.Fatalf("helper did not inherit output pipe: %q", text)
	}
	time.Sleep(800 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "late")); !os.IsNotExist(err) {
		t.Error("residual helper survived leader exit")
	}
}
