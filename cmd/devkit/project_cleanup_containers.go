package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Include stopped containers, saved-only previews and incomplete groups. A
// matching name alone is never permission to stop or remove a Compose project.
func (p *projectCleanupPlan) planContainers(ctx context.Context, inv worktreeEvidence) error {
	rows, err := hostContainers(ctx)
	if err != nil {
		return fail("Docker inventory unavailable. Check access and review again.")
	}
	common := p.checkout.Common
	saved, err := reportSaved(ctx, common, nil, true)
	if err != nil {
		return fail("Saved preview inventory unavailable.")
	}
	groups := map[string][]container{}
	for _, c := range rows {
		l := c.Config.Labels
		id := l["devkit.preview"]
		if l[managedLabel] == "true" && l["devkit.repository"] == common {
			groups[id] = append(groups[id], c)
			if _, ok := saved[id]; !ok {
				saved[id] = nil
			}
		}
	}
	for _, id := range sortedKeys(saved) {
		l := saved[id]
		group := groups[id]
		if l == nil {
			if len(group) > 0 && !p.Choices.All && group[0].Config.Labels["devkit.branch"] != p.Choices.Branch {
				continue
			}
			p.add("preview", id, id, "", p.Choices.Previews).pending("Missing or conflicting saved Compose model. Inspect retained containers.")
			continue
		}
		source, state := gcSourceState(l, inv)
		mode := l["devkit.mode"]
		if !p.Choices.All && l["devkit.branch"] != p.Choices.Branch {
			if mode == "review" && p.selected[source] {
				p.add("preview", id, id, source, "keep").keep("Commit review can be shared across branches. Manage it by exact preview ID.")
			}
			continue
		}
		active, shares := 0, 0
		for _, c := range group {
			if c.Config.Labels["devkit.service"] == "share" {
				shares++
				continue
			}
			if c.State.Running || (c.State.Status != "exited" && c.State.Status != "created") {
				active++
			}
		}
		i := p.add("preview", id, id, source, p.Choices.Previews)
		i.Reason = fmt.Sprintf("%s · %d containers, %d active", mode, len(group)-shares, active)
		if shares > 0 {
			i.Reason += " · ends public sharing"
		}
		if state == sourceUnknown || l["devkit.repository"] != common || l["devkit.preview"] != id || (mode != "live" && mode != "review") || (!p.Choices.All && (mode != "live" || l["devkit.identity"] != p.Choices.Branch)) {
			i.pending("Preview ownership is uncertain. Check the source checkout and labels.")
			continue
		}
		path := filepath.Join(runDir(common, id), "compose.json")
		fingerprint, afterUnshare, err := previewCleanupFingerprint(path, l, rows, i.Action)
		if err != nil {
			i.pending(err.Error())
			continue
		}
		if i.Action == "stop" && active == 0 && shares == 0 {
			i.keep(i.Reason + " · already stopped")
			continue
		}
		i.fingerprint = fingerprint
		i.apply = func(ctx context.Context) error { return p.applyPreview(ctx, i, l, path, state, afterUnshare) }
	}
	owners, err := existingContainerProjectsWith(rows, func(root string) ([]worktree, error) { return registeredProjectTrees(ctx, root) })
	if err != nil {
		p.add("external", "external", "Registered stacks", "", p.Choices.External).pending("Cannot verify all existing Compose registrations.")
		return nil
	}
	rows = append([]container(nil), rows...)
	sort.Slice(rows, func(a, b int) bool { return rows[a].ID < rows[b].ID })
	for _, c := range rows {
		owner, ok := owners[c.ID]
		if !ok || !p.selected[owner.Root] {
			continue
		}
		i := p.add("external", c.ID, strings.TrimPrefix(c.Name, "/"), owner.Root, p.Choices.External)
		if i.Action == "keep" || !c.State.Running {
			i.keep("External stack · " + c.State.Status)
			continue
		}
		if note := containerStopNote(c); note != "" {
			i.pending(note)
			continue
		}
		i.apply = func(ctx context.Context) error {
			resolve := func(ctx context.Context, id string) (container, error) {
				row, err := registeredContainer(ctx, id)
				if err != nil || row.ID != id || containerStopNote(row) != "" || p.checkMembership(ctx) != nil {
					return row, fail("External registration changed.")
				}
				current, err := existingContainerProjectsWith([]container{row}, func(root string) ([]worktree, error) { return registeredProjectTrees(ctx, root) })
				if err != nil || current[id] != owner {
					return row, fail("Container owner changed.")
				}
				return row, nil
			}
			return controlContainerWith(ctx, "stop", c.ID, resolve, io.Discard)
		}
	}
	return nil
}

