package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"
)

func keyVersions(ctx context.Context, c *vaultClient, path string) ([]int, error) {
	var meta struct {
		Data struct {
			Versions map[string]struct {
				Destroyed bool `json:"destroyed"`
			} `json:"versions"`
		} `json:"data"`
	}
	if e := c.call(ctx, "GET", "kv/metadata/"+path, nil, &meta); e != nil {
		return nil, e
	}
	var versions []int
	for s, v := range meta.Data.Versions {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || len(versions) > 1000 {
			return nil, fail("Unexpected version metadata")
		}
		if !v.Destroyed {
			versions = append(versions, n)
		}
	}
	sort.Ints(versions)
	return versions, nil
}
func changeSecretKey(ctx context.Context, c *vaultClient, r *secretRegistry, q secretRequest, out secretResponse, selected string) (secretResponse, error) {
	k := r.Keys[secretKeyID(selected, q.Key)]
	if k == nil {
		return out, fail("This scope does not own the key; choose its owner explicitly")
	}
	out.Confirmation = fmt.Sprintf("%s:%s:%s:%d", q.Operation, selected, q.Key, r.Generation)
	if q.Confirm != out.Confirmation {
		out.Message = "Confirm the selected owned key; inherited values are unchanged"
		return out, nil
	}
	cfg, e := loadCleanupConfig()
	if e != nil {
		return out, e
	}
	path, e := resourceKVPath(r.Resources[selected], q.Key)
	if e != nil {
		return out, e
	}
	if q.Operation == "delete" {
		if k.Deleted {
			return out, fail("Key is already deleted")
		}
		k.Versions, e = keyVersions(ctx, c, path)
		if e != nil {
			return out, e
		}
		k.Deadline, e = retentionDeadline(cfg, r.Resources[selected].Kind, secretsNow())
		if e != nil {
			return out, e
		}
	} else if !k.Deleted {
		return out, fail("Key is not deleted")
	}
	r.Pending = &secretOperation{ID: secretID(), Kind: q.Operation + "-key", Resource: selected, Key: q.Key}
	if e = secretAudit(q.Operation, selected, q.Key); e != nil {
		return out, e
	}
	if e = saveSecretRegistry(r); e != nil {
		return out, e
	}
	e = reconcileSecretDeletion(ctx, c, r)
	out.Message = "Owned key " + q.Operation + " completed"
	return out, e
}
func affectedSecretResources(r *secretRegistry, id string) []*secretResource {
	var resources []*secretResource
	v := r.Resources[id]
	if v == nil {
		return resources
	}
	for _, item := range r.Resources {
		if item.State != "destroyed" && (item.ID == id || (v.Kind == "project" && item.Project == id)) {
			resources = append(resources, item)
		}
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].ID < resources[j].ID })
	return resources
}

// A project cascade needs one complete, unfiltered Git inventory. Even a
// missing or prunable checkout may still have a registered branch.
func checkActiveBranchReferences(r *secretRegistry, affected ...*secretResource) error {
	var project string
	branches := map[string]bool{}
	for _, v := range affected {
		if v.Kind != "branch" {
			continue
		}
		if v.Name == "" || v.Project == "" || project != "" && project != v.Project {
			return fail("Invalid branch registration")
		}
		project = v.Project
		branches[v.Name] = true
	}
	if len(branches) == 0 {
		return nil
	}
	p := r.Resources[project]
	if p == nil || p.Kind != "project" || p.State == "destroyed" {
		return fail("Project registration missing")
	}
	c, err := inspectSecretCheckout(p.Path)
	if err != nil || c.ProjectAnchor != p.Anchor || c.Root != p.Path {
		return fail("Cannot verify registered project checkout")
	}
	// Read directly from Git with a timeout and an output limit. Never use
	// the dashboard's cached inventory as cleanup authority.
	inventory, err := dashboardWorktrees(context.Background(), c.Root)
	if err == nil {
		inventory, err = inventory.verifyRegistrations(c.Common)
	}
	if err != nil || !inventory.complete {
		return fail("Cannot verify all active branch references")
	}
	for _, tree := range inventory.records {
		// Git may qualify a short branch name when it collides with a tag.
		if tree.Branch != "" && (branches[tree.Branch] || branches["heads/"+tree.Branch] || branches["refs/heads/"+tree.Branch]) {
			return fail("An existing worktree still uses this branch; switch/remove it using Git first")
		}
	}
	return nil
}
func cleanupRecords(r *secretRegistry, affected []*secretResource, key string) []secretRecord {
	ids := map[string]bool{}
	for _, item := range affected {
		ids[item.ID] = true
	}
	records := []secretRecord{}
	for _, k := range r.Keys {
		if ids[k.Resource] && (key == "" || k.Name == key) {
			records = append(records, secretRecord{secretEntryMeta: k.secretEntryMeta, Name: k.Name, Resource: k.Resource, Scope: r.Resources[k.Resource].Kind, Version: k.Version, Deleted: k.Deleted, Deadline: k.Deadline})
		}
	}
	return records
}

