package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func cleanupFixture(t *testing.T, entries string) string {
	t.Helper()
	root := controlFixture(t)
	t.Chdir(root)
	data := `{"project":"test","future":{"large":9007199254740993},"hooks":{"check":"keep-me"},"vms":[` + entries + `]}`
	if err := os.WriteFile(filepath.Join(root, "devkit.json"), []byte(data), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "devkit.json"), 0640); err != nil {
		t.Fatal(err)
	}
	return root
}

func cleanupCall(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	old := stdout
	stdout = io.Writer(&out)
	defer func() { stdout = old }()
	_, err := dispatch(append([]string{"cleanup"}, args...))
	return out.String(), err
}

func cleanupEntries(t *testing.T, root string) []vmSelector {
	t.Helper()
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.VMs
}

func TestVMCleanupDryRunAndNamedRetention(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown"}},{"name":"other","extra":"keep"}`)
	path := filepath.Join(root, "devkit.json")
	before, _ := os.ReadFile(path)
	disk := filepath.Join(root, "guest.qcow2")
	os.WriteFile(disk, []byte("retained data"), 0600)
	running := true
	calls := 0
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		if running {
			return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 42, start: 100}}, nil
		}
		return nil, nil
	})
	swap(t, &vmControlRun, func(ctx context.Context, args []string, o runOpts) error {
		calls++
		if args[len(args)-1] != "shutdown" {
			t.Fatal(args)
		}
		running = false
		return nil
	})
	out, err := cleanupCall(t, "--vm", "worker")
	if err != nil || !strings.Contains(out, "worker") || !strings.Contains(out, "dry run") {
		t.Fatalf("%s %v", out, err)
	}
	after, _ := os.ReadFile(path)
	if calls != 0 || !bytes.Equal(before, after) {
		t.Fatal("dry run mutated")
	}
	out, err = cleanupCall(t, "--vm", "worker", "--yes")
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if running || calls != 1 {
		t.Fatal("guest not stopped exactly once")
	}
	entries := cleanupEntries(t, root)
	if len(entries) != 1 || entries[0].Name != "other" {
		t.Fatal(entries)
	}
	raw, _ := os.ReadFile(path)
	for _, keep := range []string{"9007199254740993", "keep-me", `"extra": "keep"`} {
		if !bytes.Contains(raw, []byte(keep)) {
			t.Fatalf("lost %s: %s", keep, raw)
		}
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0640 {
		t.Fatal(info.Mode())
	}
	got, _ := os.ReadFile(disk)
	if string(got) != "retained data" {
		t.Fatal("disk changed")
	}
	events, _ := readHistory("", 0)
	seen := map[string]bool{}
	for _, e := range events {
		if e.OK {
			seen[e.Action] = true
		}
	}
	if !seen["vm-stop"] || !seen["vm-cleanup"] {
		t.Fatal(events)
	}
}

func TestVMCleanupProjectAndLegacyRecipe(t *testing.T) {
	root := cleanupFixture(t, `{"name":"a"},{"name":"b"}`)
	second := t.TempDir()
	os.WriteFile(filepath.Join(second, "devbox.json"), []byte(`{"project":"test","custom":true,"vms":[{"name":"c"}]}`), 0600)
	third := t.TempDir()
	original := []byte(`{"project":"unrelated","vms":[{"name":"d"}]}`)
	os.WriteFile(filepath.Join(third, "devkit.json"), original, 0600)
	host, _ := json.Marshal(map[string]any{"vm_projects": []string{root, second, third}})
	os.WriteFile(configPath(), host, 0600)
	out, err := cleanupCall(t, "--project", "test", "--yes")
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if len(cleanupEntries(t, root)) != 0 || len(cleanupEntries(t, second)) != 0 {
		t.Fatal("project cleanup incomplete")
	}
	if _, err := os.Stat(filepath.Join(second, "devkit.json")); !os.IsNotExist(err) {
		t.Fatal("legacy recipe replaced by new name")
	}
	got, _ := os.ReadFile(filepath.Join(third, "devkit.json"))
	if !bytes.Equal(got, original) {
		t.Fatal("unrelated recipe changed")
	}
}

