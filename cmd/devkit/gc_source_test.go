package main

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestGCSourceEvidence(t *testing.T) {
	r := newGitRepo(t)
	old := filepath.Join(r.temp, "linked\nbranch refs/heads/injected")
	locked := filepath.Join(r.temp, "locked")
	r.git("worktree", "add", "-b", "task", old)
	r.git("worktree", "add", "--lock", "-b", "locked", locked)
	for _, path := range []string{old, locked} {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
	// The registration remains prunable even after the path is reused.
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(r.temp, "dangling")
	if err := os.Symlink("missing", dangling); err != nil {
		t.Fatal(err)
	}
	saved := map[string]map[string]string{
		"replaced":       {"devkit.worktree": old, "devkit.mode": "live"},
		"legacy":         {"devkit.branch": "task", "devkit.mode": "live"},
		"dangling":       {"devkit.worktree": dangling, "devkit.mode": "review"},
		"locked":         {"devkit.worktree": locked, "devkit.mode": "live"},
		"missing-parent": {"devkit.worktree": filepath.Join(r.temp, "missing", "task")},
		"relative":       {"devkit.worktree": "task"},
	}
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) { return saved, nil })
	swap(t, &dockerContainers, withContainers())
	removed, unshared := 0, 0
	swap(t, &destroyPreview, func(string) error { removed++; return nil })
	swap(t, &unshareIfShared, func(string) error { unshared++; return nil })
	var out bytes.Buffer
	swap(t, &stdout, io.Writer(&out))
	if err := gc(true); err != nil || removed != 0 || unshared != 0 || !strings.Contains(out.String(), "Kept") || strings.Contains(out.String(), "Destroying:") {
		t.Errorf("gc: %v, removed %d, unshared %d, %s", err, removed, unshared, out.String())
	}
	code, report := validationCLI(t, "gc", "--json")
	if code != 0 || len(report["checks"].([]any)) != len(saved) {
		t.Errorf("missing warnings: %v", report)
	}
	for _, row := range report["data"].(map[string]any)["targets"].([]any) {
		target := row.(map[string]any)
		if target["outcome"] != "kept" || target["reason"] != "source_unknown" {
			t.Errorf("unsafe selection: %v", target)
		}
	}
	web := labelled(map[string]string{managedLabel: "true", "devkit.preview": "replaced", "devkit.repository": r.common})
	swap(t, &hostContainers, withDashboardContainers(web))
	swap(t, &hostFactsFn, func(context.Context, []container) (any, error) { return nil, nil })
	view, err := newDashboardReads().overview(context.Background())
	if err != nil || len(view.Repositories) != 1 || len(view.Repositories[0].Orphans) != 0 {
		t.Errorf("false orphans: %+v %v", view.Repositories, err)
	}

	// Once the prunable checkout is genuinely absent, both exact previews
	// are collectible. The matching legacy branch is still registered.
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	saved["review"] = map[string]string{"devkit.worktree": old, "devkit.mode": "review"}
	plan, err := planGC(r.root, r.common)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range plan.Targets {
		if (target.Outcome == "planned") != (target.ID == "review" || target.ID == "replaced") {
			t.Errorf("unexpected plan: %+v", target)
		}
	}
}

func TestGCRebindRequiresConfirmedRemoval(t *testing.T) {
	r := newGitRepo(t)
	previous := t.TempDir()
	path := filepath.Join(runDir(r.common, "demo-main"), "compose.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) {
		return map[string]map[string]string{"demo-main": {"devkit.identity": "main", "devkit.mode": "live", "devkit.project": "demo", "devkit.worktree": previous}}, nil
	})
	swap(t, &assertOwner, noOwnerCheck)
	t.Setenv("DEV_DOMAIN", "dev.example.com")
	called := false
	swap(t, &hook, func(string, projectConfig, string, []string) (bool, error) {
		called = true
		return false, fail("stop before rendering")
	})
	if err := preparePreview("live", ""); err == nil || called {
		t.Fatalf("rebound a present path: %v", err)
	}
	if err := os.Remove(previous); err != nil {
		t.Fatal(err)
	}
	if err := preparePreview("live", ""); err == nil || !called {
		t.Fatalf("did not reach prepare after removal: %v", err)
	}
}

