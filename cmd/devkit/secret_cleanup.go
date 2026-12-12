package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type cleanupConfig struct {
	Automatic   bool      `json:"automatic"`
	Branch      string    `json:"branch"`
	Worktree    string    `json:"worktree"`
	Project     string    `json:"project"`
	ResumeAfter time.Time `json:"resume_after,omitempty"`
}

func defaultCleanupConfig() cleanupConfig {
	return cleanupConfig{Automatic: true, Branch: "7d", Worktree: "7d", Project: "30d"}
}
func retentionDuration(s string) (time.Duration, error) {
	if s == "never" {
		return 0, nil
	}
	var d time.Duration
	var e error
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseInt(strings.TrimSuffix(s, "d"), 10, 32)
		if err != nil || n < 1 || n > 36500 {
			return 0, fail("Retention must be 1h–36500d, or never")
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		d, e = time.ParseDuration(s)
	}
	if e != nil || d < time.Hour || d > 36500*24*time.Hour {
		return 0, fail("Retention must be 1h–36500d, or never")
	}
	return d, nil
}
func validateCleanupConfig(c cleanupConfig) error {
	for _, s := range []string{c.Branch, c.Worktree, c.Project} {
		if _, e := retentionDuration(s); e != nil {
			return e
		}
	}
	return nil
}
func loadCleanupConfig() (cleanupConfig, error) {
	c := defaultCleanupConfig()
	b, e := readPrivate(filepath.Join(secretStateDir(), "cleanup.json"), 65536)
	if errors.Is(e, os.ErrNotExist) {
		return c, nil
	}
	if e != nil {
		return c, e
	}
	if json.Unmarshal(b, &c) != nil {
		return c, fail("Invalid cleanup configuration")
	}
	return c, validateCleanupConfig(c)
}
func saveCleanupConfig(c cleanupConfig) error {
	if e := validateCleanupConfig(c); e != nil {
		return e
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return writePrivate(filepath.Join(secretStateDir(), "cleanup.json"), b)
}
func retentionValue(c cleanupConfig, kind string) string {
	switch kind {
	case "branch":
		return c.Branch
	case "worktree":
		return c.Worktree
	case "project":
		return c.Project
	}
	return "invalid"
}
func retentionDeadline(c cleanupConfig, kind string, now time.Time) (*time.Time, error) {
	d, e := retentionDuration(retentionValue(c, kind))
	if e != nil || d == 0 {
		return nil, e
	}
	at := now.Add(d)
	return &at, nil
}
func cleanupDue(c cleanupConfig, r secretResource, now time.Time) bool {
	return c.Automatic && r.State == "retired" && r.Deadline != nil &&
		retentionValue(c, r.Kind) != "never" && retentionValue(c, firstOf(r.RetentionKind, r.Kind)) != "never" &&
		!now.Before(*r.Deadline) && (c.ResumeAfter.IsZero() || r.Deadline.After(c.ResumeAfter))
}
func extendRetirement(r *secretResource, deadline *time.Time) {
	if r.State == "retired" {
		if r.Deadline == nil {
			return
		}
		if deadline != nil && r.Deadline.After(*deadline) {
			return
		}
	}
	r.Deadline = deadline
}

// A cascade is a new retirement only for active resources. A previously
// retired child keeps its own restore owner and retirement date.
func retirementPlan(r *secretRegistry, id string, cfg cleanupConfig, now time.Time) ([]secretResource, error) {
	root := r.Resources[id]
	if root == nil || root.State != "active" {
		return nil, fail("Resource is already retired or unavailable")
	}
	affected := affectedSecretResources(r, id)
	if err := checkActiveBranchReferences(r, affected...); err != nil {
		return nil, err
	}
	parent, err := retentionDeadline(cfg, root.Kind, now)
	if err != nil {
		return nil, err
	}
	plan := make([]secretResource, 0, len(affected))
	for _, v := range affected {
		item := *v
		own, err := retentionDeadline(cfg, item.Kind, now)
		if err != nil {
			return nil, err
		}
		if parent == nil || own != nil && parent.After(*own) {
			own = parent
		}
		extendRetirement(&item, own)
		if item.State == "active" {
			item.RetiredBy = id
			item.RetentionKind = item.Kind
			item.RetiredAt = &now
			item.State = "retiring"
		} else if item.State != "retired" {
			return nil, fail("Cannot retire a resource during an interrupted operation")
		}
		plan = append(plan, item)
	}
	return plan, nil
}

// Older cascades saved only the parent's retention kind. Their original
// child protection cannot be inferred from the current host policy.
func legacyRetirement(v *secretResource) bool {
	return v.Kind != "project" && v.State == "retired" &&
		(v.RetentionKind != v.Kind || v.RetiredBy != v.ID && v.RetiredBy != v.Project)
}

func validatePurge(r *secretRegistry, id string, cfg cleanupConfig, now time.Time, automatic bool) error {
	v := r.Resources[id]
	if v == nil || v.State == "destroyed" {
		return fail("Purge target unavailable")
	}
	affected := affectedSecretResources(r, id)
	if automatic {
		ids := make(map[string]bool, len(affected))
		for _, item := range affected {
			if legacyRetirement(item) {
				return fail("Legacy cascade retention is uncertain; review before manual purge")
			}
			if !cleanupDue(cfg, *item, now) {
				return fail("Resource protected by cleanup policy or deadline")
			}
			if item.Kind != "project" {
				parent := r.Resources[item.Project]
				if parent == nil || parent.Kind != "project" {
					return fail("Project registration missing")
				}
				if (parent.State != "active" || item.RetiredBy == parent.ID) && !cleanupDue(cfg, *parent, now) {
					return fail("Project retention still protects this resource")
				}
			}
			ids[item.ID] = true
		}
		for _, key := range r.Keys {
			if ids[key.Resource] && !keyPurgeDue(cfg, r.Resources[key.Resource], key, now) {
				return fail("A key is still protected by cleanup policy or deadline")
			}
		}
	}
	return checkActiveBranchReferences(r, affected...)
}

func keyPurgeDue(cfg cleanupConfig, v *secretResource, key *secretKey, now time.Time) bool {
	return key.Deleted && cleanupDue(cfg, secretResource{Kind: v.Kind, State: "retired", Deadline: key.Deadline}, now)
}

func keyPurgeOwner(r *secretRegistry, op *secretOperation) (*secretResource, error) {
	v := r.Resources[op.Resource]
	if v == nil || v.ID != op.Resource || v.State != "active" {
		return nil, fail("Cannot verify the pending key owner")
	}
	project := r.Resources[v.Project]
	if project == nil || project.ID != v.Project || project.Kind != "project" ||
		project.Project != project.ID || project.State != "active" || (v.Kind == "project" && v != project) {
		return nil, fail("Cannot verify the pending key project")
	}
	return v, nil
}

func validateKeyPurge(r *secretRegistry, op *secretOperation, cfg cleanupConfig, now time.Time, automatic bool) error {
	v, err := keyPurgeOwner(r, op)
	if err != nil {
		return err
	}
	k := r.Keys[secretKeyID(op.Resource, op.Key)]
	if k == nil || k.Resource != op.Resource || k.Name != op.Key || !k.Deleted || k.DeletedBy != "" {
		return fail("Pending key purge lost its ownership or deletion metadata")
	}
	if automatic && !keyPurgeDue(cfg, v, k, now) {
		return fail("Key protected by cleanup policy or deadline")
	}
	return checkActiveBranchReferences(r, v)
}