func TestVMCleanupPreflightBlocksWholeProject(t *testing.T) {
	for _, purge := range []bool{false, true} {
		t.Run(map[bool]string{false: "running-readonly", true: "missing-purge"}[purge], func(t *testing.T) {
			root := cleanupFixture(t, `{"name":"a","control":{"start":"launch","stop":"shutdown","purge":"purge-a"}},{"name":"z"}`)
			before, _ := os.ReadFile(filepath.Join(root, "devkit.json"))
			calls := 0
			swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { calls++; return nil })
			if !purge {
				swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
					return []virtualMachine{{Name: "z", Source: "qemu", State: "running"}}, nil
				})
			}
			args := []string{"--project", "test", "--yes"}
			if purge {
				args = append(args, "--purge")
			}
			out, err := cleanupCall(t, args...)
			if err == nil || !strings.Contains(out, "z") {
				t.Fatalf("%s %v", out, err)
			}
			after, _ := os.ReadFile(filepath.Join(root, "devkit.json"))
			if calls != 0 || !bytes.Equal(before, after) {
				t.Fatal("partially applied blocked batch")
			}
		})
	}
}

func TestVMCleanupPurgeOrderAndFailures(t *testing.T) {
	for _, failAt := range []string{"", "shutdown", "purge"} {
		t.Run("fail-"+failAt, func(t *testing.T) {
			root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge"}},{"name":"later"}`)
			running := true
			var calls []string
			swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
				if running {
					return []virtualMachine{{Name: "worker", Source: "qemu", State: "running"}}, nil
				}
				return nil, nil
			})
			swap(t, &vmControlRun, func(ctx context.Context, args []string, o runOpts) error {
				cmd := args[len(args)-1]
				calls = append(calls, cmd)
				if o.dir != root || envValue(o.env, "DEVKIT_VM_NAME") != "worker" || envValue(o.env, "DEVBOX_VM_NAME") != "worker" {
					t.Fatal("wrong purge/stop environment", o)
				}
				if cmd == failAt {
					return errors.New("adapter failed")
				}
				if cmd == "shutdown" {
					running = false
				}
				if cmd == "purge" && running {
					t.Fatal("purged live guest")
				}
				return nil
			})
			_, err := cleanupCall(t, "--vm", "worker", "--purge", "--yes")
			entries := cleanupEntries(t, root)
			if failAt == "" {
				if err != nil || len(entries) != 1 || strings.Join(calls, ",") != "shutdown,purge" {
					t.Fatal(err, entries, calls)
				}
			} else if err == nil || len(entries) != 2 {
				t.Fatal("failed operation unregistered VM", err, entries)
			}
			if failAt == "shutdown" && len(calls) != 1 {
				t.Fatal("purged after stop failure")
			}
		})
	}
}

func TestVMCleanupPreservesConcurrentRecipeEdit(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge"}}`)
	p := filepath.Join(root, "devkit.json")
	before, _ := os.ReadFile(p)
	edited := append(append([]byte{}, before...), '\n')
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { return os.WriteFile(p, edited, 0640) })
	_, err := cleanupCall(t, "--vm", "worker", "--purge", "--yes")
	got, _ := os.ReadFile(p)
	if err == nil || !bytes.Equal(got, edited) {
		t.Fatal("concurrent edit overwritten", err)
	}
	if len(cleanupEntries(t, root)) != 1 {
		t.Fatal("registration lost")
	}
}

func TestVMCleanupRejectsUnsafeInventoryAndRecipes(t *testing.T) {
	for _, kind := range []string{"warnings", "duplicate", "conflict", "symlink", "missing-root", "libvirt"} {
		t.Run(kind, func(t *testing.T) {
			root := cleanupFixture(t, `{"name":"worker"}`)
			switch kind {
			case "warnings":
				swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) { return nil, []string{"unreadable"} })
			case "duplicate":
				swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
					return []virtualMachine{{Name: "worker", Source: "qemu"}, {Name: "worker", Source: "qemu"}}, nil
				})
			case "conflict":
				other := t.TempDir()
				os.WriteFile(filepath.Join(other, "devkit.json"), []byte(`{"project":"other","vms":[{"name":"worker"}]}`), 0600)
				host, _ := json.Marshal(map[string]any{"vm_projects": []string{root, other}})
				os.WriteFile(configPath(), host, 0600)
			case "symlink":
				p := filepath.Join(root, "devkit.json")
				os.Rename(p, p+".actual")
				os.Symlink(p+".actual", p)
			case "missing-root":
				host, _ := json.Marshal(map[string]any{"vm_projects": []string{root, filepath.Join(root, "gone")}})
				os.WriteFile(configPath(), host, 0600)
			case "libvirt":
				os.WriteFile(filepath.Join(root, "devkit.json"), []byte(`{"project":"test","vms":[{"uuid":"aaaaaaaa-1111-1111-1111-111111111111","control":{"libvirt_uri":"qemu:///session"}}]}`), 0600)
			}
			if _, err := cleanupCall(t, "--project", "test", "--yes"); err == nil {
				t.Fatal("unsafe cleanup accepted")
			}
		})
	}
}

