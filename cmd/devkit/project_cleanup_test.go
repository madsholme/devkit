package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cleanupRepo(t *testing.T) (*gitRepo, *[]container) {
	t.Helper()
	r := newGitRepo(t)
	t.Chdir(r.root)
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	t.Setenv("DEVKIT_STATE_DIR", t.TempDir())
	rows := []container{}
	swap(t, &hostContainers, func(context.Context) ([]container, error) { return rows, nil })
	swap(t, &vmProbe, func(context.Context, ...string) (string, error) { return "", nil })
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) { return nil, nil })
	return r, &rows
}

func addCleanupPreview(t *testing.T, r *gitRepo, rows *[]container, id, branch, letter, status string) string {
	c := cleanupContainer(r.common, id, letter, status)
	l := c.Config.Labels
	l["devkit.mode"], l["devkit.branch"], l["devkit.identity"], l["devkit.worktree"], l["devkit.project"] = "live", branch, branch, r.root, "demo"
	*rows = append(*rows, c)
	return saveCleanupFixture(t, r.common, id, l)
}

type cleanupOutput struct {
	Data struct {
		Confirmation string `json:"confirmation"`
		Targets      []struct{ Kind, ID, Outcome, Action, Reason string }
	}
}

func cleanupCLIResult(t *testing.T, code int, args ...string) cleanupOutput {
	t.Helper()
	var b bytes.Buffer
	old := stdout
	stdout = io.Writer(&b)
	defer func() { stdout = old }()
	got, err := dispatch(append([]string{"project", "cleanup", "--json"}, args...))
	var out cleanupOutput
	if got != code || err != nil || json.Unmarshal(b.Bytes(), &out) != nil || strings.Contains(b.String(), "SENTINEL") {
		t.Fatalf("%v: %d %v %s", args, got, err, b.String())
	}
	return out
}

func TestProjectCleanupBranchReviewAndDrift(t *testing.T) {
	r, rows := cleanupRepo(t)
	path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
	addCleanupPreview(t, r, rows, "demo-main-2", "main-2", "b", "exited")
	p := cleanupCLIResult(t, 0, "--branch", "main")
	if len(p.Data.Targets) != 1 || p.Data.Targets[0].ID != "demo-main" || p.Data.Targets[0].Action != "stop" || p.Data.Confirmation == "" {
		t.Fatal(p)
	}
	cleanupCLIResult(t, 1, "--all", "--confirm", p.Data.Confirmation)
	cleanupCLIResult(t, 1, "--branch", "main", "--previews", "remove", "--confirm", p.Data.Confirmation)
	(*rows)[0].ID = strings.Repeat("c", 64)
	cleanupCLIResult(t, 1, "--branch", "main", "--confirm", p.Data.Confirmation)
	if !isFile(path) {
		t.Fatal("lost saved data")
	}
	for _, args := range [][]string{{}, {"--all", "--branch", "main"}, {"--all", "--yes"}, {"--branch", ""}, {"--all", "--vms", "purge"}} {
		cleanupCLIResult(t, 2, args...)
	}
}

func TestProjectCleanupMembershipDriftAndAutoRemove(t *testing.T) {
	r, rows := cleanupRepo(t)
	addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
	p := cleanupCLIResult(t, 0, "--all")
	r.git("switch", "-c", "replacement")
	if next := cleanupCLIResult(t, 0, "--all"); next.Data.Confirmation == p.Data.Confirmation {
		t.Fatal("confirmation survived checkout change")
	}
	(*rows)[0].HostConfig.AutoRemove = true
	if next := cleanupCLIResult(t, 0, "--all"); next.Data.Confirmation != "" || next.Data.Targets[0].Outcome != "pending" {
		t.Fatal("stop could delete the container", next)
	}
}

