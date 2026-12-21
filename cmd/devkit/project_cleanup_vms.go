package main

import (
	"context"
	"fmt"
)

// Include Git-linked recipes even after their last Docker container goes
// away. Carry these same roots through freshCleanupTarget's ownership checks.
func (p *projectCleanupPlan) planVMs(ctx context.Context) {
	targets, err := vmCleanupCatalog(ctx, p.roots...)
	if err != nil {
		p.add("vm", "inventory", "VM inventory", "", p.Choices.VMs).pending("Cannot verify VM discovery. Check recipes, QEMU, Docker and libvirt.")
		return
	}
	recipes := map[string]*vmCleanupRecipe{}
	var batch []*cleanupItem
	blocked := false
	for _, t := range targets {
		if !p.selected[t.root] {
			continue
		}
		i := p.add("vm", t.vm.ControlID, firstOf(t.selector.Name, t.selector.UUID), t.root, p.Choices.VMs)
		if i.Action == "keep" {
			i.keep(t.vm.State + " · keep registration and disks")
			continue
		}
		batch = append(batch, i)
		if reason := cleanupBlocker(t, false); reason != "" {
			i.pending(reason)
			blocked = true
			continue
		}
		recipe := recipes[t.root]
		if recipe == nil {
			recipe, err = readCleanupRecipe(t.root)
			if err != nil {
				i.pending("Cannot safely edit the owning recipe.")
				blocked = true
				continue
			}
			recipes[t.root] = recipe
		}
		i.Reason = t.vm.State + " · stop and unregister, retain disk files"
		i.fingerprint = digest(string(recipe.data), fmt.Sprint(t.vm.PID, "/", t.vm.start, "/", t.sources))
		i.apply = func(ctx context.Context) error { return applyVMCleanupContext(ctx, t, recipe, false, true) }
	}
	if blocked {
		for _, i := range batch {
			if i.Outcome == "planned" {
				i.pending("Resolve the other VM blockers before unregistering this batch.")
			}
		}
	}
}
