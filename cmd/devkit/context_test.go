package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextFullIdentityAndPartialInventory(t *testing.T) {
	repo := newGitRepo(t)
	t.Chdir(repo.root)
	os.WriteFile(filepath.Join(repo.root, "dirty.txt"), []byte("private"), 0600)
	swap(t, &observeContainers, func(context.Context) ([]container, error) { return nil, fail("secret-SENTINEL") })
	code, r := validationCLI(t, "context", "--json")
	b := string(mustJSON(t, r))
	if code != 1 || r["complete"] != false || !strings.Contains(b, repo.commit) || !strings.Contains(b, `"dirty":true`) || strings.Contains(b, "SENTINEL") {
		t.Fatal(b)
	}
}
func TestListingJSONPreservesFullCommit(t *testing.T) {
	sha := strings.Repeat("a", 40)
	c := container{}
	c.Config.Labels = map[string]string{managedLabel: "true", "devkit.web": "true", "devkit.preview": "demo", "devkit.mode": "review", "devkit.commit": sha, "secret": "SENTINEL"}
	swap(t, &observeContainers, func(context.Context) ([]container, error) { return []container{c}, nil })
	code, r := validationCLI(t, "ls", "--json")
	b := string(mustJSON(t, r))
	if code != 0 || !strings.Contains(b, `"saved_known":false`) || !strings.Contains(b, `"status":"warn"`) || !strings.Contains(b, sha) || strings.Contains(b, "SENTINEL") {
		t.Fatal(b)
	}
}
func TestDoctorJSONNeverSerializesDetail(t *testing.T) {
	r := doctorReport([]check{bad("docker", "secret SENTINEL"), warn("share", "credential %s", "SENTINEL")}, false)
	b := string(mustJSON(t, r))
	if strings.Contains(b, "SENTINEL") || r.exitCode() != 1 || r.Complete {
		t.Fatal(b)
	}
	if doctorReport([]check{warn("agent-context", "private")}, true).exitCode() != 1 {
		t.Fatal("agents warnings must fail")
	}
	if doctorReport([]check{warn("share", "private")}, false).exitCode() != 0 {
		t.Fatal("host warnings must preserve success")
	}
}

func reportContainer(repo *gitRepo, id string) container {
	c := labelled(map[string]string{managedLabel: "true", "devkit.mode": "live", "devkit.preview": id, "devkit.project": "demo", "devkit.repository": repo.common, "devkit.worktree": repo.root, "devkit.branch": "main", "devkit.identity": "main", "devkit.web": "true", "devkit.commit": repo.commit, "com.docker.compose.service": "web"})
	c.ID = id + "-web"
	return c
}

func saveReportModel(t *testing.T, repo *gitRepo, id string, labels map[string]string) string {
	t.Helper()
	dir := runDir(repo.common, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "compose.json")
	if err := writeCompose(path, map[string]any{"services": map[string]any{"web": map[string]any{"labels": labels, "environment": map[string]string{"TOKEN": "SENTINEL"}}}}); err != nil {
		t.Fatal(err)
	}
	return path
}

func reportViews(t *testing.T, command string, wantCode int) []any {
	t.Helper()
	code, r := validationCLI(t, command, "--json")
	checks := string(mustJSON(t, r["checks"]))
	if code != wantCode || r["complete"] != (wantCode == 0) || strings.Contains(string(mustJSON(t, r)), "SENTINEL") || strings.Contains(checks, os.TempDir()) || (code != 0 && checks == "[]") {
		t.Errorf("%s returned %d: %v", command, code, r)
	}
	return r["data"].(map[string]any)["previews"].([]any)
}

func TestListingJSONSavedEvidence(t *testing.T) {
	repo := newGitRepo(t)
	t.Chdir(repo.root)
	web := reportContainer(repo, "demo")
	saveReportModel(t, repo, "demo", web.Config.Labels)
	absent := reportContainer(repo, "missing")
	swap(t, &observeContainers, withDashboardContainers(web, absent))
	probes := 0
	observe := observationCommand
	swap(t, &observationCommand, func(ctx context.Context, args ...string) (string, error) {
		if args[len(args)-1] == "--git-common-dir" {
			probes++
		}
		return observe(ctx, args...)
	})
	for _, cmd := range []string{"ls", "context"} {
		probes = 0
		views := reportViews(t, cmd, 0)
		if probes != 1 {
			t.Errorf("%s checked common directory %d times", cmd, probes)
		}
		if len(views) != 2 {
			t.Fatal(views)
		}
		for i, v := range views {
			row := v.(map[string]any)
			if row["saved"] != (i == 0) || row["saved_known"] != true || row["source_head"] != repo.commit || row["saved_commit"] != repo.commit {
				t.Errorf("%s: %v", cmd, row)
			}
		}
	}
	t.Run("same ID in separate repositories", func(t *testing.T) {
		other := newGitRepo(t)
		second := reportContainer(other, "demo")
		second.ID = "other"
		swap(t, &observeContainers, withDashboardContainers(web, second))
		rows := reportViews(t, "ls", 0)
		if len(rows) != 2 {
			t.Fatal(rows)
		}
		for _, v := range rows {
			row := v.(map[string]any)
			cs := row["containers"].([]any)
			if len(cs) != 1 || row["saved_known"] != true || row["saved"] != (cs[0].(map[string]any)["id"] == web.ID) {
				t.Error(row)
			}
		}
	})
	t.Run("incomplete Docker retains verified saved models", func(t *testing.T) {
		swap(t, &observeContainers, func(context.Context) ([]container, error) { return []container{web}, fail("SENTINEL") })
		for _, cmd := range []string{"ls", "context"} {
			rows := reportViews(t, cmd, 1)
			if len(rows) != 1 || rows[0].(map[string]any)["saved"] != true || rows[0].(map[string]any)["saved_known"] != true {
				t.Error(rows)
			}
		}
	})
	t.Run("saved model without Docker", func(t *testing.T) {
		swap(t, &observeContainers, func(context.Context) ([]container, error) { return nil, fail("SENTINEL") })
		views := reportViews(t, "context", 1)
		if len(views) != 1 || views[0].(map[string]any)["saved"] != true || views[0].(map[string]any)["saved_known"] != true {
			t.Fatal(views)
		}
	})
	t.Run("legacy live branch", func(t *testing.T) {
		legacy := reportContainer(repo, "legacy")
		delete(legacy.Config.Labels, "devkit.worktree")
		delete(legacy.Config.Labels, "devkit.identity")
		saveReportModel(t, repo, "legacy", legacy.Config.Labels)
		swap(t, &observeContainers, withDashboardContainers(legacy))
		rows := reportViews(t, "ls", 0)
		if len(rows) != 1 || rows[0].(map[string]any)["saved"] != true || rows[0].(map[string]any)["saved_known"] != true {
			t.Error(rows)
		}
	})
}

