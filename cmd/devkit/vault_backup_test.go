package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Real age with a disposable identity and a synthetic snapshot. Never contact Docker.
func backupFixture(t *testing.T) (vaultConfig, string, *atomic.Int32) {
	t.Helper()
	for _, name := range []string{"age", "age-keygen"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("install age to exercise encrypted backup capture")
		}
	}
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	t.Setenv("DEVKIT_STATE_DIR", t.TempDir())
	key := filepath.Join(t.TempDir(), "identity")
	if err := exec.Command("age-keygen", "-o", key).Run(); err != nil {
		t.Fatal(err)
	}
	pub, err := exec.Command("age-keygen", "-y", key).Output()
	if err != nil {
		t.Fatal(err)
	}
	var snapshots atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sys/seal-status":
			fmt.Fprint(w, `{"initialized":true,"sealed":false}`)
		case "/v1/auth/token/renew-self":
			w.WriteHeader(204)
		case "/v1/sys/storage/raft/snapshot":
			snapshots.Add(1)
			fmt.Fprint(w, "synthetic snapshot")
		default:
			t.Errorf("unexpected vault request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(server.Close)
	cfg := defaultVaultConfig()
	cfg.Address = server.URL
	cfg.Backup.Directory = filepath.Join(t.TempDir(), "backups")
	cfg.Backup.Recipient = strings.TrimSpace(string(pub))
	cfg.Backup.Retain = 1
	if err := saveVaultConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(filepath.Join(vaultDir(), "backend-token"), []byte("synthetic")); err != nil {
		t.Fatal(err)
	}
	registry, err := loadSecretRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveSecretRegistry(&registry); err != nil {
		t.Fatal(err)
	}
	swap(t, &runCommand, func([]string, runOpts) (string, error) { return "", nil })
	return cfg, key, &snapshots
}

func TestVaultBackupDefaultPolicy(t *testing.T) {
	cfg, key, _ := backupFixture(t)
	id, err := createVaultBackup()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inspectRestoreBackup(cfg, id); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("age", "-d", "-i", key, filepath.Join(cfg.Backup.Directory, id, "cleanup.json.age")).Output()
	var policy cleanupConfig
	if err != nil || json.Unmarshal(raw, &policy) != nil || !policy.Automatic || policy.Project != "30d" || policy.Branch != "7d" || policy.Worktree != "7d" {
		t.Fatal("backup missing effective default cleanup policy")
	}
}
func TestVaultBackupPendingRegistry(t *testing.T) {
	cfg, _, snapshots := backupFixture(t)
	if err := saveCleanupConfig(defaultCleanupConfig()); err != nil {
		t.Fatal(err)
	}
	id, err := createVaultBackup()
	if err != nil {
		t.Fatal(err)
	}
	r, err := loadSecretRegistry()
	if err != nil {
		t.Fatal(err)
	}
	r.Pending = &secretOperation{ID: secretID(), Kind: "write"}
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}
	if next, err := createVaultBackup(); err == nil || next != "" || snapshots.Load() != 1 {
		t.Fatal("pending operation captured")
	}
	if _, err := inspectRestoreBackup(cfg, id); err != nil {
		t.Fatal("prior backup displaced", err)
	}
}