func pendingCleanupGuard(r *secretRegistry, cfg cleanupConfig, now time.Time, automatic bool) error {
	op := r.Pending
	switch op.Kind {
	case "cleanup-retire":
		return checkActiveBranchReferences(r, affectedSecretResources(r, op.Resource)...)
	case "cleanup-purge", "purge-key":
		if automatic && op.Origin != "automatic" {
			return fail("Manual or unknown purge origin requires explicit confirmation")
		}
		if op.Kind == "purge-key" {
			return validateKeyPurge(r, op, cfg, now, automatic)
		}
		return validatePurge(r, op.Resource, cfg, now, automatic)
	}
	return nil
}

// Older versions saved the registry twice after purging one key. A crash
// between those writes leaves no key record but a live purge journal. Verify
// metadata absence on both requests and never issue a second DELETE.
func finalizeLegacyKeyPurge(ctx context.Context, c *vaultClient, r *secretRegistry, q secretRequest, out secretResponse) (secretResponse, error) {
	op := r.Pending
	v, err := keyPurgeOwner(r, op)
	if err != nil {
		return out, err
	}
	if op.ID == "" {
		return out, fail("Cannot verify the pending operation ID")
	}
	for _, k := range r.Keys {
		if k.Resource == op.Resource && k.Name == op.Key {
			return out, fail("Conflicting pending key registration")
		}
	}
	path, err := resourceKVPath(v, op.Key)
	if err != nil {
		return out, err
	}
	if err := checkActiveBranchReferences(r, v); err != nil {
		return out, err
	}
	if status, err := c.status(ctx); err != nil || status.State != "ready" {
		return out, fail("OpenBao unavailable or sealed")
	}
	var ve vaultError
	if err := c.call(ctx, "GET", "kv/metadata/"+path, nil, nil); !errors.As(err, &ve) || ve.Code != 404 {
		return out, fail("Cannot confirm absence of the purged key. Preserve the journal and check the matching vault and registry")
	}
	out.Resources = []*secretResource{v}
	out.Confirmation = fmt.Sprintf("finalize-key-purge:%s:%d:%s", digest(op.ID+"\n"+path), r.Generation, cleanupConfigDigest(*out.Cleanup))
	if q.Confirm != out.Confirmation {
		out.Message = "Confirm clearing only the completed purge journal for absent key " + op.Key + ". No vault data will change."
		return out, nil
	}
	if err := secretAudit("finalize-key-purge", v.ID, op.Key); err != nil {
		return out, err
	}
	r.Pending = nil
	return out, saveSecretRegistry(r)
}