func TestVMCleanupRejectsChangedProcessBeforeStop(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown"}}`)
	samples := 0
	calls := 0
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		samples++
		pid := 42
		if samples > 1 {
			pid = 99
		}
		return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: pid, start: uint64(pid)}}, nil
	})
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { calls++; return nil })
	if _, err := cleanupCall(t, "--vm", "worker", "--yes"); err == nil || calls != 0 || len(cleanupEntries(t, root)) != 1 {
		t.Fatal("changed identity accepted", err, calls)
	}
}

func TestVMCleanupPartialFailureReportsCompleted(t *testing.T) {
	root := cleanupFixture(t, `{"name":"a","control":{"start":"start","stop":"stop","purge":"purge-a"}},{"name":"b","control":{"start":"start","stop":"stop","purge":"purge-b"}},{"name":"c","control":{"start":"start","stop":"stop","purge":"purge-c"}}`)
	var calls []string
	swap(t, &vmControlRun, func(ctx context.Context, args []string, o runOpts) error {
		calls = append(calls, args[len(args)-1])
		if strings.HasSuffix(args[len(args)-1], "-b") {
			return errors.New("failed b")
		}
		return nil
	})
	out, err := cleanupCall(t, "--project", "test", "--purge", "--yes")
	entries := cleanupEntries(t, root)
	if err == nil || len(entries) != 2 || entries[0].Name != "b" || strings.Join(calls, ",") != "purge-a,purge-b" || !strings.Contains(out, "a") || !strings.Contains(err.Error(), "1") {
		t.Fatal(out, err, entries, calls)
	}
}

func TestVMCleanupArgumentsAndLock(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker"}`)
	for _, args := range [][]string{{}, {"--yes"}, {"--vm", ""}, {"--project", ""}, {"--vm", "worker", "--project", "test"}, {"--vm", "missing", "--yes"}, {"--project", "missing", "--yes"}, {"--vm", "worker", "extra"}, {"--vm", "worker", "--yes=false"}} {
		if _, err := cleanupCall(t, args...); err == nil {
			t.Fatal("invalid args accepted", args)
		}
	}
	release, err := lockVMControl()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := cleanupCall(t, "--vm", "worker", "--yes"); err == nil {
		t.Fatal("concurrent cleanup accepted")
	}
	if len(cleanupEntries(t, root)) != 1 {
		t.Fatal("registration changed")
	}
}

func TestVMPurgeConfigValidation(t *testing.T) {
	for _, control := range []string{
		`{"start":"s","stop":"s","purge":" "}`,
		`{"start":"s","stop":"s","purge":"bad\u0000command"}`,
		`{"libvirt_uri":"qemu:///session","purge":"delete"}`,
	} {
		root := t.TempDir()
		data := `{"project":"test","vms":[{"uuid":"aaaaaaaa-1111-1111-1111-111111111111","control":` + control + `}]}`
		os.WriteFile(filepath.Join(root, "devkit.json"), []byte(data), 0600)
		if _, err := loadConfig(root); err == nil {
			t.Fatal("invalid purge accepted", control)
		}
	}
}

func TestVMCleanupRejectsChangedDefinition(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"original"}}`)
	targets, err := vmCleanupCatalog(context.Background())
	if err != nil || len(targets) != 1 {
		t.Fatal(targets, err)
	}
	p := filepath.Join(root, "devkit.json")
	data, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(data, []byte("original"), []byte("changed"), 1), 0640)
	if _, err := freshCleanupTarget(targets[0], true); err == nil {
		t.Fatal("stale purge definition accepted")
	}
}

func TestVMCleanupPurgeRespawnRetainsRegistration(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge"}}`)
	running := false
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		if running {
			return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 7}}, nil
		}
		return nil, nil
	})
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { running = true; return nil })
	if _, err := cleanupCall(t, "--vm", "worker", "--purge", "--yes"); err == nil {
		t.Fatal("active guest unregistered")
	}
	if len(cleanupEntries(t, root)) != 1 {
		t.Fatal("registration lost")
	}
}