func TestGCRefusesChangedEvidence(t *testing.T) {
	r := newGitRepo(t)
	old := filepath.Join(r.temp, "gone")
	r.git("worktree", "add", "-b", "task", old)
	r.git("worktree", "remove", old)
	saved := map[string]map[string]string{
		"a": {"devkit.worktree": old, "devkit.mode": "live"},
		"b": {"devkit.branch": "task", "devkit.mode": "live"},
	}
	swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) { return saved, nil })
	swap(t, &dockerContainers, withContainers())
	swap(t, &destroyPreview, func(string) error { t.Error("destroy after evidence changed"); return nil })
	swap(t, &unshareIfShared, func(string) error { t.Error("unshare after evidence changed"); return nil })
	p, err := planGC(r.root, r.common)
	if err != nil || len(p.Targets) != 2 || p.Targets[0].Outcome != "planned" || p.Targets[1].Outcome != "planned" {
		t.Fatal(p, err)
	}
	for _, change := range []string{"identity", "replacement", "git-failure", "incomplete-list", "permission", "io", "ancestor"} {
		t.Run(change, func(t *testing.T) {
			switch change {
			case "identity":
				saved["a"]["devkit.identity"] = "new"
				defer delete(saved["a"], "devkit.identity")
			case "replacement":
				if err := os.Mkdir(old, 0700); err != nil {
					t.Fatal(err)
				}
				defer os.Remove(old)
			case "permission", "io", "ancestor":
				blocked, problem := old, syscall.EACCES
				if change == "io" {
					problem = syscall.EIO
				} else if change == "ancestor" {
					blocked = r.temp
				}
				swap(t, &worktreeLstat, func(path string) (os.FileInfo, error) {
					if path == blocked {
						return nil, &os.PathError{Op: "lstat", Path: path, Err: problem}
					}
					return os.Lstat(path)
				})
				now, err := planGC(r.root, r.common)
				if err != nil || now.Targets[0].Outcome != "kept" || now.Targets[0].Reason != "source_unknown" {
					t.Fatal(now, err)
				}
			case "git-failure":
				swap(t, &runCommand, func([]string, runOpts) (string, error) { return "", fail("unavailable") })
			case "incomplete-list":
				swap(t, &runCommand, func([]string, runOpts) (string, error) {
					return "worktree " + r.root + "\x00HEAD " + r.commit + "\x00", nil
				})
			}
			result, err := applyGC(p)
			if err == nil || result.Targets[0].Outcome != "failed" || result.Targets[1].Outcome != "not_attempted" {
				t.Fatal(result, err)
			}
		})
	}
}

func TestGCKeepsLegacyOnIncompleteEvidence(t *testing.T) {
	r := newGitRepo(t)
	old := filepath.Join(r.temp, "linked")
	r.git("worktree", "add", "-b", "task", old)
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) {
		return map[string]map[string]string{
			"legacy": {"devkit.branch": "task", "devkit.mode": "live"},
			"exact":  {"devkit.worktree": old, "devkit.mode": "live"},
		}, nil
	})
	swap(t, &worktreeLstat, func(path string) (os.FileInfo, error) {
		if path == old {
			return nil, os.ErrPermission
		}
		return os.Lstat(path)
	})
	plan, err := planGC(r.root, r.common)
	if err != nil || len(plan.Targets) != 2 {
		t.Fatal(plan, err)
	}
	for _, target := range plan.Targets {
		if target.Outcome != "kept" || target.Reason != "source_unknown" {
			t.Fatal(target)
		}
	}
	swap(t, &runCommand, func([]string, runOpts) (string, error) { return "", fail("unavailable") })
	code, report := validationCLI(t, "gc", "--json")
	if code != 1 || report["complete"] != false {
		t.Fatal(code, report)
	}
	rows := report["data"].(map[string]any)["targets"].([]any)
	if len(rows) != 2 {
		t.Fatal(report)
	}
	for _, row := range rows {
		if row.(map[string]any)["outcome"] != "kept" {
			t.Fatal(row)
		}
	}
}