// Only the operator route may explicitly authorize finishing a held purge.
// Bind the fresh decision to the exact remaining journal, registry and policy.
func confirmPendingPurge(ctx context.Context, c *vaultClient, r *secretRegistry, q secretRequest, out secretResponse) (secretResponse, error) {
	op := r.Pending
	if err := pendingCleanupGuard(r, *out.Cleanup, secretsNow(), false); err != nil {
		return out, err
	}
	out.Resources = affectedSecretResources(r, op.Resource)
	if op.Kind == "purge-key" {
		out.Resources = []*secretResource{r.Resources[op.Resource]}
	}
	out.Records = cleanupRecords(r, out.Resources, op.Key)
	out.Confirmation = fmt.Sprintf("cleanup-reconcile:%s:%d:%s", op.ID, r.Generation, cleanupConfigDigest(*out.Cleanup))
	if q.Confirm != out.Confirmation {
		out.Message = "Confirm permanent manual purge of the remaining entries, even if automatic cleanup is paused or retention has not expired"
		return out, nil
	}
	if err := secretAudit("confirm-pending-purge", op.Resource, op.Key); err != nil {
		return out, err
	}
	return out, reconcileSecretDeletion(ctx, c, r)
}

func executeCleanup(ctx context.Context, r *secretRegistry, q secretRequest) (secretResponse, error) {
	out := secretResponse{Records: []secretRecord{}}
	cfg, e := loadCleanupConfig()
	if e != nil {
		return out, e
	}
	out.Cleanup = &cfg
	switch q.Operation {
	case "cleanup-config":
		if q.Cleanup == nil {
			return out, nil
		}
		next := *q.Cleanup
		if e = validateCleanupConfig(next); e != nil {
			return out, e
		}
		// A caller cannot erase the resume barrier by omitting it from a JSON request.
		next.ResumeAfter = cfg.ResumeAfter
		if !cfg.Automatic && next.Automatic {
			next.ResumeAfter = secretsNow().UTC()
		}
		out.Confirmation = fmt.Sprintf("cleanup-config:%d:%s:%s", r.Generation, cleanupConfigDigest(cfg), cleanupPolicyDigest(next))
		if q.Confirm != out.Confirmation {
			out.Cleanup = &next
			out.Message = "New retention applies to new retirements. Existing deadlines remain protected; overdue purge requires a separate resume confirmation."
			return out, nil
		}
		if e = secretAudit("cleanup-config", "", ""); e != nil {
			return out, e
		}
		e = saveCleanupConfig(next)
		out.Cleanup = &next
		return out, e
	case "cleanup-resume":
		out.Confirmation = fmt.Sprintf("cleanup-resume:%d:%s", r.Generation, cleanupConfigDigest(cfg))
		for _, v := range r.Resources {
			if v.State == "retired" && v.Deadline != nil && !cfg.ResumeAfter.IsZero() && !v.Deadline.After(cfg.ResumeAfter) {
				out.Resources = append(out.Resources, v)
			}
		}
		for _, key := range r.Keys {
			if key.Deleted && key.Deadline != nil && !cfg.ResumeAfter.IsZero() && !key.Deadline.After(cfg.ResumeAfter) {
				out.Records = append(out.Records, secretRecord{secretEntryMeta: key.secretEntryMeta, Name: key.Name, Resource: key.Resource, Scope: r.Resources[key.Resource].Kind, Version: key.Version, Deleted: true, Deadline: key.Deadline})
			}
		}
		if q.Confirm != out.Confirmation {
			out.Message = "Confirm allowing automatic purge of overdue retired secrets (subject to current retention settings)"
			return out, nil
		}
		if !cfg.Automatic {
			return out, fail("Enable automatic cleanup before resuming")
		}
		cfg.ResumeAfter = time.Time{}
		if e = secretAudit("cleanup-resume", "", ""); e != nil {
			return out, e
		}
		return out, saveCleanupConfig(cfg)
	case "cleanup-reconcile":
		if r.Pending == nil {
			out.Message = "No interrupted operation"
			return out, nil
		}
		c, e := managedVaultClient()
		if e != nil {
			return out, e
		}
		if op := r.Pending; op.Kind == "purge-key" && op.Origin == "" && r.Keys[secretKeyID(op.Resource, op.Key)] == nil {
			return finalizeLegacyKeyPurge(ctx, c, r, q, out)
		}
		if r.Pending.Kind == "cleanup-purge" || r.Pending.Kind == "purge-key" {
			return confirmPendingPurge(ctx, c, r, q, out)
		}
		return out, reconcileSecretWrite(ctx, c, r)
	case "cleanup-status":
		holds := map[string]string{}
		now := secretsNow()
		for _, v := range r.Resources {
			if v.State != "active" {
				out.Resources = append(out.Resources, v)
			}
			if legacyRetirement(v) {
				out.Message = "Legacy cascade retention is uncertain. Restore or review a manual purge."
				holds[v.ID] = out.Message
			} else if cleanupDue(cfg, *v, now) {
				if err := validatePurge(r, v.ID, cfg, now, true); err != nil {
					holds[v.ID] = err.Error()
				}
			}
		}
		checked := map[string]bool{}
		for _, k := range r.Keys {
			v := r.Resources[k.Resource]
			if v == nil || v.State != "active" || checked[v.ID] || !keyPurgeDue(cfg, v, k, now) {
				continue
			}
			checked[v.ID] = true
			if err := checkActiveBranchReferences(r, v); err != nil {
				holds[v.ID] = err.Error()
			}
		}
		if op := r.Pending; op != nil {
			out.Message = "Interrupted operation. Review with secrets cleanup reconcile."
			if err := pendingCleanupGuard(r, cfg, now, true); err != nil {
				out.Message = err.Error() + ". " + out.Message
			}
			holds[op.Resource] = out.Message
		}
		if len(holds) != 0 {
			out.Management = map[string]any{"holds": holds}
		}
		return out, nil
	}
	if r.Pending != nil {
		return out, fail("Reconcile interrupted operations before starting cleanup")
	}
	v := r.Resources[q.Resource]
	if v == nil || v.State == "destroyed" {
		return out, fail("Unknown or permanently deleted resource")
	}
	// A restore only touches entries retired by the requested scope. Do
	// not acknowledge a no-op or silently widen it to a project restore.
	if q.Operation == "cleanup-restore" {
		if v.State != "retired" {
			return out, fail("Only a retired resource can be restored")
		}
		if v.RetiredBy != v.ID {
			if v.Kind != "project" && v.RetiredBy != "" && v.RetiredBy == v.Project {
				return out, fail("Restore the owning project to recover this resource")
			}
			return out, fail("Cannot verify retirement ownership. Review cleanup status")
		}
	}
	affected := affectedSecretResources(r, v.ID)
	out.Resources = affected
	out.Records = cleanupRecords(r, affected, "")
	op := q.Operation
	out.Confirmation = fmt.Sprintf("%s:%s:%d:%s", op, v.ID, r.Generation, cleanupConfigDigest(cfg))
	if op == "cleanup-preview" {
		out.Message = "Owned secrets only; retirement never deletes Git/files"
		return out, nil
	}
	if op != "cleanup-retire" && op != "cleanup-restore" && op != "cleanup-purge" {
		return out, fail("Unknown cleanup operation")
	}
	var plan []secretResource
	if op == "cleanup-retire" {
		plan, e = retirementPlan(r, v.ID, cfg, secretsNow().UTC())
		if e != nil {
			return out, e
		}
		if q.Confirm != out.Confirmation {
			out.Resources = nil
			for i := range plan {
				out.Resources = append(out.Resources, &plan[i])
			}
		}
	}
	if op == "cleanup-purge" {
		if e = validatePurge(r, v.ID, cfg, secretsNow(), false); e != nil {
			return out, e
		}
	}
	if q.Confirm != out.Confirmation {
		out.Message = "Confirm owned secret " + op + "; no source or Git files change"
		return out, nil
	}
	if e = secretAudit(op, v.ID, ""); e != nil {
		return out, e
	}
	for _, item := range plan {
		*r.Resources[item.ID] = item
	}
	r.Pending = &secretOperation{ID: secretID(), Kind: op, Resource: v.ID, Origin: "manual"}
	if e = saveSecretRegistry(r); e != nil {
		return out, e
	}
	c, e := managedVaultClient()
	if e != nil {
		return out, e
	}
	e = reconcileSecretDeletion(ctx, c, r)
	return out, e
}
func cleanupConfigDigest(c cleanupConfig) string { b, _ := json.Marshal(c); return digest(string(b)) }
func reconcileSecretDeletion(ctx context.Context, c *vaultClient, r *secretRegistry) error {
	op := r.Pending
	if op == nil {
		return nil
	}
	var keys []*secretKey
	affected := affectedSecretResources(r, op.Resource)
	ids := map[string]bool{}
	for _, v := range affected {
		ids[v.ID] = true
	}
	if op.Kind == "delete-key" || op.Kind == "restore-key" || op.Kind == "purge-key" {
		k := r.Keys[secretKeyID(op.Resource, op.Key)]
		if k == nil {
			return fail("Pending operation lost its owned key")
		}
		keys = append(keys, k)
	} else {
		for _, k := range r.Keys {
			if ids[k.Resource] {
				keys = append(keys, k)
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		return secretKeyID(keys[i].Resource, keys[i].Name) < secretKeyID(keys[j].Resource, keys[j].Name)
	})
	for _, k := range keys {
		path, e := resourceKVPath(r.Resources[k.Resource], k.Name)
		if e != nil {
			return e
		}
		switch op.Kind {
		case "delete-key", "cleanup-retire":
			if k.Deleted {
				continue
			}
			if len(k.Versions) == 0 {
				k.Versions, e = keyVersions(ctx, c, path)
				if e != nil {
					return e
				}
				if e = saveSecretRegistry(r); e != nil {
					return e
				}
			}
			if e = c.call(ctx, "POST", "kv/delete/"+path, map[string]any{"versions": k.Versions}, nil); e != nil {
				return e
			}
			k.Deleted = true
			if op.Kind == "cleanup-retire" {
				k.DeletedBy = op.Resource
			} else {
				k.DeletedBy = ""
			}
			if op.Kind == "cleanup-retire" {
				k.Deadline = r.Resources[k.Resource].Deadline
			}
		case "restore-key", "cleanup-restore":
			if op.Kind == "cleanup-restore" && k.DeletedBy != op.Resource {
				continue
			}
			if !k.Deleted {
				continue
			}
			if e = c.call(ctx, "POST", "kv/undelete/"+path, map[string]any{"versions": k.Versions}, nil); e != nil {
				return e
			}
			k.Deleted = false
			k.DeletedBy = ""
			k.Deadline = nil
			k.Versions = nil
		case "cleanup-purge", "purge-key":
			// Metadata deletion permanently removes every version, including versions added by native admin.
			if e = c.call(ctx, "DELETE", "kv/metadata/"+path, nil, nil); e != nil {
				return e
			}
			delete(r.Keys, secretKeyID(k.Resource, k.Name))
			if op.Kind == "purge-key" {
				// Finalize the one-key journal in the same registry write.
				r.Pending = nil
				return saveSecretRegistry(r)
			}
		default:
			return fail("Unknown pending cleanup operation")
		}
		if e = saveSecretRegistry(r); e != nil {
			return e
		}
	}
	if op.Kind == "cleanup-retire" {
		for _, v := range affected {
			v.State = "retired"
		}
	}
	if op.Kind == "cleanup-restore" {
		for _, v := range affected {
			if v.RetiredBy != op.Resource {
				continue
			}
			v.RetiredBy = ""
			v.State = "active"
			v.Deadline = nil
			v.RetiredAt = nil
			v.RetentionKind = ""
		}
	}
	if op.Kind == "cleanup-purge" {
		for _, v := range affected {
			v.State = "destroyed"
			v.Deadline = nil
		}
	}
	r.Pending = nil
	return saveSecretRegistry(r)
}

func cleanupPolicyDigest(c cleanupConfig) string {
	c.ResumeAfter = time.Time{}
	return cleanupConfigDigest(c)
}
