package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSecretCleanupPolicyOffNeverAndResume(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	cfg := defaultCleanupConfig()
	if cfg.Branch != "7d" || cfg.Worktree != "7d" || cfg.Project != "30d" || !cfg.Automatic {
		t.Fatalf("defaults %+v", cfg)
	}
	d, e := retentionDeadline(cfg, "branch", now)
	if e != nil || d == nil || !d.Equal(now.Add(7*24*time.Hour)) {
		t.Fatal("default deadline")
	}
	cfg.Branch = "2d"
	d, e = retentionDeadline(cfg, "branch", now)
	if e != nil || !d.Equal(now.Add(48*time.Hour)) {
		t.Fatal("custom duration")
	}
	cfg.Branch = "never"
	d, e = retentionDeadline(cfg, "branch", now)
	if e != nil || d != nil {
		t.Fatal("never retention")
	}
	for _, bad := range []string{"0d", "-1d", "500000000000d", "garbage", "0h"} {
		cfg.Branch = bad
		if e = validateCleanupConfig(cfg); e == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	cfg = defaultCleanupConfig()
	deadline := now.Add(-time.Hour)
	r := secretResource{ID: "b", Kind: "branch", State: "retired", Deadline: &deadline}
	if !cleanupDue(cfg, r, now) {
		t.Fatal("expired default not due")
	}
	cfg.Automatic = false
	if cleanupDue(cfg, r, now) {
		t.Fatal("automatic off purges")
	}
	cfg.Automatic = true
	cfg.ResumeAfter = now.Add(time.Minute)
	if cleanupDue(cfg, r, now) {
		t.Fatal("overdue batch purged without resume confirmation")
	}
	cfg.ResumeAfter = time.Time{}
	cfg.Branch = "never"
	if cleanupDue(cfg, r, now) {
		t.Fatal("never purges existing key")
	}
}
func TestSecretCleanupParentCannotShortenRetention(t *testing.T) {
	now := time.Now()
	old := now.Add(90 * 24 * time.Hour)
	proposed := now.Add(30 * 24 * time.Hour)
	r := secretResource{State: "retired", Deadline: &old}
	extendRetirement(&r, &proposed)
	if !r.Deadline.Equal(old) {
		t.Fatal("shortened existing protection")
	}
	r.Deadline = nil
	extendRetirement(&r, &proposed)
	if r.Deadline != nil {
		t.Fatal("shortened indefinite protection")
	}
}

func TestSecretCleanupAutomaticOffAndNeverDoNotDestroyVersions(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	execute := func(q secretRequest) secretResponse {
		t.Helper()
		q.Root = repo.root
		out, e := executeSecret(context.Background(), q)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	resource := execute(secretRequest{Operation: "register"}).Context.Worktree
	execute(secretRequest{Operation: "set", Scope: "worktree", Key: "PASSWORD", Value: "recover-me"})
	q := secretRequest{Operation: "cleanup-retire", Resource: resource}
	q.Confirm = execute(q).Confirmation
	execute(q)
	cfg := defaultCleanupConfig()
	cfg.Automatic = false
	if e := saveCleanupConfig(cfg); e != nil {
		t.Fatal(e)
	}
	now := time.Now().Add(365 * 24 * time.Hour)
	if e := runSecretCleanup(context.Background(), now); e != nil {
		t.Fatal(e)
	}
	r, e := loadSecretRegistry()
	if e != nil || r.Resources[resource].State != "retired" || len(r.Keys) != 1 {
		t.Fatal("off destroyed stored versions")
	}
	cfg.Automatic = true
	cfg.Worktree = "never"
	if e = saveCleanupConfig(cfg); e != nil {
		t.Fatal(e)
	}
	if e = runSecretCleanup(context.Background(), now); e != nil {
		t.Fatal(e)
	}
	r, _ = loadSecretRegistry()
	if len(r.Keys) != 1 {
		t.Fatal("never destroyed versions")
	}
	cfg.Worktree = "7d"
	if e = saveCleanupConfig(cfg); e != nil {
		t.Fatal(e)
	}
	if e = runSecretCleanup(context.Background(), now); e != nil {
		t.Fatal(e)
	}
	r, _ = loadSecretRegistry()
	if len(r.Keys) != 0 || r.Resources[resource].State != "destroyed" {
		t.Fatal("expired scope not fully destroyed")
	}
}

func TestSecretCleanupReenableConfirmationIsStable(t *testing.T) {
	secretFixture(t)
	cfg := defaultCleanupConfig()
	cfg.Automatic = false
	if e := saveCleanupConfig(cfg); e != nil {
		t.Fatal(e)
	}
	cfg.Automatic = true
	q := secretRequest{Operation: "cleanup-config", Cleanup: &cfg}
	first, e := executeSecret(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	q.Confirm = first.Confirmation
	out, e := executeSecret(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	actual, e := loadCleanupConfig()
	if e != nil || !actual.Automatic || actual.ResumeAfter.IsZero() {
		t.Fatalf("re-enable not applied or missing overdue barrier: %+v output %+v", actual, out)
	}
}

func TestSecretScopeRestorePreservesIndependentDeletion(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := func(q secretRequest) secretResponse {
		t.Helper()
		q.Root = repo.root
		out, e := executeSecret(context.Background(), q)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	registered := run(secretRequest{Operation: "register"})
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "OLD", Value: "old"})
	preview := run(secretRequest{Operation: "delete", Scope: "worktree", Key: "OLD"})
	run(secretRequest{Operation: "delete", Scope: "worktree", Key: "OLD", Confirm: preview.Confirmation})
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "CURRENT", Value: "current"})
	retire := secretRequest{Operation: "cleanup-retire", Resource: registered.Context.Worktree}
	preview = run(retire)
	if len(preview.Resources) != 1 || preview.Resources[0].Deadline == nil {
		t.Fatal("retirement preview omits deadline")
	}
	retire.Confirm = preview.Confirmation
	run(retire)
	restore := secretRequest{Operation: "cleanup-restore", Resource: registered.Context.Worktree}
	preview = run(restore)
	restore.Confirm = preview.Confirmation
	run(restore)
	r, e := loadSecretRegistry()
	if e != nil {
		t.Fatal(e)
	}
	if !r.Keys[secretKeyID(registered.Context.Worktree, "OLD")].Deleted {
		t.Fatal("restored separately deleted password")
	}
	if r.Keys[secretKeyID(registered.Context.Worktree, "CURRENT")].Deleted {
		t.Fatal("failed to restore scope password")
	}
}

func TestSecretCleanupResumeDoesNotFinishOverduePendingPurgeWithoutReview(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	created, e := executeSecret(context.Background(), secretRequest{Operation: "register", Root: repo.root})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = executeSecret(context.Background(), secretRequest{Operation: "set", Root: repo.root, Scope: "worktree", Key: "PASSWORD", Value: "retained"}); e != nil {
		t.Fatal(e)
	}
	r, _ := loadSecretRegistry()
	key := r.Keys[secretKeyID(created.Context.Worktree, "PASSWORD")]
	past := time.Now().Add(-time.Hour)
	key.Deleted = true
	key.Deadline = &past
	r.Pending = &secretOperation{ID: secretID(), Kind: "purge-key", Resource: key.Resource, Key: key.Name}
	if e = saveSecretRegistry(&r); e != nil {
		t.Fatal(e)
	}
	cfg := defaultCleanupConfig()
	cfg.ResumeAfter = time.Now()
	if e = saveCleanupConfig(cfg); e != nil {
		t.Fatal(e)
	}
	if e = runSecretCleanup(context.Background(), time.Now()); e != nil {
		t.Fatal(e)
	}
	r, _ = loadSecretRegistry()
	if r.Keys[secretKeyID(key.Resource, key.Name)] == nil {
		t.Fatal("overdue pending purge bypassed resume review")
	}
}

func cleanupTestRun(t *testing.T, root string) func(secretRequest) secretResponse {
	t.Helper()
	return func(q secretRequest) secretResponse {
		t.Helper()
		q.Root = root
		out, err := executeSecret(t.Context(), q)
		if err != nil {
			t.Fatalf("%s: %v", q.Operation, err)
		}
		return out
	}
}

func cleanupTestConfirm(t *testing.T, run func(secretRequest) secretResponse, q secretRequest) {
	t.Helper()
	q.Confirm = run(q).Confirmation
	if q.Confirm == "" || run(q).Confirmation != q.Confirm {
		t.Fatalf("%s was not confirmed", q.Operation)
	}
}

func cleanupTestRegistry(t *testing.T) secretRegistry {
	t.Helper()
	r, err := loadSecretRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSecretCleanupCascadeRetention(t *testing.T) {
	for _, test := range []struct{ name, policy, prior string }{
		{"never", "never", ""}, {"long", "90d", ""},
		{"independent", "90d", "cleanup-retire"},
		{"key-long", "90d", "delete"}, {"key-never", "never", "delete"},
	} {
		t.Run(test.name, func(t *testing.T) {
			secretFixture(t)
			repo := newGitRepo(t)
			now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
			swap(t, &secretsNow, func() time.Time { return now })
			run := cleanupTestRun(t, repo.root)
			ids := run(secretRequest{Operation: "register"}).Context
			run(secretRequest{Operation: "set", Scope: "worktree", Key: "KEY", Value: "one"})
			run(secretRequest{Operation: "update", Scope: "worktree", Key: "KEY", Expected: 1, Value: "two"})
			repo.git("switch", "--detach")
			cfg := cleanupConfig{Automatic: true, Project: "1h", Branch: "1h", Worktree: test.policy}
			if err := saveCleanupConfig(cfg); err != nil {
				t.Fatal(err)
			}
			prior := now
			switch test.prior {
			case "cleanup-retire":
				cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-retire", Resource: ids.Worktree})
			case "delete":
				cleanupTestConfirm(t, run, secretRequest{Operation: "delete", Scope: "worktree", Key: "KEY"})
			}
			if test.prior != "" {
				cfg.Worktree = "1h"
				if err := saveCleanupConfig(cfg); err != nil {
					t.Fatal(err)
				}
			}
			q := secretRequest{Operation: "cleanup-retire", Resource: ids.Project}
			preview := run(q)
			for _, v := range preview.Resources {
				if test.prior == "" && v.ID == ids.Worktree {
					if test.policy == "never" && v.Deadline != nil || test.policy == "90d" && (v.Deadline == nil || !v.Deadline.Equal(now.Add(90*24*time.Hour))) {
						t.Error("preview lost worktree protection")
					}
				}
			}
			now = now.Add(time.Minute)
			q.Confirm = preview.Confirmation
			run(q)
			r := cleanupTestRegistry(t)
			if !r.Resources[ids.Project].Deadline.Equal(now.Add(time.Hour)) {
				t.Fatal("deadline started before confirmation")
			}
			child := r.Resources[ids.Worktree]
			if test.prior == "cleanup-retire" && (child.RetiredBy != ids.Worktree || child.RetentionKind != "worktree" || !child.RetiredAt.Equal(prior)) {
				t.Fatal("independent retirement overwritten")
			}
			if err := runSecretCleanup(t.Context(), now.Add(2*time.Hour)); err != nil {
				t.Fatal(err)
			}
			r = cleanupTestRegistry(t)
			keyID := secretKeyID(ids.Worktree, "KEY")
			if r.Resources[ids.Worktree].State != "retired" || r.Keys[keyID] == nil {
				t.Fatal("purged protected child or key")
			}
			c, err := managedVaultClient()
			if err != nil {
				t.Fatal(err)
			}
			path, _ := resourceKVPath(child, "KEY")
			if versions, err := keyVersions(t.Context(), c, path); err != nil || len(versions) != 2 {
				t.Fatal("lost KV versions")
			}
			cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-restore", Resource: ids.Project})
			r = cleanupTestRegistry(t)
			switch test.prior {
			case "cleanup-retire":
				if r.Resources[ids.Worktree].State != "retired" || !r.Keys[keyID].Deleted {
					t.Fatal("project restored independently retired child")
				}
				cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-restore", Resource: ids.Worktree})
			case "delete":
				if !r.Keys[keyID].Deleted {
					t.Fatal("project restored independently deleted key")
				}
				cleanupTestConfirm(t, run, secretRequest{Operation: "restore", Scope: "worktree", Key: "KEY"})
			}
			if run(secretRequest{Operation: "get", Key: "KEY", Reveal: true}).Value != "two" {
				t.Fatal("recovery lost latest version")
			}
		})
	}
}

func TestSecretCleanupCascadeActiveBranch(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "branch", Key: "KEY", Value: "original"})
	repo.git("switch", "--detach")
	retire := secretRequest{Operation: "cleanup-retire", Resource: ids.Project}
	purge := secretRequest{Operation: "cleanup-purge", Resource: ids.Project}
	retire.Confirm, purge.Confirm = run(retire).Confirmation, run(purge).Confirmation
	before := cleanupTestRegistry(t)
	other := filepath.Join(repo.temp, "linked")
	repo.git("worktree", "add", other, "main")
	stop, err := startSecretSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if code, err := secretsCLI([]string{"cleanup", "retire", ids.Project, "--confirm", retire.Confirm}); err == nil || code != 1 {
		t.Error("CLI retired a checked-out descendant")
	}
	if _, err := callSecretBroker(purge); err == nil {
		t.Error("broker purged a checked-out descendant")
	}
	if err := os.Remove(filepath.Join(repo.common, "worktrees", "linked", "gitdir")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []secretRequest{retire, purge} {
		if _, err := callSecretBroker(q); err == nil {
			t.Error("accepted incomplete Git evidence")
		}
	}
	if cleanupTestRegistry(t).Generation != before.Generation {
		t.Fatal("refusal changed registry")
	}
	c, err := managedVaultClient()
	if err != nil {
		t.Fatal(err)
	}
	path, _ := resourceKVPath(before.Resources[ids.Branch], "KEY")
	if _, err = readSecretEntry(t.Context(), c, path, before.Keys[secretKeyID(ids.Branch, "KEY")]); err != nil {
		t.Fatal("refusal changed KV")
	}
}

func TestSecretCleanupPendingPolicyChange(t *testing.T) {
	for _, mode := range []string{"off", "overdue", "never", "branch", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			secretFixture(t)
			repo := newGitRepo(t)
			now := time.Now().UTC()
			swap(t, &secretsNow, func() time.Time { return now })
			run := cleanupTestRun(t, repo.root)
			ids := run(secretRequest{Operation: "register"}).Context
			run(secretRequest{Operation: "set", Scope: "branch", Key: "KEY", Value: "original"})
			repo.git("switch", "--detach")
			cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-retire", Resource: ids.Branch})
			now = now.Add(8 * 24 * time.Hour)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := runSecretCleanup(ctx, now); err == nil {
				t.Fatal("expected interrupted purge")
			}
			r := cleanupTestRegistry(t)
			if r.Pending == nil || r.Pending.Kind != "cleanup-purge" {
				t.Fatal("missing purge journal")
			}
			cfg := defaultCleanupConfig()
			switch mode {
			case "off":
				cfg.Automatic = false
			case "overdue":
				cfg.ResumeAfter = now
			case "never":
				cfg.Branch = "never"
			case "branch":
				repo.git("switch", "main")
			case "unknown":
				r.Pending = &secretOperation{ID: r.Pending.ID, Kind: "cleanup-purge", Resource: ids.Branch}
				if err := saveSecretRegistry(&r); err != nil {
					t.Fatal(err)
				}
			}
			if err := saveCleanupConfig(cfg); err != nil {
				t.Fatal(err)
			}
			if err := runSecretCleanup(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			_, _ = executeSecret(t.Context(), secretRequest{Operation: "reconcile", Root: repo.root})
			out, err := executeSecret(t.Context(), secretRequest{Operation: "cleanup-reconcile"})
			after := cleanupTestRegistry(t)
			if after.Generation != r.Generation || after.Pending == nil || after.Pending.ID != r.Pending.ID {
				t.Fatal("maintenance or unconfirmed reconcile bypassed hold")
			}
			if mode == "branch" {
				if err == nil {
					t.Fatal("active branch permitted reconciliation")
				}
				repo.git("switch", "--detach")
			} else if err != nil || out.Confirmation == "" || len(out.Records) != 1 {
				t.Fatal("missing explicit recovery preview")
			}
			if mode == "unknown" {
				cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-reconcile"})
			} else {
				if err := saveCleanupConfig(defaultCleanupConfig()); err != nil {
					t.Fatal(err)
				}
				if err := runSecretCleanup(t.Context(), now); err != nil {
					t.Fatal(err)
				}
			}
			if r := cleanupTestRegistry(t); r.Pending != nil || r.Resources[ids.Branch].State != "destroyed" {
				t.Fatal("eligible operation did not recover")
			}
		})
	}
}