func previewCleanupFingerprint(path string, l map[string]string, rows []container, action string) (string, string, error) {
	data, err := readPrivate(path, 16<<20)
	if err != nil || !json.Valid(data) {
		return "", "", fail("Cannot verify the saved Compose model.")
	}
	if action == "remove" {
		if _, err := pendingInitialBuild(path); err != nil {
			return "", "", fail("Check the pending initial build before removal.")
		}
	}
	id := l["devkit.preview"]
	model, err := decodeObject(data)
	if err != nil || (model["name"] != nil && model["name"] != id) {
		return "", "", fail("Cannot verify the saved Compose project.")
	}
	source := savedSourceLabels(model, l["devkit.repository"], id)
	if !maps.Equal(previewSourceLabels(source), previewSourceLabels(l)) {
		return "", "", fail("Saved preview identity changed.")
	}
	guard := action
	connector := ""
	ids := []string{}
	var members []container
	for _, c := range rows {
		labels := c.Config.Labels
		if labels["devkit.preview"] != id && labels["com.docker.compose.project"] != id {
			continue
		}
		if !fullContainerID.MatchString(c.ID) || labels[managedLabel] != "true" || labels["devkit.repository"] != l["devkit.repository"] || labels["devkit.preview"] != id ||
			(labels["devkit.service"] != "share" && labels["com.docker.compose.project"] != id) {
			return "", "", fail("Conflicting Docker ownership.")
		}
		members = append(members, c)
		evidence := fmt.Sprintf("%s:%s:%t", c.ID, c.State.Status, c.HostConfig.AutoRemove)
		if labels["devkit.service"] == "share" {
			// A recovery stop never permits share revocation.
			if connector != "" {
				return "", "", fail("Conflicting share connectors.")
			}
			guard = "unshare"
			connector = evidence
			continue
		} else if action != "remove" && c.HostConfig.AutoRemove {
			return "", "", fail("Stopping this preview would auto-remove a container. Inspect it before cleanup.")
		}
		ids = append(ids, evidence)
	}
	if !matchingPreviewSources(l, members) {
		return "", "", fail("Conflicting Docker ownership.")
	}
	if err := previewRecoveryGuard(id, guard); err != nil {
		return "", "", err
	}
	sort.Strings(ids)
	// Unsharing can rewrite the saved model. Permit only that exact change
	// and the disappearance of the reviewed connector.
	fingerprint := func(share string) string {
		b, _ := json.Marshal(model)
		return digest(action, string(b), strings.Join(ids, ","), share)
	}
	before := fingerprint(connector)
	if connector == "" {
		return before, "", nil
	}
	applyPublicURL(model, id, "")
	return before, fingerprint(""), nil
}

func (p *projectCleanupPlan) applyPreview(ctx context.Context, i *cleanupItem, l map[string]string, path, state, afterUnshare string) error {
	unlock, err := lockPreview(i.ID)
	if err != nil {
		return err
	}
	defer unlock()
	check := func(rows []container, expected string) error {
		inv, err := cleanupMembership(ctx, p.checkout)
		if err != nil {
			return err
		}
		_, now := gcSourceState(l, inv)
		if now != state || !slices.Equal(inv.trees(), p.trees) {
			return fail("Preview changed.")
		}
		fp, _, err := previewCleanupFingerprint(path, l, rows, i.Action)
		if err != nil || fp != expected {
			return fail("Preview changed.")
		}
		return ctx.Err()
	}
	rows, err := hostContainers(ctx)
	if err != nil {
		return err
	}
	expected := i.fingerprint
	if err := check(rows, expected); err != nil {
		return err
	}
	if afterUnshare != "" {
		if err := quietUnshare(ctx, i.ID); err != nil {
			return err
		}
		expected = afterUnshare
	}
	op := previewCleanup{
		validate: func(members []container) error { return check(members, expected) },
		run:      quietComposeRunner(ctx),
	}
	action := "stop"
	if i.Action == "remove" {
		action = "destroy"
		err = op.destroy(ctx, path)
	} else {
		err = op.execute(ctx, path, "stop")
		if err == nil {
			err = recordRecoveryStop(i.ID)
		}
	}
	if err == nil {
		happened(action, i.ID, "project cleanup")
	}
	return err
}