func TestVMCleanupStopMustActuallyStop(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge","timeout_seconds":1}}`)
	calls := 0
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 7}}, nil
	})
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { calls++; return nil })
	if _, err := cleanupCall(t, "--vm", "worker", "--purge", "--yes"); err == nil {
		t.Fatal("accepted guest still running")
	}
	if calls != 1 || len(cleanupEntries(t, root)) != 1 {
		t.Fatal("purged or removed after failed stop")
	}
}

func TestVMCleanupNameScopeAndUnmappedGuest(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker"}`)
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "devkit.json"), []byte(`{"project":"second","vms":[{"name":"different"}]}`), 0600)
	host, _ := json.Marshal(map[string]any{"vm_projects": []string{root, other}})
	os.WriteFile(configPath(), host, 0600)
	if _, err := cleanupCall(t, "--vm", "different", "--yes"); err == nil {
		t.Fatal("cross-recipe name accepted from current project")
	}
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		return []virtualMachine{{Name: "unregistered", Source: "qemu", State: "running"}}, nil
	})
	if _, err := cleanupCall(t, "--vm", "unregistered", "--yes"); err == nil {
		t.Fatal("unregistered guest accepted")
	}
	if len(cleanupEntries(t, root)) != 1 || len(cleanupEntries(t, other)) != 1 {
		t.Fatal("unrelated entry removed")
	}
}

func TestVMEmptyRecipeKeepsLocalScope(t *testing.T) {
	remote := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge"}},{"uuid":"aaaaaaaa-1111-1111-1111-111111111111","control":{"start":"launch","stop":"shutdown","purge":"purge"}}`)
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "devbox.json"), []byte(`{"project":"local","vms":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(local, "nested")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error {
		t.Fatal("cross-project adapter ran")
		return nil
	})
	for _, name := range []string{"worker", "AAAAAAAA-1111-1111-1111-111111111111"} {
		if _, err := dispatch([]string{"start", "--vm", name}); err == nil {
			t.Fatal("cross-project start allowed", name)
		}
		if _, err := cleanupCall(t, "--vm", name, "--purge", "--yes"); err == nil {
			t.Fatal("cross-project cleanup allowed", name)
		}
	}
	if len(cleanupEntries(t, remote)) != 2 {
		t.Fatal("remote registrations changed")
	}
	id := "vm-" + digest(remote, "name:worker")
	if _, err := resolveVMControl(t.Context(), id); err != nil {
		t.Fatal("explicit control ID should work anywhere", err)
	}
	if _, err := cleanupCall(t, "--vm", id); err != nil {
		t.Fatal("explicit control ID should work anywhere", err)
	}
	t.Chdir(t.TempDir())
	if _, err := resolveVMControl(t.Context(), "worker"); err != nil {
		t.Fatal("unique name outside a recipe", err)
	}
	if _, err := cleanupCall(t, "--vm", "worker"); err != nil {
		t.Fatal("unique name outside a recipe", err)
	}
}

func TestVMCleanupKeepsLifecycleDefinitionLimit(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"start","stop":"stop"}}`)
	other := t.TempDir()
	rows := make([]vmSelector, 128)
	for i := range rows {
		rows[i] = vmSelector{Name: fmt.Sprintf("other-%d", i), Control: &vmControl{Start: "start", Stop: "stop"}}
	}
	raw, _ := json.Marshal(projectConfig{Project: "other", VMs: rows})
	os.WriteFile(filepath.Join(other, "devkit.json"), raw, 0600)
	host, _ := json.Marshal(map[string]any{"vm_projects": []string{root, other}})
	os.WriteFile(configPath(), host, 0600)
	if _, err := cleanupCall(t, "--vm", "worker", "--yes"); err == nil {
		t.Fatal("cleanup bypassed the lifecycle catalog limit")
	}
	if len(cleanupEntries(t, root)) != 1 {
		t.Fatal("registration removed")
	}
}

