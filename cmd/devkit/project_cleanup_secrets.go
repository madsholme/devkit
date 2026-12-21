package main

import (
	"context"
	"fmt"
	"strings"
)

// Only the broker resolves registered resources and retires them. A project
// retirement includes its descendants. A branch never owns a Git worktree.
func (p *projectCleanupPlan) planSecrets(ctx context.Context, inv worktreeEvidence) {
	cfg, err := loadVaultConfig()
	if err == nil && cfg.Provider != "openbao" {
		return
	}
	kind, name := "branch", p.Choices.Branch
	if p.Choices.All {
		kind, name = "project", p.Root
	}
	i := p.add("secrets", kind, name, "", p.Choices.Secrets)
	if i.Action == "keep" {
		i.keep("Keep saved credentials.")
		return
	}
	if err != nil {
		i.pending("Check managed secrets configuration.")
		return
	}
	meta, err := callSecretBrokerContext(ctx, secretRequest{Operation: "context", Root: p.Root})
	if err != nil {
		if strings.HasPrefix(err.Error(), "Project is not enrolled;") {
			i.keep("No enrolled secret scopes.")
			return
		}
		i.pending("Check the secret broker and registered checkout identity.")
		return
	}
	var target *secretResource
	for _, v := range meta.Resources {
		if v.Project != meta.Context.Project || v.Kind != kind || v.State == "destroyed" || (kind == "branch" && v.Name != name) {
			continue
		}
		if target != nil {
			i.pending("Ambiguous secret scope. Check registration.")
			return
		}
		target = v
	}
	if target == nil || target.State == "retired" {
		i.keep("No active registered scope.")
		return
	}
	i.ID = target.ID
	if kind == "branch" {
		for _, r := range inv.records {
			if r.Branch == name {
				i.pending("Branch is checked out. Review again after Git releases it.")
				return
			}
		}
		// A removed ref can still be retired by its registered ID. A reused
		// name must never transfer cleanup to the replacement branch.
		refs, e := dashboardGit(ctx, p.Root, "for-each-ref", "--format=%(refname)", "refs/heads")
		if e != nil || target.RefAnchor == "" || (strings.Contains("\n"+refs+"\n", "\nrefs/heads/"+name+"\n") && branchSecretAnchor(p.checkout, name) != target.RefAnchor) {
			i.pending("Branch identity is uncertain. Check secret registrations.")
			return
		}
	} else if target.ID != meta.Context.Project || target.Anchor != p.checkout.ProjectAnchor {
		i.pending("Project registration changed.")
		return
	}
	q := secretRequest{Operation: "cleanup-retire", Resource: target.ID}
	preview, err := callSecretBrokerContext(ctx, q)
	if err != nil || preview.Confirmation == "" || preview.Cleanup == nil {
		i.pending("Check active Git branches and secret cleanup status. Review after Git releases all affected branches.")
		return
	}
	client, err := newVaultClient(cfg.Address, "")
	if err == nil {
		status, e := client.status(ctx)
		if e != nil || status.State != "ready" {
			err = fail("Vault unavailable.")
		}
	}
	if err != nil {
		i.pending("Managed vault unavailable or sealed. Restore access and review again.")
		return
	}
	i.Reason = fmt.Sprintf("%s · %d scopes, %d entries · retention %s", kind, len(preview.Resources), len(preview.Records), retentionValue(*preview.Cleanup, kind))
	if !preview.Cleanup.Automatic {
		i.Reason += " · automatic purge off"
	}
	q.Confirm = preview.Confirmation
	i.fingerprint = digest(q.Confirm)
	i.apply = func(ctx context.Context) error {
		result, err := callSecretBrokerContext(ctx, q)
		if err != nil || result.Confirmation != q.Confirm {
			return fail("Secret confirmation changed or retirement failed.")
		}
		for _, v := range result.Resources {
			if v.ID == q.Resource && v.State == "retired" {
				happened("project-cleanup-secrets", "", kind+" scope retired")
				return nil
			}
		}
		return fail("Secret retirement unverified.")
	}
}
