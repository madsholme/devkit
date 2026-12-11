package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecExactLiveTarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := newGitRepo(t)
	t.Chdir(repo.root)
	if err := os.WriteFile(filepath.Join(repo.root, "devkit.json"), []byte(`{"project":"demo","web_service":"app"}`), 0600); err != nil {
		t.Fatal(err)
	}
	// Capture the real docker exec invocation without touching a Docker daemon.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$EXEC_RECORD\"\nexit 23\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	app := webContainer("app", true, "healthy", true)
	app.ID = strings.Repeat("a", 64)
	maps.Copy(app.Config.Labels, map[string]string{
		managedLabel: "true", "devkit.preview": "demo-main", "devkit.worktree": repo.root,
		"devkit.repository": repo.common, "devkit.identity": "main", "devkit.branch": "main",
	})
	other := func(key, value string) container {
		c := app
		c.ID = strings.Repeat("b", 64)
		c.Config.Labels = maps.Clone(app.Config.Labels)
		c.Config.Labels[key] = value
		return c
	}
	old := other("devkit.preview", "demo-old")
	old.Config.Labels["devkit.identity"], old.Config.Labels["devkit.branch"] = "old", "old"
	db := other("com.docker.compose.service", "db")
	foreign := other("devkit.repository", repo.temp+"/foreign/.git")
	stopped := app
	stopped.State.Running, stopped.State.Status = false, "exited"
	paused := app
	paused.State.Status = "paused"
	recreated := app
	recreated.ID = strings.Repeat("c", 64)
	short := app
	short.ID = app.ID[:12]
	detached := other("devkit.preview", "demo-detached")
	detached.Config.Labels["devkit.identity"], detached.Config.Labels["devkit.branch"] = "detached-"+digest(repo.root)[:10], ""

	for _, tc := range []struct {
		name, service string
		rows          []container
		wantID        string
	}{
		{"previous branch first", "", []container{old, app}, app.ID},
		{"current branch first", "", []container{app, old}, app.ID},
		{"explicit service", "db", []container{app, db}, db.ID},
		{"share connector", "", []container{other("devkit.service", "share"), app}, app.ID},
		{"unmanaged", "", []container{other(managedLabel, "false")}, ""},
		{"foreign clone", "", []container{foreign}, ""},
		{"conflicting ownership", "", []container{app, foreign}, ""},
		{"wrong project", "", []container{other("devkit.project", "other")}, ""},
		{"missing identity", "", []container{other("devkit.identity", "")}, ""},
		{"conflicting branch", "", []container{other("devkit.branch", "old")}, ""},
		{"duplicate service", "", []container{app, recreated}, ""},
		{"duplicate preview", "", []container{app, other("devkit.preview", "demo-second")}, ""},
		{"stopped", "", []container{old, stopped}, ""},
		{"paused", "", []container{paused}, ""},
		{"short ID", "", []container{short}, ""},
		{"recreated", "", []container{app}, ""},
		{"branch changed", "", []container{app, old}, ""},
		{"checkout changed", "", []container{app}, ""},
		{"detached HEAD", "", []container{app, detached}, detached.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := filepath.Join(t.TempDir(), "args")
			t.Setenv("EXEC_RECORD", record)
			if tc.name == "detached HEAD" {
				repo.git("switch", "--detach")
				defer repo.git("switch", "main")
			}
			reads := 0
			swap(t, &observeContainers, func(ctx context.Context) ([]container, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("unbounded lookup")
				}
				reads++
				if tc.name == "recreated" && reads == 2 {
					return []container{recreated}, nil
				}
				if tc.name == "checkout changed" && reads == 1 {
					t.Chdir(repo.temp)
				}
				if tc.name == "branch changed" && reads == 1 {
					repo.git("switch", "-c", "old")
					t.Cleanup(func() { repo.git("switch", "main") })
				}
				return tc.rows, nil
			})
			code, err := execLive(tc.service, []string{"run", "two words"})
			got, readErr := os.ReadFile(record)
			if tc.wantID == "" {
				if err == nil || !os.IsNotExist(readErr) {
					t.Fatalf("unsafe execution: %q, err=%v", got, err)
				}
				if tc.name == "missing identity" && !strings.Contains(err.Error(), "identity") {
					t.Fatal(err)
				}
				return
			}
			want := fmt.Sprintf("exec\n-i\n-u\n%d:%d\n%s\nrun\ntwo words\n", os.Getuid(), os.Getgid(), tc.wantID)
			if err != nil || code != 23 || string(got) != want {
				t.Fatalf("got %q, code=%d, err=%v, want %q", got, code, err, want)
			}
		})
	}
}