func TestListingJSONUnknownSavedEvidence(t *testing.T) {
	for _, reason := range []string{"invalid JSON", "changed commit", "conflicting service", "linked file", "linked parent", "linked runs", "not Git", "oversize", "other checkout", "wrong project", "wrong saved project", "invalid mode", "unmanaged service"} {
		t.Run(reason, func(t *testing.T) {
			repo := newGitRepo(t)
			t.Chdir(repo.root)
			c := reportContainer(repo, "demo")
			path := saveReportModel(t, repo, "demo", c.Config.Labels)
			rows := []container{c}
			var err error
			switch reason {
			case "invalid JSON":
				err = os.WriteFile(path, []byte("SENTINEL"), 0600)
			case "changed commit":
				c.Config.Labels["devkit.commit"] = strings.Repeat("b", 40)
			case "conflicting service":
				db := reportContainer(repo, "demo")
				db.ID = "db"
				db.Config.Labels["devkit.web"] = "false"
				db.Config.Labels["devkit.identity"] = "other"
				rows = append(rows, db)
			case "other checkout":
				wrong := reportContainer(repo, "demo")
				wrong.Config.Labels["devkit.worktree"] = filepath.Join(repo.temp, "elsewhere")
				wrong.Config.Labels["devkit.url"] = "https://SENTINEL"
				saveReportModel(t, repo, "demo", wrong.Config.Labels)
			case "invalid mode":
				c.Config.Labels["devkit.mode"] = "other"
				saveReportModel(t, repo, "demo", c.Config.Labels)
			case "wrong saved project", "unmanaged service":
				model, readErr := readCompose(path)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if reason == "unmanaged service" {
					object(model, "services")["db"] = map[string]any{"labels": map[string]string{managedLabel: "false"}}
				} else {
					model["name"] = "other"
				}
				err = writeCompose(path, model)
			case "wrong project":
				c.Config.Labels["com.docker.compose.project"] = "unrelated"
			case "linked file", "linked parent", "linked runs":
				if reason == "linked runs" {
					path = filepath.Dir(filepath.Dir(path))
				}
				if reason == "linked parent" {
					path = filepath.Dir(path)
				}
				dst := filepath.Join(repo.temp, "SENTINEL")
				if err = os.Rename(path, dst); err == nil {
					err = os.Symlink(dst, path)
				}
			case "not Git":
				repo.common = filepath.Join(repo.temp, "SENTINEL")
				c.Config.Labels["devkit.repository"] = repo.common
				saveReportModel(t, repo, "demo", c.Config.Labels)
			case "oversize":
				err = os.Truncate(path, 32<<20)
			}
			if err != nil {
				t.Fatal(err)
			}
			swap(t, &observeContainers, withDashboardContainers(rows...))
			for _, cmd := range []string{"ls", "context"} {
				if reason == "not Git" && cmd == "context" {
					continue
				}
				views := reportViews(t, cmd, 1)
				if len(views) != 1 || views[0].(map[string]any)["saved"] != false || views[0].(map[string]any)["saved_known"] != false {
					t.Error(views)
				}
			}
		})
	}
}

func TestListingJSONBoundedInventory(t *testing.T) {
	repo := newGitRepo(t)
	t.Chdir(repo.root)
	web := reportContainer(repo, "demo")
	other := reportContainer(repo, "another")
	delete(other.Config.Labels, managedLabel)
	swap(t, &dockerContainers, func() ([]container, error) { t.Error("unbounded Docker call"); return nil, fail("unavailable") })
	swap(t, &observeContainers, func(ctx context.Context) ([]container, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing observation deadline")
		}
		return []container{web, other}, nil
	})
	for _, cmd := range []string{"ls", "context"} {
		views := reportViews(t, cmd, 0)
		if len(views) != 1 || views[0].(map[string]any)["id"] != "demo" || views[0].(map[string]any)["saved_known"] != true {
			t.Error(views)
		}
	}
}