func TestSecretCleanupLegacyCascadeBackup(t *testing.T) {
	for _, schema := range []int{1, 2} {
		cfg, id := restoreFixture(t)
		b, err := inspectRestoreBackup(cfg, id)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		p, w := secretID(), secretID()
		past := time.Now().Add(-time.Hour)
		r := secretRegistry{Schema: schema, Installation: b.Manifest.Installation, Keys: map[string]*secretKey{}, Resources: map[string]*secretResource{
			p: {ID: p, Kind: "project", Project: p, State: "retired", Deadline: &past, RetiredBy: p, RetentionKind: "project"},
			w: {ID: w, Kind: "worktree", Project: p, State: "retired", Deadline: &past, RetiredBy: p, RetentionKind: "project"},
		}}
		for name, v := range map[string]any{"registry.json": r, "cleanup.json": defaultCleanupConfig(), "host.json": restoreHostMetadata{Vault: cfg, DataDirectory: restoreDataPath()}} {
			raw, _ := json.Marshal(v)
			if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		contents := restoreContents{Root: root}
		if err := validateRestoreContents(&contents, b); err != nil {
			t.Fatal(err)
		}
		secretFixture(t)
		if err := saveSecretRegistry(&contents.Registry); err != nil {
			t.Fatal(err)
		}
		if err := runSecretCleanup(t.Context(), time.Now()); err != nil {
			t.Fatal(err)
		}
		status := cleanupTestRun(t, "")(secretRequest{Operation: "cleanup-status"})
		after := cleanupTestRegistry(t)
		if after.Schema != schema || after.Resources[w].State != "retired" || !strings.Contains(strings.ToLower(status.Message), "legacy") {
			t.Fatalf("schema %d lost legacy retention hold or reason", schema)
		}
	}
}

func TestSecretCleanupAmbiguousGitBranch(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	repo.git("tag", "main")
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	if _, err := executeSecret(t.Context(), secretRequest{Operation: "cleanup-retire", Resource: ids.Project}); err == nil {
		t.Fatal("Git's ambiguous short ref hid an active branch")
	}
}

func TestSecretCleanupScheduledBranchHold(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "branch", Key: "BRANCH_KEY", Value: "original"})
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "LOCAL_KEY", Value: "original"})
	cleanupTestConfirm(t, run, secretRequest{Operation: "delete", Scope: "branch", Key: "BRANCH_KEY"})
	cleanupTestConfirm(t, run, secretRequest{Operation: "delete", Scope: "worktree", Key: "LOCAL_KEY"})
	now := time.Now().Add(8 * 24 * time.Hour)
	swap(t, &secretsNow, func() time.Time { return now })
	if err := runSecretCleanup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	r := cleanupTestRegistry(t)
	if r.Keys[secretKeyID(ids.Branch, "BRANCH_KEY")] == nil || r.Keys[secretKeyID(ids.Worktree, "LOCAL_KEY")] != nil || r.Pending != nil {
		t.Fatal("branch hold failed or blocked unrelated key purge")
	}
	if run(secretRequest{Operation: "cleanup-status"}).Management["holds"] == nil {
		t.Fatal("silent active branch hold")
	}
	repo.git("switch", "--detach")
	if err := runSecretCleanup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if len(cleanupTestRegistry(t).Keys) != 0 {
		t.Fatal("eligible branch key never purged")
	}
}