func cleanupTools(t *testing.T, tools ...string) string {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for _, name := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "LIBVIRT_DEFAULT_URI"} {
		t.Setenv(name, "")
	}
	for _, tool := range tools {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestVMCleanupIncompleteDiscovery(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{
		{"docker", "Docker"}, {"virsh", "libvirt"}, {"truncated", "libvirt"},
		{"configured-libvirt", "libvirt"}, {"configured-docker", "Docker"},
		{"missing-root", "vm_projects"}, {"unreadable-recipe", "recipe"},
		{"harness", "harness"}, {"harness-unreadable", "harness"}, {"conflict", "conflict"}, {"docker-root", "discover"},
		{"broken-legacy", "recipe"}, {"broken-modern", "recipe"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			root := cleanupFixture(t, `{"name":"a","control":{"start":"launch","stop":"shutdown","purge":"purge-a"}}`)
			cleanupTools(t, "docker", "virsh")
			other := t.TempDir()
			cfg := map[string]any{"vm_projects": []string{root, other}}
			switch tc.kind {
			case "configured-libvirt":
				cleanupTools(t)
				if err := os.WriteFile(filepath.Join(other, "devkit.json"), []byte(`{"project":"other","vms":[{"uuid":"aaaaaaaa-1111-1111-1111-111111111111","control":{"libvirt_uri":"qemu:///session"}}]}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "configured-docker":
				cleanupTools(t)
				t.Setenv("DOCKER_HOST", "unix:///PRIVATE")
			case "missing-root":
				cfg["vm_projects"] = []string{root, filepath.Join(other, "gone")}
			case "unreadable-recipe":
				if err := os.Symlink("devkit.json", filepath.Join(other, "devkit.json")); err != nil {
					t.Fatal(err)
				}
			case "broken-legacy", "broken-modern":
				file := "devkit.json"
				if tc.kind == "broken-legacy" {
					file = "devbox.json"
				}
				if err := os.Symlink("missing.json", filepath.Join(other, file)); err != nil {
					t.Fatal(err)
				}
			case "harness-unreadable":
				// A symlink loop reliably fails directory reads even when tests run as root.
				if err := os.Symlink("team", filepath.Join(other, "team")); err != nil {
					t.Fatal(err)
				}
				cfg["harness"] = map[string]string{"worktrees": filepath.Join(other, "*", "*")}
			case "harness":
				cfg["harness"] = map[string]string{"worktrees": filepath.Join(other, "[")}
			case "conflict":
				if err := os.WriteFile(filepath.Join(other, "devkit.json"), []byte(`{"project":"other","vms":[{"name":"a"}]}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := writeConfigFile(cfg); err != nil {
				t.Fatal(err)
			}
			swap(t, &vmProbe, func(ctx context.Context, args ...string) (string, error) {
				if args[0] == tc.kind {
					return "", errors.New("PRIVATE")
				}
				if args[0] == "docker" && tc.kind == "docker-root" {
					return filepath.Join(other, "missing"), nil
				}
				if args[0] == "virsh" && tc.kind == "truncated" {
					if args[4] == "list" {
						return strings.Repeat("aaaaaaaa-1111-1111-1111-111111111111\n", 129), nil
					}
					return "<domain><name>other</name><uuid>aaaaaaaa-1111-1111-1111-111111111111</uuid></domain>", nil
				}
				return "", nil
			})
			swap(t, &vmControlRun, func(context.Context, []string, runOpts) error {
				t.Fatal("adapter invoked despite incomplete discovery")
				return nil
			})
			path := filepath.Join(root, "devkit.json")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"--project", "test", "--purge"}
			for _, apply := range []bool{false, true} {
				if apply {
					args = append(args, "--yes")
				}
				out, err := cleanupCall(t, args...)
				diagnostic := out + fmt.Sprint(err)
				if err == nil || !strings.Contains(diagnostic, tc.want) || strings.Contains(diagnostic, "PRIVATE") {
					t.Errorf("apply=%t expected %s blocker, got %s", apply, tc.want, diagnostic)
				}
				if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
					t.Fatal("recipe changed", err)
				}
			}
			if tc.kind == "configured-libvirt" {
				snapshot := newVMInventory().snapshot(context.Background())
				if len(snapshot.Warnings) == 0 || len(snapshot.VMs) != 2 {
					t.Error("missing libvirt tooling did not produce partial inventory with warnings")
				}
				for _, vm := range snapshot.VMs {
					if len(vm.Actions) > 0 {
						t.Error("partial inventory advertised VM controls")
					}
				}
			}
			if tc.kind != "conflict" {
				if _, err := vmControlCatalog(context.Background()); err == nil {
					t.Fatal("lifecycle actions allowed without complete evidence")
				}
			}
		})
	}
}

func TestVMCleanupStandaloneWithoutOptionalTools(t *testing.T) {
	root := cleanupFixture(t, `{"name":"plain"}`)
	cleanupTools(t)
	if err := writeConfigFile(map[string]any{"harness": map[string]string{"worktrees": filepath.Join(t.TempDir(), "*", "*")}}); err != nil {
		t.Fatal(err)
	}
	swap(t, &vmProbe, func(context.Context, ...string) (string, error) {
		t.Fatal("standalone cleanup used an optional probe")
		return "", nil
	})
	if _, err := cleanupCall(t, "--vm", "plain", "--yes"); err != nil || len(cleanupEntries(t, root)) != 0 {
		t.Fatal("plain registration retained", err)
	}
}

func TestVMCleanupDelayedReplacement(t *testing.T) {
	for _, kind := range []string{"replace", "purge", "timeout", "lost-discovery", "stable"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown","purge":"purge"}}`)
				cleanupTools(t, "docker")
				var calls []string
				var stopped time.Time
				scans := 0
				swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
					if stopped.IsZero() {
						return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 42, start: 100}}, nil
					}
					scans++
					if kind == "timeout" && scans == 3 {
						time.Sleep(5 * time.Second)
					}
					if (kind == "replace" || kind == "purge") && scans > 2 {
						return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 99, start: 200}}, nil
					}
					return nil, nil
				})
				swap(t, &vmProbe, func(ctx context.Context, args ...string) (string, error) {
					if kind == "lost-discovery" && !stopped.IsZero() && time.Since(stopped) >= 2*time.Second {
						return "", errors.New("PRIVATE")
					}
					return "", nil
				})
				swap(t, &vmControlRun, func(ctx context.Context, args []string, opts runOpts) error {
					calls = append(calls, args[len(args)-1])
					if len(calls) == 1 {
						stopped = time.Now()
					} else if time.Since(stopped) < 2*time.Second || scans < 9 {
						t.Error("purge before sustained absence")
					}
					return nil
				})
				args := []string{"--vm", "worker", "--yes"}
				if kind != "replace" {
					args = append(args, "--purge")
				}
				out, err := cleanupCall(t, args...)
				entries := cleanupEntries(t, root)
				if kind == "stable" {
					if err != nil || len(entries) != 0 || strings.Join(calls, ",") != "shutdown,purge" {
						t.Fatal(out, err, entries, calls)
					}
				} else if err == nil || len(entries) != 1 || strings.Join(calls, ",") != "shutdown" {
					t.Fatal("failed verification must retain registration and skip purge", out, err, entries, calls)
				}
			})
		})
	}
}

