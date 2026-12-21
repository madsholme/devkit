package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func runSecretCleanup(ctx context.Context, now time.Time) error {
	unlock, e := lockSecretState()
	if e != nil {
		return e
	}
	defer unlock()
	cfg, e := loadCleanupConfig()
	if e != nil || !cfg.Automatic {
		return e
	}
	r, e := readSecretRegistry()
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	c, e := managedVaultClient()
	if e != nil {
		return e
	}
	if r.Pending != nil {
		if r.Pending.Kind == "write" {
			return fail("Interrupted write needs explicit reconciliation")
		}
		if err := pendingCleanupGuard(&r, cfg, now, true); err != nil {
			// A pending operation owns the journal until it can safely
			// finish. cleanup status explains the hold.
			return nil
		}
		return reconcileSecretDeletion(ctx, c, &r)
	}
	ids := make([]string, 0, len(r.Resources))
	for id := range r.Resources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		v := r.Resources[id]
		if !cleanupDue(cfg, *v, now) {
			continue
		}
		if validatePurge(&r, id, cfg, now, true) != nil {
			continue
		}
		if e = secretAudit("automatic-purge", id, ""); e != nil {
			return e
		}
		r.Pending = &secretOperation{ID: secretID(), Kind: "cleanup-purge", Resource: id, Origin: "automatic"}
		if e = saveSecretRegistry(&r); e != nil {
			return e
		}
		if e = reconcileSecretDeletion(ctx, c, &r); e != nil {
			return e
		}
	}
	for _, key := range r.Keys {
		v := r.Resources[key.Resource]
		if v == nil || !key.Deleted || v.State != "active" {
			continue
		}
		op := &secretOperation{Kind: "purge-key", Resource: v.ID, Key: key.Name, Origin: "automatic"}
		if validateKeyPurge(&r, op, cfg, now, true) != nil {
			continue
		}
		if e = secretAudit("automatic-key-purge", v.ID, key.Name); e != nil {
			return e
		}
		op.ID = secretID()
		r.Pending = op
		if e = saveSecretRegistry(&r); e != nil {
			return e
		}
		if e = reconcileSecretDeletion(ctx, c, &r); e != nil {
			return e
		}
	}
	return nil
}

type secretMaintenanceState struct {
	LastBackup       time.Time `json:"last_backup,omitempty"`
	RetryBackupAfter time.Time `json:"retry_backup_after,omitempty"`
	BackupError      string    `json:"backup_error,omitempty"`
	LastRenew        time.Time `json:"last_renew,omitempty"`
	Error            string    `json:"error,omitempty"`
}

func readMaintenanceState(path string) (secretMaintenanceState, error) {
	b, err := restoreReadOptional(path, 65536)
	if err != nil {
		return secretMaintenanceState{}, err
	}
	var state *secretMaintenanceState
	if restoreDecode(b, &state) != nil || state == nil {
		return secretMaintenanceState{}, fail("Invalid maintenance state")
	}
	return *state, nil
}

func saveMaintenanceState(path string, state secretMaintenanceState) bool {
	b, err := json.Marshal(state)
	if err != nil || writePrivate(path, b) != nil {
		fmt.Fprintln(os.Stderr, "devkit web: cannot save maintenance.json. Check private state storage and the backup schedule.")
		return false
	}
	return true
}

func runSecretsMaintenance(ctx context.Context) {
	if vaultRestoreGuard() != nil {
		return
	}
	cfg, e := loadVaultConfig()
	if e != nil || cfg.Provider != "openbao" {
		return
	}
	now := secretsNow().UTC()
	path := filepath.Join(secretStateDir(), "maintenance.json")
	state, stateErr := readMaintenanceState(path)
	state.Error = ""
	// Covers native OpenBao unseal, late web startup and transient delivery failures.
	_, dnsErr := restoreDNSCredentials(ctx)
	if e = runSecretCleanup(ctx, now); e != nil {
		state.Error = e.Error()
	}
	if now.Sub(state.LastRenew) >= time.Hour {
		if c, e := managedVaultClient(); e == nil {
			if e = c.call(ctx, "POST", "auth/token/renew-self", map[string]string{"increment": "24h"}, nil); e == nil {
				state.LastRenew = now
			} else {
				state.Error = "Backend credential renewal failed; check vault status and human provisioning"
			}
		}
	}
	if stateErr != nil && !os.IsNotExist(stateErr) {
		// Preserve an uncertain schedule for repair without blocking independent work.
		return
	}
	if dnsErr != nil {
		if state.Error != "" {
			state.Error += " "
		}
		state.Error += dnsRestoreWarning
	}
	if cfg.Backup.Daily && cfg.Backup.Directory != "" && now.Sub(state.LastBackup) >= 24*time.Hour && !now.Before(state.RetryBackupAfter) {
		// Reserve the retry window before taking a snapshot or stopping Traefik.
		// It survives interruption or a failed write of the final result.
		state.RetryBackupAfter = now.Add(time.Hour)
		state.BackupError = "Scheduled backup outcome pending. Check the backup directory."
		if !saveMaintenanceState(path, state) {
			return
		}
		id, err := createVaultBackup()
		// A published copy counts even if subsequent retention failed.
		if id != "" {
			state.LastBackup = now
			state.RetryBackupAfter = time.Time{}
		}
		state.BackupError = ""
		if err != nil {
			state.BackupError = err.Error()
		}
	}
	saveMaintenanceState(path, state)
}
func startSecretsMaintenance() func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runSecretsMaintenance(ctx)
			}
		}
	}()
	return cancel
}

// A local status report never prints values or backend credentials.
func secretsMaintenanceStatus() string {
	s, e := readMaintenanceState(filepath.Join(secretStateDir(), "maintenance.json"))
	if os.IsNotExist(e) {
		return "Not yet checked"
	}
	if e != nil {
		return "Maintenance state unavailable or invalid. Scheduled backups paused."
	}
	if s.Error != "" || s.BackupError != "" {
		return strings.TrimSpace(s.Error + " " + s.BackupError)
	}
	return fmt.Sprintf("Last successful backup: %s", s.LastBackup.Format(time.RFC3339))
}
