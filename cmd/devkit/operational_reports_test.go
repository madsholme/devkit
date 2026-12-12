package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOperationalReportsHistoryProjection(t *testing.T) {
	freshHistory(t)
	for _, action := range []string{"live", "stop"} {
		record(event{Action: action, Preview: "demo", By: "secret-SENTINEL", Detail: "secret-SENTINEL", OK: true})
	}
	r := historyReport("demo", 30)
	b, _ := json.Marshal(r)
	if r.exitCode() != 0 || strings.Contains(string(b), "SENTINEL") || !strings.Contains(string(b), `"by":"other"`) || strings.Index(string(b), `"action":"live"`) > strings.Index(string(b), `"action":"stop"`) {
		t.Fatal(string(b))
	}
}
func TestOperationalReportsShares(t *testing.T) {
	c := labelled(map[string]string{managedLabel: "true", "devkit.service": "share", "devkit.preview": "demo", "devkit.share.url": "https://public.example.com", "devkit.share.host": "public.example.com", "devkit.share.expires": "bad", "devkit.share.tunnel": "SENTINEL"})
	swap(t, &observeContainers, func(context.Context) ([]container, error) { return []container{c}, nil })
	r := sharesReport(time.Now())
	b, _ := json.Marshal(r)
	if r.exitCode() != 0 || !strings.Contains(string(b), `"expires":null`) || strings.Contains(string(b), "SENTINEL") {
		t.Fatal(string(b))
	}
	c.Config.Labels["devkit.share.url"] = "https://user:SECRET-SENTINEL@public.example.com/"
	r = sharesReport(time.Now())
	b, _ = json.Marshal(r)
	if r.Complete || strings.Contains(string(b), "SENTINEL") {
		t.Fatal(string(b))
	}
}
func gcFixture(t *testing.T) gcPlan {
	t.Helper()
	freshHistory(t)
	r := newGitRepo(t)
	saved := map[string]map[string]string{}
	for _, id := range []string{"a", "b", "c"} {
		saved[id] = map[string]string{managedLabel: "true", "devkit.preview": id, "devkit.repository": r.common,
			"devkit.worktree": filepath.Join(r.temp, id), "devkit.mode": "live"}
		saveCleanupFixture(t, r.common, id, saved[id])
	}
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &savedPreviews, func(string) (map[string]map[string]string, error) { return saved, nil })
	swap(t, &dockerContainers, withContainers())
	swap(t, &hostContainers, withDashboardContainers())
	swap(t, &unshareIfShared, func(string) error { return nil })
	swap(t, &gcSilentUnshare, func(string) error { return nil })
	swap(t, &stdout, io.Discard)
	p, err := planGC(r.root, r.common)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestOperationalReportsGCParity(t *testing.T) {
	p := gcFixture(t)
	swap(t, &destroyPreview, func(string) error { t.Fatal("dry run mutated"); return nil })
	if err := gc(false); err != nil {
		t.Fatal(err)
	}
	if len(p.Targets) != 3 {
		t.Fatal(p)
	}
	code, r := validationCLI(t, "gc", "--json")
	if code != 0 || r["complete"] != true {
		t.Fatal(r)
	}
}
func TestOperationalReportsGCPartialFailure(t *testing.T) {
	p := gcFixture(t)
	calls := []string{}
	swap(t, &destroyPreview, func(path string) error {
		id := filepath.Base(filepath.Dir(path))
		calls = append(calls, id)
		if id == "b" {
			return fail("SECRET-SENTINEL")
		}
		return os.Remove(path)
	})
	result, err := applyGC(p)
	if err == nil || strings.Join(calls, ",") != "a,b" || result.Targets[0].Outcome != "destroyed" || result.Targets[1].Outcome != "failed" || result.Targets[2].Outcome != "not_attempted" {
		t.Fatal(result, err, calls)
	}
	if _, err := os.Stat(filepath.Join(runDir(p.Common, "c"), "compose.json")); err != nil {
		t.Fatal(err)
	}
	events, _ := readHistory("", 0)
	if len(events) != 1 || events[0].Action != "destroy" {
		t.Fatal(events)
	}
}
func TestOperationalReportsGCRevalidation(t *testing.T) {
	for _, reason := range []string{"source", "owner", "recovery", "lock"} {
		t.Run(reason, func(t *testing.T) {
			p := gcFixture(t)
			swap(t, &destroyPreview, func(string) error { t.Fatal("unsafe destroy"); return nil })
			switch reason {
			case "source":
				if err := os.Mkdir(p.Targets[0].Source, 0700); err != nil {
					t.Fatal(err)
				}
			case "owner":
				swap(t, &dockerContainers, withContainers(labelled(map[string]string{"devkit.preview": "a", "devkit.repository": "/foreign"})))
			case "recovery":
				if err := saveRebuildOperation(rebuildOperation{Preview: "a", Phase: "failed"}); err != nil {
					t.Fatal(err)
				}
			case "lock":
				unlock, err := lockPreview("a")
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			}
			result, err := applyGC(p)
			if err == nil || result.Targets[0].Outcome != "failed" || result.Targets[1].Outcome != "not_attempted" {
				t.Fatal(result, err)
			}
		})
	}
}
func TestOperationalReportsJSONFailures(t *testing.T) {
	for _, args := range [][]string{{"history", "--json", "-n", "bad"}, {"shares", "--json", "extra"}, {"gc", "--json", "extra"}} {
		code, r := validationCLI(t, args...)
		if code != 2 || r["complete"] != false {
			t.Fatal(args, code, r)
		}
	}
	gcFixture(t)
	swap(t, &gcSilentDestroy, func(string) error { return fail("SECRET-SENTINEL") })
	code, r := validationCLI(t, "gc", "--yes", "--json")
	b, _ := json.Marshal(r)
	if code != 1 || strings.Contains(string(b), "SENTINEL") {
		t.Fatal(code, string(b))
	}
}
func TestOperationalReportsGCUnshareWarning(t *testing.T) {
	p := gcFixture(t)
	swap(t, &unshareIfShared, func(string) error { return remoteShareFailure{fail("secret-SENTINEL")} })
	swap(t, &destroyPreview, func(string) error { return nil })
	result, err := applyGC(p)
	if err != nil || result.Targets[0].Outcome != "destroyed" || len(result.Targets[0].Warnings) != 1 {
		t.Fatal(result, err)
	}
}

