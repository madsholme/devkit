package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func liveBuildFixture(t *testing.T, media bool) (*gitRepo, string) {
	t.Helper()
	r := newGitRepo(t)
	fakeMediaHost(t)
	t.Setenv("DEV_DOMAIN", "dev.example.com")
	if media {
		cfg := `{"project":"demo","media_ports":[{"name":"sfu_udp","service":"web","protocol":"udp"}]}`
		if err := os.WriteFile(configFile(r.root), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
	}
	swap(t, &repository, func() (string, string, error) { return r.root, r.common, nil })
	swap(t, &dockerContainers, withContainers())
	swap(t, &stdout, io.Discard)
	swap(t, &render, func(_ string, cfg projectConfig, mode string, env []string, metadata map[string]string) (map[string]any, error) {
		model := map[string]any{"services": map[string]any{"web": map[string]any{"build": ".", "image": "fixture:stale"}}}
		return decorateCompose(model, cfg, mode, env, metadata)
	})
	return r, filepath.Join(runDir(r.common, "demo-main"), "compose.json")
}

func TestLiveBuildRetry(t *testing.T) {
	for _, media := range []bool{false, true} {
		t.Run(map[bool]string{true: "media", false: "plain"}[media], func(t *testing.T) {
			_, path := liveBuildFixture(t, media)
			var calls []string
			buildErr, upErr := errors.New("build error"), errors.New("startup error")
			swap(t, &composeRun, func(file string, args ...string) error {
				if path != file {
					t.Fatalf("changed preview path %s", file)
				}
				calls = append(calls, args[0])
				switch len(calls) {
				case 1:
					return buildErr
				case 3:
					return upErr
				}
				return nil
			})
			if err := preparePreview("live", ""); !errors.Is(err, buildErr) {
				t.Fatal(err)
			}
			if err := lifecycle("start", "demo-main"); err == nil || len(calls) != 1 {
				t.Fatalf("start launched a stale image after build failure: %v, %v", calls, err)
			}
			marker := filepath.Join(filepath.Dir(path), "initial-build.pending")
			if _, err := readPrivate(marker, 16384); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			swap(t, &render, func(string, projectConfig, string, []string, map[string]string) (map[string]any, error) {
				t.Fatal("retry re-rendered or reallocated the saved model")
				return nil, nil
			})
			if err := preparePreview("live", ""); !errors.Is(err, upErr) || strings.Join(calls, " ") != "build build up" {
				t.Fatalf("expected a successful build before startup: %v, %v", calls, err)
			}
			if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("successful build retained pending marker")
			}
			if err := preparePreview("live", ""); err != nil || strings.Join(calls, " ") != "build build up up" {
				t.Fatalf("resume after failed up: %v, %v", calls, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(before) != string(after) {
				t.Fatal("retry changed saved configuration")
			}
			if media {
				leases, err := loadMediaLeases()
				if err != nil || len(leases) != 1 || leases[0].Compose != path || leases[0].Ports["sfu_udp"] != 20000 {
					t.Fatalf("unexpected leases %v, %v", leases, err)
				}
			}
		})
	}
}

func TestLiveBuildPendingGuardsAndCleanup(t *testing.T) {
	shareHost(t)
	r, path := liveBuildFixture(t, true)
	members := []container{cleanupContainer(r.common, "demo-main", "a", "running")}
	swap(t, &hostContainers, func(context.Context) ([]container, error) { return members, nil })
	var calls []string
	swap(t, &composeRun, func(_ string, args ...string) error {
		calls = append(calls, args[0])
		switch args[0] {
		case "build":
			return fail("interrupted")
		case "stop":
			members[0].State = containerState{Status: "exited"}
		case "down":
			members = nil
		}
		return nil
	})
	if err := preparePreview("live", ""); err == nil {
		t.Fatal("expected interrupted build")
	}
	if plan := makeRebuildPlan("demo-main", false); len(plan.report.Checks) == 0 || plan.report.Checks[0].Code != "rebuild.initial-build" {
		t.Fatalf("pending rebuild not blocked: %v", plan.report.Checks)
	}
	cf := newFakeCloudflare(t)
	web := runningWeb("demo-main")
	web.Config.Labels["devkit.repository"] = r.common
	swap(t, &dockerContainers, withContainers(web))
	if err := sharePreview("demo-main", "", 2); err == nil || cf.called("") != 0 {
		t.Fatal("shared an unfinished preview")
	}
	for _, action := range []string{"stop", "destroy"} {
		if err := lifecycle(action, "demo-main"); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(calls, " ") != "build stop down" || isFile(mediaLeasePath(path)) {
		t.Fatal("unexpected cleanup", calls)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("destroy left pending state")
	}
}

func TestLiveBuildInterruptedOrChangedEvidence(t *testing.T) {
	for _, change := range []string{"missing model", "changed model", "changed identity", "missing lease", "missing lease evidence", "invalid marker", "changed checkout"} {
		t.Run(change, func(t *testing.T) {
			r, path := liveBuildFixture(t, true)
			calls := 0
			swap(t, &composeRun, func(_ string, args ...string) error {
				calls++
				return fail("interrupted")
			})
			if err := preparePreview("live", ""); err == nil || calls != 1 {
				t.Fatal("expected interrupted initial build", err)
			}
			var err error
			switch change {
			case "missing model":
				err = os.Remove(path)
			case "changed model", "changed identity":
				m, readErr := readCompose(path)
				if readErr != nil {
					t.Fatal(readErr)
				}
				web := object(object(m, "services"), "web")
				if change == "changed identity" {
					object(web, "labels")["devkit.identity"] = "other"
				} else {
					web["image"] = "other"
				}
				err = writeCompose(path, m)
			case "missing lease":
				err = os.Remove(mediaLeasePath(path))
			case "missing lease evidence":
				marker := filepath.Join(filepath.Dir(path), "initial-build.pending")
				data, readErr := os.ReadFile(marker)
				var evidence map[string]any
				if readErr != nil || json.Unmarshal(data, &evidence) != nil {
					t.Fatal("cannot read build marker")
				}
				delete(evidence, "Lease")
				err = writeCompose(marker, evidence)
			case "invalid marker":
				err = os.WriteFile(filepath.Join(filepath.Dir(path), "initial-build.pending"), []byte("{}"), 0600)
			case "changed checkout":
				other := filepath.Join(r.temp, "moved")
				err = os.Rename(r.root, other)
				if err == nil {
					r.root, r.common = other, filepath.Join(other, ".git")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := preparePreview("live", ""); err == nil || calls != 1 {
				t.Fatalf("retried with changed evidence: calls=%d, err=%v", calls, err)
			}
		})
	}
}

func TestLiveBuildChangedDuringBuild(t *testing.T) {
	_, path := liveBuildFixture(t, false)
	swap(t, &composeRun, func(_ string, args ...string) error {
		if args[0] != "build" {
			t.Fatal("started a changed model")
		}
		return os.WriteFile(path, []byte("{}"), 0600)
	})
	if err := preparePreview("live", ""); err == nil || !isFile(filepath.Join(filepath.Dir(path), "initial-build.pending")) {
		t.Fatalf("changed model was accepted: %v", err)
	}
}

func TestLiveBuildLegacyResume(t *testing.T) {
	_, path := liveBuildFixture(t, false)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"services":{"web":{"build":".","labels":{"devkit.managed":"true","devkit.mode":"live","devkit.project":"demo","devkit.identity":"main"}}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var calls []string
	swap(t, &composeRun, func(_ string, args ...string) error {
		calls = append(calls, args[0])
		return nil
	})
	if err := preparePreview("live", ""); err != nil || strings.Join(calls, " ") != "up" {
		t.Fatalf("legacy resume: calls=%v err=%v", calls, err)
	}
}