func TestProjectCleanupVMAndPendingSecrets(t *testing.T) {
	r, _ := cleanupRepo(t)
	secretFixture(t)
	stop, err := startSecretSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	run := cleanupTestRun(t, r.root)
	ids := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "branch", Key: "KEY", Value: "SENTINEL"})
	run(secretRequest{Operation: "set", Scope: "project", Key: "PARENT", Value: "SENTINEL"})
	config := filepath.Join(r.root, "devkit.json")
	if err := os.WriteFile(config, []byte(`{"project":"demo","vms":[{"name":"lab"}],"opaque":"SENTINEL"}`), 0600); err != nil {
		t.Fatal(err)
	}
	keep := cleanupCLIResult(t, 0, "--branch", "main")
	if len(keep.Data.Targets) != 2 || keep.Data.Targets[0].Outcome != "kept" || keep.Data.Targets[1].Outcome != "pending" {
		t.Fatal(keep)
	}
	p := cleanupCLIResult(t, 0, "--branch", "main", "--vms", "unregister")
	if p.Data.Confirmation == "" {
		t.Fatal(p)
	}
	res := cleanupCLIResult(t, 1, "--branch", "main", "--vms", "unregister", "--confirm", p.Data.Confirmation)
	if len(cleanupEntries(t, r.root)) != 0 || res.Data.Targets[0].Outcome != "unregistered" || res.Data.Targets[1].Outcome != "pending" || cleanupTestRegistry(t).Resources[ids.Branch].State != "active" {
		t.Fatal(res)
	}
	r.git("switch", "--detach")
	p = cleanupCLIResult(t, 0, "--branch", "main")
	if p.Data.Confirmation == "" {
		t.Fatal(p)
	}
	cleanupCLIResult(t, 0, "--branch", "main", "--confirm", p.Data.Confirmation)
	reg := cleanupTestRegistry(t)
	if reg.Resources[ids.Branch].State != "retired" || reg.Resources[ids.Project].State != "active" || reg.Resources[ids.Worktree].State != "active" {
		t.Fatal("branch scope leaked")
	}
	p = cleanupCLIResult(t, 0, "--all")
	if p.Data.Confirmation == "" {
		t.Fatal(p)
	}
	run(secretRequest{Operation: "set", Scope: "project", Key: "LATER", Value: "SENTINEL"})
	cleanupCLIResult(t, 1, "--all", "--confirm", p.Data.Confirmation)
	if cleanupTestRegistry(t).Resources[ids.Project].State != "active" {
		t.Fatal("secret revision drift retired the project")
	}
	p = cleanupCLIResult(t, 0, "--all")
	cleanupCLIResult(t, 0, "--all", "--confirm", p.Data.Confirmation)
	reg = cleanupTestRegistry(t)
	if reg.Resources[ids.Project].State != "retired" || reg.Resources[ids.Worktree].State != "retired" {
		t.Fatal("project cascade skipped")
	}
}

func TestProjectCleanupMissingDocker(t *testing.T) {
	r, rows := cleanupRepo(t)
	path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
	swap(t, &hostContainers, func(context.Context) ([]container, error) { return nil, errors.New("SENTINEL") })
	p := cleanupCLIResult(t, 1, "--all")
	if p.Data.Confirmation != "" || !isFile(path) {
		t.Fatal(p)
	}
}

func TestProjectCleanupStopRemoveAndPartial(t *testing.T) {
	r, rows := cleanupRepo(t)
	a := addCleanupPreview(t, r, rows, "a-live", "main", "a", "running")
	b := addCleanupPreview(t, r, rows, "b-stopped", "main", "b", "exited")
	d := addCleanupPreview(t, r, rows, "d-other", "other", "d", "running")
	sidecar := cleanupContainer(r.common, "a-live", "c", "exited")
	*rows = append(*rows, sidecar)
	called := 0
	swap(t, &quietComposeCleanup, func(_ context.Context, path string, args ...string) error {
		called++
		switch strings.Join(args, " ") {
		case "stop":
			if path != a {
				t.Fatal("wrong stop", path)
			}
			(*rows)[0].State.Running = false
			(*rows)[0].State.Status = "exited"
		case "down --volumes --remove-orphans":
			if path == b {
				return errors.New("SENTINEL")
			}
			if path != a {
				t.Fatal("wrong removal", path)
			}
			*rows = []container{(*rows)[1], (*rows)[2]}
		default:
			t.Fatal("unexpected compose", args)
		}
		return nil
	})
	p := cleanupCLIResult(t, 0, "--branch", "main")
	if len(p.Data.Targets) != 2 || p.Data.Targets[1].Outcome != "kept" || called != 0 {
		t.Fatal(p)
	}
	res := cleanupCLIResult(t, 0, "--branch", "main", "--confirm", p.Data.Confirmation)
	if called != 1 || !isFile(a) || res.Data.Targets[0].Outcome != "stopped" {
		t.Fatal(res)
	}
	p = cleanupCLIResult(t, 0, "--all", "--previews", "remove")
	res = cleanupCLIResult(t, 1, "--all", "--previews", "remove", "--confirm", p.Data.Confirmation)
	if called != 3 || isFile(a) || !isFile(b) || !isFile(d) || res.Data.Targets[0].Outcome != "removed" || res.Data.Targets[1].Outcome != "failed" || res.Data.Targets[2].Outcome != "not_attempted" {
		t.Fatal(res)
	}
}