func TestGCRefusesIncompleteLockedRegistration(t *testing.T) {
	for _, file := range []string{"gitdir", "HEAD"} {
		t.Run(file, func(t *testing.T) {
			r := newGitRepo(t)
			old := filepath.Join(r.temp, "offline")
			r.git("worktree", "add", "--lock", "-b", "task", old)
			if err := os.RemoveAll(old); err != nil {
				t.Fatal(err)
			}
			// Git can return success with a missing worktree or a false detached HEAD.
			if err := os.Remove(filepath.Join(r.common, "worktrees", "offline", file)); err != nil {
				t.Fatal(err)
			}
			swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) {
				return map[string]map[string]string{
					"legacy": {"devkit.branch": "task", "devkit.mode": "live"},
					"exact":  {"devkit.worktree": old, "devkit.mode": "live"},
				}, nil
			})
			plan, err := planGC(r.root, r.common)
			if err == nil || len(plan.Targets) != 2 || plan.Targets[0].Outcome != "kept" || plan.Targets[1].Outcome != "kept" {
				t.Fatal(plan, err)
			}
		})
	}
}

func TestGCRechecksAfterOwnershipAndUnshare(t *testing.T) {
	for _, change := range []string{"during-ownership", "during-unshare", "foreign-owner", "changed-identity", "removed-route"} {
		t.Run(change, func(t *testing.T) {
			p := gcFixture(t)
			saved, err := savedPreviews(p.Common)
			if err != nil {
				t.Fatal(err)
			}
			route := "traefik.http.routers.devkit_share_a.rule"
			saved["a"][route] = "Host(public.example.com)"
			p, err = planGC(p.Root, p.Common)
			if err != nil {
				t.Fatal(err)
			}
			unshared, destroyed := 0, 0
			swap(t, &dockerContainers, func() ([]container, error) {
				if change == "foreign-owner" && unshared > 0 {
					return []container{labelled(map[string]string{"devkit.preview": "a", "devkit.repository": "/foreign"})}, nil
				}
				if change == "during-ownership" && unshared == 0 {
					return nil, os.Mkdir(p.Targets[0].Source, 0700)
				}
				return nil, nil
			})
			swap(t, &unshareIfShared, func(id string) error {
				unshared++
				delete(saved[id], route)
				if id != "a" {
					return nil
				}
				switch change {
				case "during-unshare":
					if err := os.Mkdir(p.Targets[0].Source, 0700); err != nil {
						t.Fatal(err)
					}
				case "changed-identity":
					saved[id]["devkit.identity"] = "replaced"
				}
				return nil
			})
			swap(t, &destroyPreview, func(string) error { destroyed++; return nil })
			result, err := applyGC(p)
			if change == "removed-route" {
				if err != nil || destroyed != 3 {
					t.Fatal(result, err)
				}
				return
			}
			wantUnshares := 1
			if change == "during-ownership" {
				wantUnshares = 0
			}
			if err == nil || unshared != wantUnshares || destroyed != 0 || result.Targets[0].Outcome != "failed" || result.Targets[1].Outcome != "not_attempted" {
				t.Fatalf("unshared %d, destroyed %d, result %+v, error %v", unshared, destroyed, result, err)
			}
		})
	}
}

