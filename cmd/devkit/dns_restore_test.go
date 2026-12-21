package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const dnsTestKey = "CF_DNS_API_TOKEN"

func dnsRestoreFixture(t *testing.T, proxy *proxyConfig, onRead func()) (path string, sealed *atomic.Bool, reads *atomic.Int32) {
	t.Helper()
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	t.Setenv("DEVKIT_STATE_DIR", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	swap(t, &runtimeMemoryBacked, func(string) bool { return true })
	swap(t, &runCommand, func(args []string, _ runOpts) (string, error) {
		t.Fatalf("unexpected external command %q", args[0])
		return "", nil
	})
	sealed, reads = new(atomic.Bool), new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sys/seal-status":
			fmt.Fprintf(w, `{"initialized":true,"sealed":%t}`, sealed.Load())
		case "/v1/kv/data/devkit/integrations/dns/" + dnsTestKey, "/v1/kv/data/devkit/integrations/cloudflare/dns":
			reads.Add(1)
			if onRead != nil {
				onRead()
			}
			if sealed.Load() || r.Header.Get("X-Vault-Token") != "backend-SENTINEL" {
				t.Error("unsafe vault read")
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"data":{"data":{"value":"dns-SENTINEL"}}}`)
		default:
			http.Error(w, "error-SENTINEL", 503)
		}
	}))
	t.Cleanup(server.Close)
	cfg := defaultVaultConfig()
	cfg.Address = server.URL
	if err := writeConfigFile(map[string]any{"secrets": cfg, "proxy": proxy}); err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(filepath.Join(vaultDir(), "backend-token"), []byte("backend-SENTINEL")); err != nil {
		t.Fatal(err)
	}
	// An unseal must not depend on the hourly backend renewal being due.
	b, _ := json.Marshal(secretMaintenanceState{LastRenew: time.Now()})
	if err := writePrivate(filepath.Join(secretStateDir(), "maintenance.json"), b); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(secretRuntimeDir(), "dns-"+dnsTestKey), sealed, reads
}

func managedDNSProxy() *proxyConfig {
	p := proxyHost().Proxy
	p.DNSEnv[dnsTestKey] = secretSource{OpenBao: "openbao://devkit/integrations/dns/" + dnsTestKey}
	return p
}

func TestDNSRestoreMaintenanceAfterExternalUnseal(t *testing.T) {
	path, sealed, reads := dnsRestoreFixture(t, managedDNSProxy(), nil)
	sealed.Store(true)
	runSecretsMaintenance(context.Background())
	if _, err := os.Lstat(path); !os.IsNotExist(err) || reads.Load() != 0 {
		t.Fatal("attempted delivery while sealed")
	}
	sealed.Store(false)
	runSecretsMaintenance(context.Background())
	data, err := readPrivate(path, 1024)
	if err != nil || string(data) != "dns-SENTINEL" {
		t.Fatalf("missing restored credential: %v", err)
	}
	st, err := os.Lstat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("expected 0600")
	}
	if err := os.WriteFile(path, []byte("already-present"), 0600); err != nil {
		t.Fatal(err)
	}
	runSecretsMaintenance(context.Background())
	data, err = readPrivate(path, 1024)
	if err != nil || string(data) != "already-present" || reads.Load() != 1 {
		t.Fatal("maintenance refreshed a present file")
	}
	events, err := readHistory("", 0)
	if err != nil || len(events) != 1 || historyMetadata(events[0]).Action != "proxy dns restore" || !events[0].OK {
		t.Fatal("expected one metadata-only restoration event")
	}
	for _, p := range []string{historyPath(), configPath(), filepath.Join(secretStateDir(), "maintenance.json")} {
		b, err := os.ReadFile(p)
		if err != nil || strings.Contains(string(b), "SENTINEL") {
			t.Fatalf("unsafe or missing metadata %s", p)
		}
	}
}

func TestDNSRestoreRetriesWithoutPartialCredentials(t *testing.T) {
	p := managedDNSProxy()
	p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{OpenBao: "openbao://devkit/integrations/dns/unavailable"}
	path, _, _ := dnsRestoreFixture(t, p, nil)
	runSecretsMaintenance(context.Background())
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("published partial credentials after failed read")
	}
	if s := secretsMaintenanceStatus(); !strings.Contains(s, "DNS") || strings.Contains(s, "SENTINEL") {
		t.Fatal("expected redacted maintenance warning")
	}
	raw, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{OpenBao: "openbao://devkit/integrations/cloudflare/dns"}
	raw["proxy"] = p
	if err := writeConfigFile(raw); err != nil {
		t.Fatal(err)
	}
	runSecretsMaintenance(context.Background())
	for key := range p.DNSEnv {
		b, err := readPrivate(filepath.Join(secretRuntimeDir(), "dns-"+key), 1024)
		if err != nil || string(b) != "dns-SENTINEL" {
			t.Fatal("retry failed", key, err)
		}
	}
	if strings.Contains(secretsMaintenanceStatus(), "DNS") {
		t.Fatal("warning did not clear")
	}
}

func TestDNSRestoreRejectsUnsafeTargetsAndSources(t *testing.T) {
	for _, kind := range []string{"disk", "symlink", "mixed", "command", "invalid key", "other provider", "system secret", "cancelled", "local", "lock"} {
		t.Run(kind, func(t *testing.T) {
			p := managedDNSProxy()
			switch kind {
			case "mixed":
				p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{Command: "never-run"}
			case "command":
				p.DNSEnv[dnsTestKey] = secretSource{Command: "never-run", OpenBao: p.DNSEnv[dnsTestKey].OpenBao}
			case "other provider":
				p.DNSProvider = "route53"
			case "invalid key":
				p.DNSEnv["../bad"] = p.DNSEnv[dnsTestKey]
			case "system secret":
				p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{OpenBao: "openbao://devkit/system/web-session-signing-key"}
			}
			path, _, reads := dnsRestoreFixture(t, p, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "disk":
				swap(t, &runtimeMemoryBacked, func(string) bool { return false })
			case "symlink":
				if err := os.MkdirAll(secretRuntimeDir(), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(t.TempDir(), "target"), path); err != nil {
					t.Fatal(err)
				}
			case "local":
				if err := writeConfigFile(map[string]any{"proxy": p}); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				cancel()
			case "lock":
				unlock, err := lockSecretState()
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			}
			runSecretsMaintenance(ctx)
			if reads.Load() != 0 {
				t.Fatal("unsafe credential read")
			}
			if st, err := os.Lstat(path); kind == "symlink" {
				if err != nil || st.Mode()&os.ModeSymlink == 0 {
					t.Fatal("symlink replaced")
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unexpected file")
			}
		})
	}
}

func TestDNSRestorePreservesConcurrentChanges(t *testing.T) {
	for _, kind := range []string{"manual delivery", "changed reference"} {
		t.Run(kind, func(t *testing.T) {
			path, _, reads := dnsRestoreFixture(t, managedDNSProxy(), func() {
				if kind == "manual delivery" {
					if _, err := writeRuntimeSecret("dns-"+dnsTestKey, "manual"); err != nil {
						t.Error(err)
					}
					return
				}
				raw, err := readConfigFile()
				if err != nil {
					t.Error(err)
					return
				}
				p := managedDNSProxy()
				p.DNSEnv[dnsTestKey] = secretSource{OpenBao: "openbao://devkit/integrations/cloudflare/dns"}
				raw["proxy"] = p
				if err := writeConfigFile(raw); err != nil {
					t.Error(err)
				}
			})
			runSecretsMaintenance(context.Background())
			if reads.Load() != 1 {
				t.Fatal("did not exercise a competing write")
			}
			data, err := readPrivate(path, 1024)
			if kind == "manual delivery" {
				if err != nil || string(data) != "manual" {
					t.Fatal("overwrote the concurrent credential")
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("published a stale reference")
			}
			if _, err := os.Stat(historyPath()); !os.IsNotExist(err) {
				t.Fatal("reported success without restoring")
			}
		})
	}
}

func TestDNSRestoreRechecksWholeSetBeforePublishing(t *testing.T) {
	p := managedDNSProxy()
	p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{OpenBao: "openbao://devkit/integrations/cloudflare/dns"}
	var delivered atomic.Bool
	path, _, _ := dnsRestoreFixture(t, p, func() {
		if !delivered.Swap(true) {
			if _, err := writeRuntimeSecret("dns-CF_ZONE_API_TOKEN", "manual"); err != nil {
				t.Error(err)
			}
		}
	})
	if restored, err := restoreDNSCredentials(t.Context()); restored || err == nil {
		t.Fatal("expected a changed destination to block the batch")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("published the first credential despite a competing second file")
	}
	if events, err := readHistory("", 0); err != nil || len(events) != 0 {
		t.Fatal("recorded delivery before publication")
	}
	if restored, err := restoreDNSCredentials(t.Context()); !restored || err != nil {
		t.Fatal("retry failed", err)
	}
	for name, want := range map[string]string{"dns-CF_DNS_API_TOKEN": "dns-SENTINEL", "dns-CF_ZONE_API_TOKEN": "manual"} {
		if b, err := readPrivate(filepath.Join(secretRuntimeDir(), name), 1024); err != nil || string(b) != want {
			t.Fatal("incorrect credential after retry", name, err)
		}
	}
	events, err := readHistory("", 0)
	if err != nil || len(events) != 1 || !events[0].OK || events[0].Action != "proxy dns restore" {
		t.Fatal("expected only the successful retry in history")
	}
}

func TestDNSRestoreRecordsLateFailureAndRetries(t *testing.T) {
	for _, kind := range []string{"cancellation", "competing file"} {
		t.Run(kind, func(t *testing.T) {
			p := managedDNSProxy()
			p.DNSEnv["CF_ZONE_API_TOKEN"] = secretSource{OpenBao: "openbao://devkit/integrations/cloudflare/dns"}
			path, _, _ := dnsRestoreFixture(t, p, nil)
			zone := filepath.Join(secretRuntimeDir(), "dns-CF_ZONE_API_TOKEN")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			swap(t, &linkDNSCredential, func(src, dst string) error {
				if err := os.Link(src, dst); err != nil {
					return err
				}
				if dst == path {
					if kind == "cancellation" {
						cancel()
					} else if err := writePrivate(zone, []byte("manual")); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			})
			if restored, err := restoreDNSCredentials(ctx); restored || err == nil {
				t.Fatal("late failure reported success")
			}
			events, err := readHistory("", 0)
			if err != nil || len(events) != 1 || events[0].OK || events[0].Action != "proxy dns restore" || !strings.Contains(events[0].Detail, "Partial") {
				t.Fatal("missing partial delivery in history")
			}
			if data, err := os.ReadFile(historyPath()); err != nil || strings.Contains(string(data), "SENTINEL") {
				t.Fatal("unsafe or missing history")
			}
			if b, err := readPrivate(path, 1024); err != nil || string(b) != "dns-SENTINEL" {
				t.Fatal("missing first credential")
			}
			if restored, err := restoreDNSCredentials(t.Context()); err != nil || restored != (kind == "cancellation") {
				t.Fatal("retry must restore only missing credentials", err)
			}
			want := "dns-SENTINEL"
			if kind == "competing file" {
				want = "manual"
			}
			if b, err := readPrivate(zone, 1024); err != nil || string(b) != want {
				t.Fatal("incorrect zone credential after retry", err)
			}
			if files, err := os.ReadDir(secretRuntimeDir()); err != nil || len(files) != 2 {
				t.Fatal("staging files leaked", err)
			}
		})
	}
}

func TestDNSRestorePinsUnsealAddress(t *testing.T) {
	path, _, reads := dnsRestoreFixture(t, managedDNSProxy(), nil)
	replacement, err := loadVaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/sys/unseal" {
			t.Error("unexpected request to original vault")
			w.WriteHeader(400)
			return
		}
		if err := saveVaultConfig(replacement); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"initialized":true,"sealed":false}`)
	}))
	defer original.Close()
	cfg := replacement
	cfg.Address = original.URL
	if err := saveVaultConfig(cfg); err != nil {
		t.Fatal(err)
	}
	client, err := newVaultClient(cfg.Address, "")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	swap(t, &stdout, io.Writer(&out))
	if code, err := unsealVault(t.Context(), client, "test-share"); err != nil || code != 0 {
		t.Fatal("unseal should still succeed", err)
	}
	if reads.Load() != 0 {
		t.Fatal("sent backend identity to a different vault after unseal")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) || !strings.Contains(out.String(), dnsRestoreWarning) {
		t.Fatal("expected a warning without credential delivery")
	}
}