func TestProjectCleanupLinkedVMAndForeignConflict(t *testing.T) {
	r, rows := cleanupRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "-b", "feature/a", linked)
	if err := os.WriteFile(filepath.Join(linked, "devkit.json"), []byte(`{"project":"demo","vms":[{"name":"lab"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
	*rows = append(*rows, cleanupContainer("/foreign", "demo-main", "b", "running"))
	p := cleanupCLIResult(t, 0, "--branch", "main")
	if p.Data.Confirmation != "" || len(p.Data.Targets) != 1 || p.Data.Targets[0].Outcome != "pending" {
		t.Fatal(p)
	}
	p = cleanupCLIResult(t, 0, "--branch", "feature/a", "--vms", "unregister")
	if p.Data.Confirmation == "" || p.Data.Targets[0].Kind != "vm" {
		t.Fatal(p)
	}
	cleanupCLIResult(t, 0, "--branch", "feature/a", "--vms", "unregister", "--confirm", p.Data.Confirmation)
	if len(cleanupEntries(t, linked)) != 0 {
		t.Fatal("linked guest remains")
	}
}

func TestProjectCleanupExistingStackOptIn(t *testing.T) {
	r, rows := cleanupRepo(t)
	if err := os.WriteFile(configPath(), []byte(`{"projects_dir":"`+r.temp+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.root, "devkit.json"), []byte(`{"project":"demo","existing_compose":[{"project":"db","working_dir":"."}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	c := cleanupContainer("", "db", "a", "running")
	c.Name = "/db"
	c.Config.Labels = map[string]string{"com.docker.compose.project": "db", "com.docker.compose.project.working_dir": r.root}
	*rows = []container{c}
	if p := cleanupCLIResult(t, 0, "--all"); p.Data.Confirmation != "" || p.Data.Targets[0].Outcome != "kept" {
		t.Fatal(p)
	}
	swap(t, &containerStopRun, func(ctx context.Context, args []string) error {
		if strings.Join(args, " ") != "docker stop --timeout -1 "+c.ID {
			t.Fatal(args)
		}
		(*rows)[0].State.Running = false
		(*rows)[0].State.Status = "exited"
		return nil
	})
	p := cleanupCLIResult(t, 0, "--all", "--external", "stop")
	cleanupCLIResult(t, 0, "--all", "--external", "stop", "--confirm", p.Data.Confirmation)
	if (*rows)[0].State.Running {
		t.Fatal("external container still running")
	}
}

func TestProjectCleanupDashboard(t *testing.T) {
	server, started, release := webHost(t)
	defer close(release)
	r := newGitRepo(t)
	rows := []container{}
	addCleanupPreview(t, r, &rows, "demo-main", "main", "a", "running")
	swap(t, &hostContainers, func(context.Context) ([]container, error) { return rows, nil })
	swap(t, &freshDashboardTrees, func(context.Context, string) ([]worktree, error) { return []worktree{{r.root, "main"}}, nil })
	swap(t, &vmProbe, func(context.Context, ...string) (string, error) { return "", nil })
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) { return nil, nil })
	body := map[string]any{"action": "project-cleanup", "worktree": r.root, "cleanup": map[string]any{"branch": "main"}}
	send := func(path, cookie string, want int) string {
		resp, text := post(t, server, path, server.URL, cookie, body)
		if resp.StatusCode != want {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, text)
		}
		return text
	}
	const plan = "/api/cleanup-plan"
	send(plan, "", 401)
	resp, _ := post(t, server, "/api/login", server.URL, "", map[string]string{"password": "dashboard-password"})
	cookie := resp.Cookies()[0].Value
	if res, _ := post(t, server, plan, "https://evil.example", cookie, body); res.StatusCode != 403 {
		t.Fatal(res.StatusCode)
	}
	body["worktree"] = t.TempDir()
	send(plan, cookie, 400)
	body["worktree"] = r.root
	var review struct{ Confirmation string }
	if err := json.Unmarshal([]byte(send(plan, cookie, 200)), &review); err != nil || review.Confirmation == "" {
		t.Fatal(err)
	}
	send("/api/action", cookie, 400)
	body["confirm"] = review.Confirmation
	body["cleanup"] = map[string]any{"all": true}
	send("/api/action", cookie, 400)
	body["cleanup"] = map[string]any{"branch": "main"}
	send("/api/action", cookie, 200)
	job := <-started
	if job.dir != r.root || !strings.Contains(strings.Join(job.args, " "), "project cleanup --branch main") || job.args[len(job.args)-1] != review.Confirmation {
		t.Fatal(job)
	}
}