func TestVaultBackupIncompleteCopyCannotDisplaceValidBackup(t *testing.T) {
	cfg, id := restoreFixture(t)
	cfg.Backup.Retain = 1
	b, err := inspectRestoreBackup(cfg, id)
	if err != nil {
		t.Fatal(err)
	}
	m := b.Manifest
	m.ID = "20261117T120000.000000000Z"
	delete(m.Files, "cleanup.json.age")
	dir := filepath.Join(cfg.Backup.Directory, m.ID)
	for name := range m.Files {
		raw, err := os.ReadFile(filepath.Join(b.Directory, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = writePrivate(filepath.Join(dir, name), raw); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(m)
	if err := writePrivate(filepath.Join(dir, "manifest.json"), raw); err != nil {
		t.Fatal(err)
	}
	if verifyVaultBackupComponents(cfg, m.ID) == nil {
		t.Error("verified incomplete backup")
	}
	if pruneVaultBackups(cfg, m.Installation) == nil {
		t.Error("retention counted incomplete backup")
	}
	if _, err := inspectRestoreBackup(cfg, id); err != nil {
		t.Fatal("previous backup lost", err)
	}
}

func TestVaultBackupAfterRegistryLossPreservesRecovery(t *testing.T) {
	cfg, _, snapshots := backupFixture(t)
	if err := saveCleanupConfig(defaultCleanupConfig()); err != nil {
		t.Fatal(err)
	}
	id, err := createVaultBackup()
	if err != nil {
		t.Fatal(err)
	}
	b, err := inspectRestoreBackup(cfg, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(secretStateDir(), "registry.json")); err != nil {
		t.Fatal(err)
	}
	runSecretsMaintenance(t.Context())
	if id, err := createVaultBackup(); err == nil || id != "" || snapshots.Load() != 1 {
		t.Error("captured with missing registry")
	}
	if err := verifySameHostRestore(cfg, b, &restoreContents{Host: restoreHostMetadata{DataDirectory: restoreDataPath()}}, b.Manifest.Installation); err != nil {
		t.Fatal(err)
	}
}

// Use a real tar stream from synthetic public metadata. No certificate keys.
func backupProxyFixture(t *testing.T, mode string) {
	t.Helper()
	raw, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	raw["proxy"] = proxyConfig{Image: defaultTraefik}
	if err := writeConfigFile(raw); err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(filepath.Join(proxyDir(), "compose.yaml"), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	certs := t.TempDir()
	if mode != "empty" {
		if err := os.WriteFile(filepath.Join(certs, "acme.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "extra" {
		if err := os.WriteFile(filepath.Join(certs, "acme.json.bak"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TEST_CERTS", certs)
	script := `#!/bin/sh
[ "$1" = run ] || exit 1
tar -C "$TEST_CERTS" -cf - . || exit 1
`
	switch mode {
	case "capture":
		script += "exit 1\n"
	case "oversize":
		script += "head -c 33554432 /dev/zero\n"
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func TestVaultBackupRejectsUnrecoverableACME(t *testing.T) {
	for _, mode := range []string{"empty", "extra", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			cfg, _, _ := backupFixture(t)
			id, err := createVaultBackup()
			if err != nil {
				t.Fatal(err)
			}
			backupProxyFixture(t, mode)
			restarts := 0
			swap(t, &runCommand, func(args []string, _ runOpts) (string, error) {
				if args[1] == "start" {
					restarts++
				}
				return strings.Repeat("a", 64), nil
			})
			if next, err := createVaultBackup(); err == nil || next != "" {
				t.Error("published unusable certificate archive")
			}
			if restarts != 1 {
				t.Errorf("proxy restarts %d", restarts)
			}
			if _, err := inspectRestoreBackup(cfg, id); err != nil {
				t.Error("last good backup displaced", err)
			}
		})
	}
}

func TestVaultBackupMaintenance(t *testing.T) {
	for _, tc := range []struct {
		name, warning                  string
		copies, snapshotsAfterTwoHours int
	}{
		{"retention", "retention", 2, 2},
		{"capture", "Certificate", 1, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _, snapshots := backupFixture(t)
			if err := saveCleanupConfig(defaultCleanupConfig()); err != nil {
				t.Fatal(err)
			}
			id, err := createVaultBackup()
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "retention" {
				if err := os.WriteFile(filepath.Join(cfg.Backup.Directory, id, "raft.snap.age"), []byte("damaged"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			backupProxyFixture(t, tc.name)
			stops, starts := 0, 0
			swap(t, &runCommand, func(args []string, _ runOpts) (string, error) {
				switch args[1] {
				case "compose":
					return strings.Repeat("a", 64), nil
				case "stop":
					stops++
					if snapshots.Load() != int32(stops+1) {
						t.Error("Traefik stopped during snapshot")
					}
				case "start":
					starts++
					if matches, err := filepath.Glob(filepath.Join(cfg.Backup.Directory, ".incomplete-*")); err != nil || len(matches) != 1 {
						t.Error("Traefik restarted only after publication")
					}
				default:
					t.Fatalf("unexpected command %v", args)
				}
				return "", nil
			})
			now := time.Now().UTC()
			swap(t, &secretsNow, func() time.Time { return now })
			runSecretsMaintenance(t.Context())
			now = now.Add(time.Minute)
			runSecretsMaintenance(t.Context())
			if snapshots.Load() != 2 || stops != 1 || starts != 1 {
				t.Errorf("snapshots %d stops %d restarts %d", snapshots.Load(), stops, starts)
			}
			if !strings.Contains(secretsMaintenanceStatus(), tc.warning) {
				t.Error("maintenance warning lost", secretsMaintenanceStatus())
			}
			entries, err := os.ReadDir(cfg.Backup.Directory)
			if err != nil || len(entries) != tc.copies {
				t.Fatalf("unexpected copies %d %v", len(entries), err)
			}
			now = now.Add(2 * time.Hour)
			runSecretsMaintenance(t.Context())
			if int(snapshots.Load()) != tc.snapshotsAfterTwoHours {
				t.Fatal("incorrect retry schedule", snapshots.Load())
			}
		})
	}
}
