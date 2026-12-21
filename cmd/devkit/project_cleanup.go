package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Both clients submit choices, never a list of IDs to trust.
type cleanupChoices struct {
	All      bool   `json:"all"`
	Branch   string `json:"branch,omitempty"`
	Previews string `json:"previews"`
	VMs      string `json:"vms"`
	External string `json:"external"`
	Secrets  string `json:"secrets"`
}

func (c *cleanupChoices) validate() error {
	c.Previews = firstOf(c.Previews, "stop")
	c.VMs = firstOf(c.VMs, "keep")
	c.External = firstOf(c.External, "keep")
	c.Secrets = firstOf(c.Secrets, "retire")
	if c.All == (c.Branch != "") || len(c.Branch) > 512 || strings.ContainsAny(c.Branch, " \t\r\n\x00") || strings.HasPrefix(c.Branch, "-") ||
		(c.Previews != "stop" && c.Previews != "remove") || (c.VMs != "keep" && c.VMs != "unregister") ||
		(c.External != "keep" && c.External != "stop") || (c.Secrets != "keep" && c.Secrets != "retire") {
		return usageError("Choose --all or one exact --branch NAME, and supported project cleanup options.")
	}
	return nil
}

type cleanupItem struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Source  string `json:"source,omitempty"`
	Action  string `json:"action"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	// The fingerprint covers private evidence such as the recipe hash and
	// broker confirmation. Never include these inputs in output or job logs.
	fingerprint string
	apply       func(context.Context) error
}
type projectCleanupPlan struct {
	Root         string         `json:"root"`
	Choices      cleanupChoices `json:"choices"`
	Targets      []*cleanupItem `json:"targets"`
	Confirmation string         `json:"confirmation,omitempty"`
	checkout     secretCheckout
	trees        []worktree
	roots        []string
	selected     map[string]bool
}

func (p *projectCleanupPlan) add(kind, id, name, source, action string) *cleanupItem {
	item := &cleanupItem{Kind: kind, ID: id, Name: name, Source: source, Action: action, Outcome: "planned"}
	p.Targets = append(p.Targets, item)
	return item
}
func (i *cleanupItem) pending(reason string) { i.Outcome = "pending"; i.Reason = reason }
func (i *cleanupItem) keep(reason string)    { i.Outcome = "kept"; i.Reason = reason }

func cleanupMembership(ctx context.Context, c secretCheckout) (worktreeEvidence, error) {
	inv, err := dashboardWorktrees(ctx, c.Root)
	if err == nil {
		inv, err = inv.verifyRegistrations(c.Common)
	}
	if err != nil || !inv.complete {
		return inv, fail("Cannot verify all Git worktrees.")
	}
	if len(inv.records) > 128 {
		return inv, fail("Too many worktrees to verify for cleanup.")
	}
	if _, ok := branchOf(inv.trees(), c.Root); !ok {
		return inv, fail("Checkout is no longer registered.")
	}
	return inv, nil
}

// Git registrations can outlive a checkout or point at a replaced folder.
func verifyCleanupCheckout(ctx context.Context, common, root string) error {
	actual, err := dashboardGit(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || actual != common {
		return fail("A checkout no longer matches its Git registration.")
	}
	top, err := dashboardGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil || top != root {
		return fail("A checkout no longer matches its Git registration.")
	}
	return nil
}

func planProjectCleanup(ctx context.Context, root string, choices cleanupChoices) (*projectCleanupPlan, error) {
	if err := choices.validate(); err != nil {
		return nil, err
	}
	checkout, err := inspectSecretCheckout(root)
	if err != nil || checkout.Root != root {
		return nil, fail("Select the exact Git checkout root.")
	}
	inv, err := cleanupMembership(ctx, checkout)
	if err != nil {
		return nil, err
	}
	p := &projectCleanupPlan{Root: root, Choices: choices, Targets: []*cleanupItem{}, checkout: checkout, trees: inv.trees(), selected: map[string]bool{}}
	for _, r := range inv.records {
		if !r.present() {
			if !r.locked && r.prunable && confirmedAbsent(r.Path, r.err) {
				continue
			}
			return nil, fail("A registered checkout is unavailable. Verify Git worktrees before cleanup.")
		}
		if err := verifyCleanupCheckout(ctx, checkout.Common, r.Path); err != nil {
			return nil, err
		}
		p.roots = append(p.roots, r.Path)
		if choices.All || choices.Branch == r.Branch {
			p.selected[r.Path] = true
		}
	}
	if err := p.planContainers(ctx, inv); err != nil {
		return nil, err
	}
	p.planVMs(ctx)
	p.planSecrets(ctx, inv)
	if ctx.Err() != nil {
		return nil, fail("Cleanup review timed out.")
	}
	if len(p.Targets) > 1024 {
		return nil, fail("Too many cleanup targets.")
	}
	data, _ := json.Marshal(p)
	trees, _ := json.Marshal(p.trees)
	evidence := []string{string(data), string(trees), checkout.ProjectAnchor, checkout.WorktreeAnchor, checkout.Common}
	actionable := false
	for _, i := range p.Targets {
		evidence = append(evidence, i.fingerprint)
		if i.Outcome == "planned" {
			actionable = true
		}
	}
	if actionable {
		p.Confirmation = digest(evidence...)
	}
	return p, nil
}

func (p *projectCleanupPlan) checkMembership(ctx context.Context) error {
	c, err := inspectSecretCheckout(p.Root)
	if err != nil || c != p.checkout {
		return fail("Checkout changed.")
	}
	inv, err := cleanupMembership(ctx, c)
	if err != nil {
		return err
	}
	if !slices.Equal(p.trees, inv.trees()) {
		return fail("Git membership changed.")
	}
	return ctx.Err()
}

func (p *projectCleanupPlan) applyTarget(ctx context.Context, i *cleanupItem) error {
	if err := p.checkMembership(ctx); err != nil {
		return err
	}
	if i.Kind == "vm" || i.Kind == "external" {
		if err := verifyCleanupCheckout(ctx, p.checkout.Common, i.Source); err != nil {
			return err
		}
	}
	if i.apply == nil {
		return fail("Missing cleanup operation.")
	}
	return i.apply(ctx)
}

func (p *projectCleanupPlan) execute(ctx context.Context, confirm string) error {
	if confirm == "" || p.Confirmation != confirm {
		return fail("The plan changed. Review cleanup again.")
	}
	for _, i := range p.Targets {
		if i.Kind == "vm" && i.Outcome == "planned" {
			unlock, err := lockVMControl()
			if err != nil {
				return err
			}
			defer unlock()
			break
		}
	}
	p.Confirmation = ""
	outcomes := map[string]string{"stop": "stopped", "remove": "removed", "unregister": "unregistered", "retire": "retired"}
	for _, i := range p.Targets {
		if i.Outcome == "planned" {
			i.Outcome = "not_attempted"
		}
	}
	for _, i := range p.Targets {
		if i.Outcome != "not_attempted" {
			continue
		}
		if err := p.applyTarget(ctx, i); err != nil {
			i.Outcome = "failed"
			i.Reason = "Inspect current state before retrying. Changes may be partial."
			return fail("Cleanup stopped. Review the remaining targets.")
		}
		i.Outcome = outcomes[i.Action]
	}
	return nil
}

func projectCleanupCLI(args []string) (int, error) {
	pos, v, err := splitArgs(args, map[string]bool{"--branch": true, "--previews": true, "--vms": true, "--external": true, "--secrets": true, "--confirm": true}, map[string]bool{"--all": true, "--json": true})
	if err != nil {
		return 2, err
	}
	_, all := v["--all"]
	_, branch := v["--branch"]
	_, asJSON := v["--json"]
	choices := cleanupChoices{all, v["--branch"], v["--previews"], v["--vms"], v["--external"], v["--secrets"]}
	if len(pos) > 0 || all == branch || choices.validate() != nil {
		return 2, usageError("Use project cleanup --branch NAME or --all with supported options.")
	}
	ctx, cancel := dashboardActionContext(context.Background())
	defer cancel()
	review, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	r := newReport("project cleanup", nil)
	root, _, err := observeRepository(review)
	var p *projectCleanupPlan
	if err == nil && os.Getenv("DEVKIT_BY") == "dashboard" && !knownGitCheckoutContext(review, root) {
		err = fail("Checkout no longer registered.")
	}
	if err == nil {
		p, err = planProjectCleanup(review, root, choices)
	}
	if err != nil {
		r.unavailable("cleanup.review", "project", err.Error())
		return r.write(asJSON)
	}
	r.Data = p
	confirm, apply := v["--confirm"]
	if apply {
		err = p.execute(ctx, confirm)
		if err != nil {
			p.Confirmation = ""
			failed("project-cleanup", "", err)
			r.unavailable("cleanup.apply", "project", err.Error())
		}
	}
	for _, i := range p.Targets {
		if i.Outcome == "pending" {
			if apply {
				r.unavailable("cleanup.pending", i.ID, i.Reason)
			} else {
				r.add("cleanup.pending", "warn", i.ID, i.Reason)
			}
		}
	}
	if asJSON {
		return r.write(true)
	}
	if !apply {
		fmt.Fprintln(stdout, "Dry run. No changes made.")
	}
	for _, i := range p.Targets {
		fmt.Fprintf(stdout, "%s  %s %s  %s  %s  %s\n", i.Outcome, i.Kind, i.Name, i.Action, i.Source, i.Reason)
	}
	if err != nil {
		fmt.Fprintln(stdout, err)
	}
	if p.Confirmation != "" {
		if choices.Previews == "remove" {
			fmt.Fprintln(stdout, "Removal deletes preview containers, networks and disposable volumes, including databases.")
		}
		fmt.Fprintln(stdout, "Repeat these options with --confirm", p.Confirmation)
	}
	if len(p.Targets) == 0 {
		fmt.Fprintln(stdout, "No matching resources found.")
	}
	return r.exitCode(), nil
}

func dashboardCleanupPlan(ctx context.Context, req actionRequest) (*projectCleanupPlan, error) {
	if !knownGitCheckoutContext(ctx, req.Worktree) {
		return nil, fail("Select a registered Git checkout.")
	}
	return planProjectCleanup(ctx, req.Worktree, req.Cleanup)
}