func TestGCRequiresConsistentSavedSources(t *testing.T) {
	r := newGitRepo(t)
	old := filepath.Join(r.temp, "removed")
	path := filepath.Join(runDir(r.common, "demo-main"), "compose.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &assertOwner, noOwnerCheck)
	swap(t, &dockerContainers, withContainers())
	t.Setenv("DEV_DOMAIN", "dev.example.com")
	swap(t, &hook, func(string, projectConfig, string, []string) (bool, error) {
		t.Error("ran prepare for ambiguous saved preview")
		return false, fail("stop before rendering")
	})
	swap(t, &composeRun, func(string, ...string) error {
		t.Error("resumed ambiguous saved preview")
		return fail("unexpected compose")
	})
	for _, change := range []string{"path", "missing-path", "repository", "preview", "identity", "legacy"} {
		t.Run(change, func(t *testing.T) {
			a := map[string]any{managedLabel: "true", "devkit.mode": "live", "devkit.worktree": old, "devkit.branch": "main", "devkit.identity": "main", "devkit.project": "demo", "devkit.repository": r.common, "devkit.preview": "demo-main"}
			b := maps.Clone(a)
			switch change {
			case "path":
				b["devkit.worktree"] = r.root
			case "missing-path":
				delete(b, "devkit.worktree")
			case "repository":
				a["devkit.repository"], b["devkit.repository"] = "/other", "/other"
			case "preview":
				a["devkit.preview"], b["devkit.preview"] = "other", "other"
			case "identity":
				b["devkit.identity"] = "different"
			case "legacy":
				a = map[string]any{managedLabel: "true", "devkit.mode": "live", "devkit.branch": "deleted"}
				b = maps.Clone(a)
			}
			if err := writeCompose(path, map[string]any{"services": map[string]any{"api": map[string]any{"labels": a}, "web": map[string]any{"labels": b}}}); err != nil {
				t.Fatal(err)
			}
			plan, err := planGC(r.root, r.common)
			if err != nil || len(plan.Targets) != 1 {
				t.Fatal(plan, err)
			}
			target := plan.Targets[0]
			if change == "legacy" {
				if target.Outcome != "planned" {
					t.Fatal(target)
				}
				return
			}
			if target.Outcome != "kept" || target.Reason != "source_unknown" {
				t.Errorf("unsafe selection: %+v", target)
			}
			if err := preparePreview("live", ""); err == nil {
				t.Error("allowed live rebind")
			}
		})
	}
}

func TestGCRefusesContradictoryContainerSource(t *testing.T) {
	p := gcFixture(t)
	// A rebind published the replacement compose.json but failed before up.
	// An old service still owns the original worktree, now present again.
	original := t.TempDir()
	stale := labelled(map[string]string{managedLabel: "true", "devkit.preview": "a", "devkit.repository": p.Common, "devkit.mode": "live", "devkit.worktree": original})
	current := labelled(maps.Clone(stale.Config.Labels))
	current.Config.Labels["devkit.worktree"] = p.Targets[0].Source
	swap(t, &dockerContainers, withContainers(current, stale))
	plan, err := planGC(p.Root, p.Common)
	if err != nil || plan.Targets[0].Outcome != "kept" || plan.Targets[0].Reason != "source_unknown" || plan.Targets[1].Outcome != "planned" {
		t.Errorf("dry run: %+v %v", plan.Targets, err)
	}
	swap(t, &hostContainers, withDashboardContainers(current, stale))
	swap(t, &hostFactsFn, func(context.Context, []container) (any, error) { return nil, nil })
	view, err := newDashboardReads().overview(context.Background())
	if err != nil || len(view.Repositories) != 1 || len(view.Repositories[0].Orphans) != 2 || view.Repositories[0].Orphans[0].Name != "b" {
		t.Errorf("dashboard: %+v %v", view.Repositories, err)
	}
	for _, stage := range []string{"before-unshare", "before-destroy", "legacy"} {
		t.Run(stage, func(t *testing.T) {
			legacy := labelled(map[string]string{managedLabel: "true", "devkit.preview": "a", "devkit.repository": p.Common})
			changed := stage == "before-unshare"
			swap(t, &dockerContainers, func() ([]container, error) {
				if changed {
					return []container{current, stale}, nil
				}
				return []container{legacy}, nil
			})
			unshared, destroyed := 0, 0
			swap(t, &unshareIfShared, func(string) error { unshared++; changed = stage == "before-destroy"; return nil })
			swap(t, &destroyPreview, func(string) error { destroyed++; return nil })
			result, err := applyGC(p)
			if stage == "legacy" {
				if err != nil || destroyed != 3 {
					t.Fatal(result, err)
				}
				return
			}
			want := 0
			if stage == "before-destroy" {
				want = 1
			}
			if err == nil || unshared != want || destroyed != 0 || result.Targets[0].Outcome != "failed" || result.Targets[1].Outcome != "not_attempted" {
				t.Fatalf("unshared %d destroyed %d result %+v error %v", unshared, destroyed, result, err)
			}
		})
	}
}
