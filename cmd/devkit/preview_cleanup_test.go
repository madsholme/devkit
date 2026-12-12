package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cleanupContainer(common, name, id, status string) container {
	c := labelled(map[string]string{
		managedLabel: "true", "devkit.preview": name, "devkit.repository": common,
		"com.docker.compose.project": name, "com.docker.compose.service": "web",
	})
	c.ID = strings.Repeat(id, 64)
	c.State.Status = status
	c.State.Running = status == "running"
	return c
}

func saveCleanupFixture(t *testing.T, common, name string, labels map[string]string) string {
	t.Helper()
	path := filepath.Join(runDir(common, name), "compose.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if labels == nil {
		labels = cleanupContainer(common, name, "a", "running").Config.Labels
	}
	if err := writeCompose(path, map[string]any{"name": name, "services": map[string]any{
		"web": map[string]any{"labels": labels},
	}}); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreviewCleanupRemainingContainers(t *testing.T) {
	for _, tc := range []struct {
		action, scenario     string
		blockBefore, success bool
	}{
		{"stop", "running sidecar", false, false},
		{"stop", "paused", false, false},
		{"stop", "restarting", false, false},
		{"stop", "removing", false, false},
		{"stop", "unknown", false, false},
		{"stop", "inconsistent", false, false},
		{"stop", "relabelled", false, false},
		{"stop", "foreign", true, false},
		{"stop", "exited", false, true},
		{"destroy", "exited", false, false},
		{"destroy", "replacement", false, false},
		{"destroy", "relabelled", false, false},
		{"destroy", "foreign", true, false},
		{"destroy", "foreign after", false, false},
		{"destroy", "wrong project", true, false},
		{"destroy", "incomplete before", true, false},
		{"destroy", "incomplete after", false, false},
		{"destroy", "timeout", false, false},
		{"destroy", "absent", false, true},
	} {
		t.Run(tc.action+"/"+tc.scenario, func(t *testing.T) {
			r, path := liveBuildFixture(t, true)
			const name = "demo-main"
			swap(t, &unshareIfShared, func(string) error { return nil })
			ran := false
			swap(t, &composeRun, func(file string, args ...string) error {
				if args[0] == "build" {
					return fail("interrupted")
				}
				if file != path || ran || tc.blockBefore {
					t.Fatalf("unexpected Compose mutation %s %v", file, args)
				}
				ran = true
				return nil
			})
			if err := preparePreview("live", ""); err == nil {
				t.Fatal("expected interrupted build")
			}
			original := cleanupContainer(r.common, name, "a", "running")
			swap(t, &hostContainers, func(ctx context.Context) ([]container, error) {
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > 5*time.Second {
					t.Fatal("unbounded cleanup inspection")
				}
				member := cleanupContainer(r.common, name, "a", "exited")
				if !ran {
					switch tc.scenario {
					case "foreign":
						return []container{original, cleanupContainer("/other", name, "b", "running")}, nil
					case "wrong project":
						member.Config.Labels["com.docker.compose.project"] = "other"
						return []container{member}, nil
					case "incomplete before":
						return []container{original}, errors.New("SENTINEL")
					}
					return []container{original}, nil
				}
				switch tc.scenario {
				case "running sidecar":
					sidecar := cleanupContainer(r.common, name, "b", "running")
					sidecar.Config.Labels["com.docker.compose.service"] = "db"
					return []container{member, sidecar}, nil
				case "replacement":
					return []container{cleanupContainer(r.common, name, "b", "running")}, nil
				case "relabelled":
					member.Config.Labels = nil
					member.State = original.State
				case "foreign after":
					member = cleanupContainer("/other", name, "b", "exited")
				case "incomplete after":
					return []container{cleanupContainer("/other", "other", "c", "running")}, errors.New("SENTINEL")
				case "timeout":
					return nil, context.DeadlineExceeded
				case "inconsistent":
					member.State.Running = true
				case "absent":
					return []container{cleanupContainer("/other", "other", "c", "running")}, nil
				default:
					member.State.Status = tc.scenario
				}
				return []container{member}, nil
			})
			_, err := dispatch([]string{tc.action, name})
			if (err == nil) != tc.success || ran == tc.blockBefore {
				t.Errorf("Compose ran=%v, error=%v", ran, err)
			}
			if err != nil && (strings.Contains(err.Error(), "SENTINEL") || ran && !strings.Contains(err.Error(), "inspect")) {
				t.Errorf("unsafe or missing inspection guidance: %v", err)
			}
			removed := tc.success && tc.action == "destroy"
			for _, file := range []string{path, initialBuildPath(path), mediaLeasePath(path)} {
				if isFile(file) == removed {
					t.Errorf("unexpected retained state at %s", file)
				}
			}
			if !removed {
				if marker, err := pendingInitialBuild(path); err != nil || marker == nil {
					t.Errorf("recovery evidence lost: %v", err)
				}
			}
			events, err := readHistory(name, 0)
			if err != nil || len(events) != 1 || events[0].Action != tc.action || events[0].OK != tc.success {
				t.Errorf("incorrect history: %+v %v", events, err)
			}
		})
	}
}

func TestPreviewCleanupConflictingSavedIdentity(t *testing.T) {
	for _, change := range []string{"repository", "preview", "project", "unmanaged", "after"} {
		t.Run(change, func(t *testing.T) {
			freshHistory(t)
			common := t.TempDir()
			const name = "demo-live"
			labels := map[string]string{managedLabel: "true", "devkit.preview": name, "devkit.repository": common}
			switch change {
			case "repository":
				labels["devkit.repository"] = "/foreign"
			case "preview":
				labels["devkit.preview"] = "foreign"
			case "unmanaged":
				delete(labels, managedLabel)
			}
			path := saveCleanupFixture(t, common, name, labels)
			if change == "project" {
				m, err := readCompose(path)
				if err != nil {
					t.Fatal(err)
				}
				m["name"] = "foreign"
				if err := writeCompose(path, m); err != nil {
					t.Fatal(err)
				}
			}
			swap(t, &hostContainers, withDashboardContainers())
			err := destroyPreviewWith(path, func(string, ...string) error {
				if change != "after" {
					t.Fatal("ran down despite conflicting saved identity")
				}
				labels["devkit.repository"] = "/foreign"
				saveCleanupFixture(t, common, name, labels)
				return nil
			})
			if err == nil || !isFile(path) {
				t.Fatalf("discarded uncertain state: %v", err)
			}
		})
	}
}