func TestSecretCleanupPendingProject(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "KEY", Value: "original"})
	repo.git("switch", "--detach")
	cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-retire", Resource: ids.Project})
	now := time.Now().Add(32 * 24 * time.Hour)
	r := cleanupTestRegistry(t)
	r.Pending = &secretOperation{ID: secretID(), Resource: ids.Project, Kind: "cleanup-purge", Origin: "automatic"}
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}
	cfg := defaultCleanupConfig()
	cfg.Worktree = "never"
	if err := saveCleanupConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := runSecretCleanup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if cleanupTestRegistry(t).Generation != r.Generation {
		t.Fatal("resumed despite new child hold")
	}
	cfg.Worktree = "1h"
	if err := saveCleanupConfig(cfg); err != nil {
		t.Fatal(err)
	}
	repo.git("switch", "main")
	if err := runSecretCleanup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if cleanupTestRegistry(t).Generation != r.Generation {
		t.Fatal("resumed with checked out descendant")
	}
	repo.git("switch", "--detach")
	if err := runSecretCleanup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	r = cleanupTestRegistry(t)
	if r.Pending != nil || len(r.Keys) != 0 || r.Resources[ids.Project].State != "destroyed" {
		t.Fatal("valid cascade never resumed")
	}
}

func TestSecretCleanupLegacyKeyFinalization(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	_, token, err := createSecretToken(repo.root, "cleanup", "worktree", []string{"cleanup"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := cleanupTestRegistry(t)
	r.Pending = &secretOperation{ID: secretID(), Kind: "purge-key", Resource: ids.Worktree, Key: "GONE"}
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}

	var code, reads atomic.Int32
	code.Store(404)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" {
			t.Error("journal recovery attempted vault mutation")
		}
		switch req.URL.Path {
		case "/v1/sys/seal-status":
			w.Write([]byte(`{"initialized":true,"sealed":false}`))
		case "/v1/kv/metadata/projects/" + ids.Project + "/worktrees/" + ids.Worktree + "/GONE":
			reads.Add(1)
			w.WriteHeader(int(code.Load()))
		default:
			t.Error("recovery probed an unrelated path")
			w.WriteHeader(403)
		}
	}))
	defer server.Close()
	cfg := defaultVaultConfig()
	cfg.Address = server.URL
	if err := saveVaultConfig(cfg); err != nil {
		t.Fatal(err)
	}
	q := secretRequest{Operation: "cleanup-reconcile"}
	if status, _ := secretAPICall(t, token, q); status != 403 {
		t.Fatal("application token could finalize journal")
	}
	if err := runSecretCleanup(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := executeSecret(t.Context(), secretRequest{Operation: "reconcile", Root: repo.root}); err == nil {
		t.Fatal("project route accepted legacy journal")
	}
	preview := run(q)
	if preview.Confirmation == "" || !strings.Contains(preview.Message, "GONE") || len(preview.Resources) != 1 || preview.Resources[0].ID != ids.Worktree || reads.Load() != 1 {
		t.Fatal("missing verified journal-only preview")
	}
	q.Confirm = preview.Confirmation
	for _, status := range []int32{200, 403, 503} {
		code.Store(status)
		if _, err := executeSecret(t.Context(), q); err == nil {
			t.Fatalf("finalized on metadata HTTP %d", status)
		}
	}
	if got := cleanupTestRegistry(t); got.Generation != r.Generation || got.Pending == nil {
		t.Fatal("uncertain evidence changed pending operation")
	}
	code.Store(404)
	r.Resources[ids.Worktree].Project = ids.Branch
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}
	if _, err := executeSecret(t.Context(), q); err == nil {
		t.Fatal("accepted invalid project ownership")
	}
	r.Resources[ids.Worktree].Project = ids.Project
	id := secretKeyID(ids.Worktree, "GONE")
	r.Keys[id] = &secretKey{Resource: ids.Project, Name: "GONE", Deleted: true, Version: 1}
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}
	if _, err := executeSecret(t.Context(), q); err == nil {
		t.Fatal("accepted mismatched key owner")
	}
	delete(r.Keys, id)
	if err := saveSecretRegistry(&r); err != nil {
		t.Fatal(err)
	}
	fresh := run(q)
	if fresh.Confirmation == "" || fresh.Confirmation == q.Confirm || cleanupTestRegistry(t).Pending == nil {
		t.Fatal("stale confirmation finalized journal")
	}
	q.Confirm = fresh.Confirmation
	before := reads.Load()
	run(q)
	after := cleanupTestRegistry(t)
	if reads.Load() != before+1 || after.Pending != nil || after.Resources[ids.Worktree].State != "active" {
		t.Fatal("journal not finalized after fresh absence check")
	}
}