func TestVMCleanupChangedSecondTarget(t *testing.T) {
	root := cleanupFixture(t, `{"name":"a"},{"name":"b","control":{"start":"launch","stop":"shutdown"}},{"name":"c"}`)
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error {
		t.Fatal("adapter invoked on replacement")
		return nil
	})
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		if len(cleanupEntries(t, root)) == 2 {
			return []virtualMachine{{Name: "b", Source: "qemu", State: "running", PID: 99, start: 200}}, nil
		}
		return nil, nil
	})
	_, err := cleanupCall(t, "--project", "test", "--yes")
	entries := cleanupEntries(t, root)
	if err == nil || !strings.Contains(err.Error(), "at b after 1 completed") || len(entries) != 2 || entries[0].Name != "b" || entries[1].Name != "c" {
		t.Fatal(err, entries)
	}
}

func TestVMCleanupDisappearingSource(t *testing.T) {
	for _, tool := range []string{"docker", "virsh"} {
		t.Run(tool, func(t *testing.T) {
			root := cleanupFixture(t, `{"name":"worker"}`)
			bin := cleanupTools(t, tool)
			targets, err := vmCleanupCatalog(context.Background())
			if err != nil || len(targets) != 1 {
				t.Fatal(err, targets)
			}
			if err := os.Remove(filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
			if _, err := freshCleanupTarget(targets[0], false); err == nil || len(cleanupEntries(t, root)) != 1 {
				t.Fatal("lost discovery source accepted", err)
			}
		})
	}
}

func TestVMCleanupLastProcessCheckBeforeStop(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker","control":{"start":"launch","stop":"shutdown"}}`)
	scans := 0
	swap(t, &vmControlProcesses, func() ([]virtualMachine, []string) {
		scans++
		start := uint64(100)
		if scans > 2 {
			start = 200
		}
		return []virtualMachine{{Name: "worker", Source: "qemu", State: "running", PID: 42, start: start}}, nil
	})
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error {
		t.Fatal("stop invoked on replacement")
		return nil
	})
	if _, err := cleanupCall(t, "--vm", "worker", "--yes"); err == nil || len(cleanupEntries(t, root)) != 1 {
		t.Fatal("replacement accepted", err)
	}
}