func TestOperationalReportsGCRemainingContainers(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			scan := savedPreviews
			p := gcFixture(t)
			swap(t, &savedPreviews, scan)
			var calls []string
			down := func(path string, args ...string) error {
				calls = append(calls, filepath.Base(filepath.Dir(path)))
				return nil
			}
			swap(t, &composeRun, down)
			swap(t, &gcSilentDestroy, func(path string) error { return destroyPreviewWith(path, down) })
			swap(t, &hostContainers, func(context.Context) ([]container, error) {
				rows := []container{cleanupContainer(p.Common, "b", "b", "running"), cleanupContainer(p.Common, "c", "c", "running")}
				if len(calls) == 0 {
					rows = append(rows, cleanupContainer(p.Common, "a", "a", "running"))
				}
				return rows, nil
			})
			if format == "json" {
				code, report := validationCLI(t, "gc", "--yes", "--json")
				targets := report["data"].(map[string]any)["targets"].([]any)
				if code != 1 || report["complete"] != false || len(targets) != 3 {
					t.Fatal(code, report)
				}
				for i, outcome := range []string{"destroyed", "failed", "not_attempted"} {
					if targets[i].(map[string]any)["outcome"] != outcome {
						t.Fatal(targets)
					}
				}
				warnings, _ := targets[1].(map[string]any)["warnings"].([]any)
				if len(warnings) != 1 || !strings.Contains(warnings[0].(string), "volumes") {
					t.Fatal("missing partial cleanup warning", report)
				}
			} else {
				var out bytes.Buffer
				swap(t, &stdout, io.Writer(&out))
				_, err := dispatch([]string{"gc", "--yes"})
				if err == nil || !strings.Contains(err.Error(), "volumes") {
					t.Errorf("missing partial cleanup error: %v", err)
				}
				for _, outcome := range []string{"a\tdestroyed", "b\tfailed", "c\tnot_attempted"} {
					if !strings.Contains(out.String(), outcome) {
						t.Errorf("missing %s in %s", outcome, out.String())
					}
				}
			}
			if strings.Join(calls, ",") != "a,b" {
				t.Errorf("unexpected deletion attempts: %v", calls)
			}
			events, err := readHistory("", 0)
			if err != nil || len(events) != 2 || events[0].Action != "gc" || events[0].OK ||
				events[1].Action != "destroy" || !events[1].OK || events[1].Preview != "a" {
				t.Errorf("unexpected history: %+v %v", events, err)
			}
			fresh, err := planGC(p.Root, p.Common)
			if err != nil || len(fresh.Targets) != 2 || fresh.Targets[0].ID != "b" || fresh.Targets[1].ID != "c" {
				t.Fatalf("fresh plan must preserve failed and unattempted targets only: %+v %v", fresh.Targets, err)
			}
		})
	}
}

func TestOperationalReportsGCPreflightFailure(t *testing.T) {
	gcFixture(t)
	foreign := labelled(map[string]string{"com.docker.compose.project": "a"})
	foreign.ID = strings.Repeat("a", 64)
	swap(t, &hostContainers, withDashboardContainers(foreign))
	swap(t, &gcSilentDestroy, func(path string) error {
		return destroyPreviewWith(path, func(string, ...string) error { t.Fatal("down on unmanaged project"); return nil })
	})
	code, report := validationCLI(t, "gc", "--yes", "--json")
	first := report["data"].(map[string]any)["targets"].([]any)[0].(map[string]any)
	warnings, _ := first["warnings"].([]any)
	if code != 1 || first["outcome"] != "failed" || len(warnings) != 1 || !strings.Contains(warnings[0].(string), "ownership") {
		t.Fatalf("preflight refusal must be distinguishable from partial cleanup: %v", report)
	}
}