func TestSecretCleanupBoundedGitEvidence(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	ids := cleanupTestRun(t, repo.root)(secretRequest{Operation: "register"}).Context
	repo.git("switch", "--detach")
	repo.git("worktree", "add", "--detach", filepath.Join(repo.temp, "linked"))
	if err := os.WriteFile(filepath.Join(repo.common, "worktrees", "linked", "locked"), []byte(strings.Repeat("x", dashboardBatchLimit+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := executeSecret(t.Context(), secretRequest{Operation: "cleanup-retire", Resource: ids.Project}); err == nil {
		t.Fatal("trusted oversized Git inventory")
	}
}

func TestSecretCleanupStatusOneInventoryPerBranch(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	run(secretRequest{Operation: "register"})
	for _, key := range []string{"FIRST", "SECOND"} {
		run(secretRequest{Operation: "set", Scope: "branch", Key: key, Value: "entry"})
		cleanupTestConfirm(t, run, secretRequest{Operation: "delete", Scope: "branch", Key: key})
	}
	now := time.Now().Add(8 * 24 * time.Hour)
	swap(t, &secretsNow, func() time.Time { return now })
	scans := 0
	swap(t, &worktreeLstat, func(path string) (os.FileInfo, error) {
		if path == repo.root {
			scans++
		}
		return os.Lstat(path)
	})
	if run(secretRequest{Operation: "cleanup-status"}).Management["holds"] == nil || scans != 1 {
		t.Fatalf("expected one inventory for both held keys, got %d", scans)
	}
}

func TestSecretCleanupRestoreRetirementOwner(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := cleanupTestRun(t, repo.root)
	ids := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "KEY", Value: "one"})
	repo.git("switch", "--detach")
	cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-retire", Resource: ids.Project})
	before := cleanupTestRegistry(t)
	restore := secretRequest{Operation: "cleanup-restore", Root: repo.root, Resource: ids.Worktree}
	if out, err := executeSecret(t.Context(), restore); err == nil || !strings.Contains(err.Error(), "owning project") || out.Confirmation != "" {
		t.Errorf("child must direct the operator to the owning project without offering confirmation: %v", err)
	}
	if after := cleanupTestRegistry(t); after.Generation != before.Generation || after.Pending != nil {
		t.Fatal("wrong-owner restore modified the registry")
	}
	cleanupTestConfirm(t, run, secretRequest{Operation: "cleanup-restore", Resource: ids.Project})
	after := cleanupTestRegistry(t)
	if after.Resources[ids.Worktree].State != "active" || after.Keys[secretKeyID(ids.Worktree, "KEY")].Deleted {
		t.Fatal("project restore failed to recover child")
	}
	if out, err := executeSecret(t.Context(), restore); err == nil || out.Confirmation != "" {
		t.Fatal("offered restore for an active scope")
	}
}