func TestProjectCleanupSharedPreviewDrift(t *testing.T) {
	for _, drift := range []string{"none", "model", "container"} {
		t.Run(drift, func(t *testing.T) {
			r, rows := cleanupRepo(t)
			path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
			model, err := readCompose(path)
			if err != nil {
				t.Fatal(err)
			}
			web := object(object(model, "services"), "web")
			object(web, "labels")["devkit.web"] = "true"
			web["environment"] = map[string]any{"DEVKIT_PUBLIC_URL": "https://demo.example"}
			if err := writeCompose(path, model); err != nil {
				t.Fatal(err)
			}
			share := cleanupContainer(r.common, "demo-main", "b", "running")
			share.Config.Labels["devkit.service"] = "share"
			delete(share.Config.Labels, "com.docker.compose.project")
			*rows = append(*rows, share)
			swap(t, &quietUnshare, func(_ context.Context, id string) error {
				*rows = (*rows)[:1]
				delete(object(web, "environment"), "DEVKIT_PUBLIC_URL")
				switch drift {
				case "model":
					web["image"] = "unexpected"
				case "container":
					(*rows)[0].ID = strings.Repeat("c", 64)
				}
				return writeCompose(path, model)
			})
			called := false
			swap(t, &quietComposeCleanup, func(context.Context, string, ...string) error {
				called = true
				(*rows)[0].State.Running = false
				(*rows)[0].State.Status = "exited"
				return nil
			})
			p := cleanupCLIResult(t, 0, "--all")
			want := 1
			if drift == "none" {
				want = 0
			}
			cleanupCLIResult(t, want, "--all", "--confirm", p.Data.Confirmation)
			if called != (drift == "none") {
				t.Fatal("unexpected compose invocation", called)
			}
		})
	}
}

