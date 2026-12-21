package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMaintenancePreservesUnreadableSchedule(t *testing.T) {
	for _, tc := range []struct {
		name, contents string
		mode           os.FileMode
	}{
		{"unsafe permissions", "{}", 0644},
		{"truncated", `{"last_backup":`, 0600},
		{"null", "null", 0600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, snapshots := backupFixture(t)
			path := filepath.Join(secretStateDir(), "maintenance.json")
			if err := writePrivate(path, []byte(tc.contents)); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			runSecretsMaintenance(t.Context())
			runSecretsMaintenance(t.Context())
			if snapshots.Load() != 0 {
				t.Errorf("started %d snapshots with uncertain schedule", snapshots.Load())
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != tc.contents {
				t.Error("overwrote the damaged schedule")
			}
			if !strings.Contains(secretsMaintenanceStatus(), "Maintenance state") {
				t.Error("operator cannot see the scheduling problem")
			}
		})
	}
}

func TestMaintenanceInvalidScheduleStillRestoresDNS(t *testing.T) {
	path, _, _ := dnsRestoreFixture(t, managedDNSProxy(), nil)
	state := filepath.Join(secretStateDir(), "maintenance.json")
	if err := writePrivate(state, []byte("null")); err != nil {
		t.Fatal(err)
	}
	runSecretsMaintenance(t.Context())
	if b, err := readPrivate(path, 1024); err != nil || string(b) != "dns-SENTINEL" {
		t.Fatal("damaged backup schedule blocked DNS restoration", err)
	}
	if b, err := readPrivate(state, 1024); err != nil || string(b) != "null" {
		t.Fatal("DNS restoration overwrote the damaged schedule")
	}
}

func TestMaintenanceReservesBackupBeforeSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, blockOn string
		want          int32
	}{
		{"reservation write fails", "/v1/auth/token/renew-self", 0},
		{"result write fails", "/v1/sys/storage/raft/snapshot", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _, _ := backupFixture(t)
			path := filepath.Join(secretStateDir(), "maintenance.json")
			if err := writePrivate(path, []byte("{}")); err != nil {
				t.Fatal(err)
			}
			var blocked atomic.Bool
			var snapshots atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.blockOn && !blocked.Swap(true) {
					// The initial read succeeded. Make the next private write fail.
					if err := os.Chmod(path, 0644); err != nil {
						t.Error(err)
					}
				}
				switch r.URL.Path {
				case "/v1/auth/token/renew-self":
					w.WriteHeader(204)
				case "/v1/sys/seal-status":
					fmt.Fprint(w, `{"initialized":true,"sealed":false}`)
				case "/v1/sys/storage/raft/snapshot":
					snapshots.Add(1)
					fmt.Fprint(w, "synthetic snapshot")
				default:
					t.Errorf("unexpected vault request %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			cfg.Address = server.URL
			if err := saveVaultConfig(cfg); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			swap(t, &secretsNow, func() time.Time { return now })
			runSecretsMaintenance(t.Context())
			if !blocked.Load() || snapshots.Load() != tc.want {
				t.Fatalf("unexpected snapshots on failed write: got %d want %d", snapshots.Load(), tc.want)
			}
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
			runSecretsMaintenance(t.Context())
			if snapshots.Load() != 1 {
				t.Fatalf("expected one capture after repair, got %d", snapshots.Load())
			}
			if tc.want == 1 && !strings.Contains(secretsMaintenanceStatus(), "pending") {
				t.Fatal("lost the warning about the unrecorded result")
			}
			now = now.Add(time.Hour)
			runSecretsMaintenance(t.Context())
			if snapshots.Load() != 1+tc.want || strings.Contains(secretsMaintenanceStatus(), "pending") {
				t.Fatal("expected only the unrecorded attempt to retry after one hour")
			}
		})
	}
}