func TestProjectCleanupFinalPreflight(t *testing.T) {
	for _, tc := range []struct{ action, change string }{
		{"stop", "replacement"}, {"remove", "replacement"},
		{"stop", "auto-remove"}, {"remove", "auto-remove"},
		{"remove", "model"}, {"stop", "cancel"}, {"remove", "cancel"},
	} {
		t.Run(tc.action+"/"+tc.change, func(t *testing.T) {
			r, rows := cleanupRepo(t)
			path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
			p, err := planProjectCleanup(t.Context(), r.root, cleanupChoices{All: true, Previews: tc.action, Secrets: "keep"})
			if err != nil || p.Confirmation == "" {
				t.Fatalf("plan: %+v %v", p, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			scans, calls := 0, 0
			swap(t, &hostContainers, func(context.Context) ([]container, error) {
				scans++
				if scans == 2 {
					switch tc.change {
					case "replacement":
						(*rows)[0].ID = strings.Repeat("b", 64)
					case "auto-remove":
						(*rows)[0].HostConfig.AutoRemove = true
					case "model":
						model, err := readCompose(path)
						if err != nil {
							t.Fatal(err)
						}
						object(object(model, "services"), "web")["image"] = "changed"
						if err := writeCompose(path, model); err != nil {
							t.Fatal(err)
						}
					case "cancel":
						cancel()
					}
				}
				return *rows, nil
			})
			swap(t, &quietComposeCleanup, func(context.Context, string, ...string) error { calls++; *rows = nil; return nil })
			err = p.execute(ctx, p.Confirmation)
			if err == nil || scans != 2 || calls != 0 || p.Targets[0].Outcome != "failed" || !isFile(path) {
				t.Fatalf("scans=%d calls=%d outcome=%v err=%v", scans, calls, p.Targets[0].Outcome, err)
			}
		})
	}
}

func TestProjectCleanupLegacySources(t *testing.T) {
	for _, tc := range []string{"consistent", "service conflict", "connector conflict", "late conflict"} {
		t.Run(tc, func(t *testing.T) {
			r, rows := cleanupRepo(t)
			path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
			model, err := readCompose(path)
			if err != nil {
				t.Fatal(err)
			}
			delete(object(object(object(model, "services"), "web"), "labels"), "devkit.worktree")
			if err = writeCompose(path, model); err != nil {
				t.Fatal(err)
			}
			other := cleanupContainer(r.common, "demo-main", "b", "exited")
			other.Config.Labels["com.docker.compose.service"] = "db"
			other.Config.Labels["devkit.worktree"] = r.root
			if tc == "connector conflict" {
				delete(other.Config.Labels, "com.docker.compose.project")
				other.Config.Labels["devkit.service"] = "share"
			}
			conflict := tc == "connector conflict" || tc == "service conflict"
			if conflict {
				other.Config.Labels["devkit.worktree"] += "-other"
			}
			*rows = append(*rows, other)
			p, err := planProjectCleanup(t.Context(), r.root, cleanupChoices{All: true, Previews: "remove", Secrets: "keep"})
			if err != nil || len(p.Targets) != 1 {
				t.Fatalf("plan: %+v %v", p, err)
			}
			if conflict {
				if p.Confirmation != "" || p.Targets[0].Outcome != "pending" {
					t.Fatal("conflicting group approved", p.Targets[0])
				}
				return
			}
			scans, calls := 0, 0
			swap(t, &hostContainers, func(context.Context) ([]container, error) {
				scans++
				if tc == "late conflict" && scans == 2 {
					other.Config.Labels["devkit.worktree"] += "-other"
				}
				return *rows, nil
			})
			swap(t, &quietComposeCleanup, func(context.Context, string, ...string) error { calls++; *rows = nil; return nil })
			err = p.execute(t.Context(), p.Confirmation)
			if tc == "consistent" {
				if err != nil || calls != 1 || isFile(path) {
					t.Fatalf("consistent group rejected: %v", err)
				}
			} else if err == nil || calls != 0 || !isFile(path) {
				t.Fatal("changed group removed")
			}
		})
	}
}

func TestProjectCleanupCancelDocker(t *testing.T) {
	r, rows := cleanupRepo(t)
	path := addCleanupPreview(t, r, rows, "demo-main", "main", "a", "running")
	addCleanupPreview(t, r, rows, "other-main", "main", "b", "running")
	p, err := planProjectCleanup(t.Context(), r.root, cleanupChoices{All: true, Previews: "remove", Secrets: "keep"})
	if err != nil || p.Confirmation == "" {
		t.Fatalf("plan: %+v %v", p, err)
	}
	fake := t.TempDir()
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte("#!/bin/sh\ntouch started\n(sleep 0.6; touch late) & wait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.execute(ctx, p.Confirmation) }()
	for !isFile("started") && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	err = <-done
	if err == nil || !isFile("started") || !isFile(path) || p.Targets[0].Outcome != "failed" || p.Targets[1].Outcome != "not_attempted" {
		t.Fatalf("unexpected cancellation outcome: %v %v", p.Targets, err)
	}
	time.Sleep(700 * time.Millisecond)
	if isFile("late") {
		t.Fatal("Docker child continued after cancellation")
	}
}
