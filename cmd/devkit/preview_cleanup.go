package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

const (
	destroyWarning        = "Cleanup may be partial and volumes may already be gone. Please inspect Docker and saved state before retrying."
	destroyBlockedWarning = "Compose down was blocked. Check Docker inventory, preview ownership and saved state before retrying."
)

type previewCleanupBlocked struct{ error }

// The caller holds the preview lock. Compose down --remove-orphans can act on
// containers missing devkit labels, so a managed-only scan cannot prove ownership.
// After Compose, include original IDs even if all their labels have changed.
func previewCleanupMembers(ctx context.Context, path string, before []container) ([]container, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	dir := filepath.Dir(path)
	name := filepath.Base(dir)
	common := filepath.Join(dir, "..", "..", "..") // <common>/devkit/runs/<preview>
	var saved struct {
		Name     string
		Services map[string]struct{ Labels map[string]any }
	}
	data, err := readPrivate(path, 16<<20)
	if err != nil || json.Unmarshal(data, &saved) != nil || len(saved.Services) == 0 ||
		!previewID.MatchString(name) || path != filepath.Join(runDir(common, name), "compose.json") ||
		(saved.Name != "" && saved.Name != name) {
		return nil, fail("Cannot verify the saved Compose project.")
	}
	for _, s := range saved.Services {
		if s.Labels[managedLabel] != "true" || s.Labels["devkit.preview"] != name || s.Labels["devkit.repository"] != common {
			return nil, fail("Saved service ownership conflicts with the preview.")
		}
	}
	rows, err := hostContainers(ctx)
	if err != nil || ctx.Err() != nil {
		return nil, fail("Complete Docker inventory unavailable.")
	}
	original := make(map[string]bool, len(before))
	for _, c := range before {
		original[c.ID] = true
	}
	var members []container
	for _, c := range rows {
		l := c.Config.Labels
		project := l["com.docker.compose.project"]
		if project != name && l["devkit.preview"] != name && !original[c.ID] {
			continue
		}
		if project != name || l[managedLabel] != "true" || l["devkit.preview"] != name ||
			l["devkit.repository"] != common || !fullContainerID.MatchString(c.ID) {
			return nil, fail("Docker container ownership conflicts with the preview or Compose project.")
		}
		members = append(members, c)
	}
	return members, nil
}

func verifyPreviewCleanup(ctx context.Context, path, action string, before []container) error {
	members, err := previewCleanupMembers(ctx, path, before)
	if err != nil {
		return err
	}
	for _, c := range members {
		if action == "destroy" {
			return fail("Preview containers remain after Compose down.")
		}
		if c.State.Running || (c.State.Status != "exited" && c.State.Status != "created") {
			return fail("A preview container is active or its stopped state is uncertain.")
		}
	}
	return nil
}

// A confirmed project operation must check its reviewed evidence against
// this last inventory, even if an earlier inventory already matched.
type previewCleanup struct {
	validate func([]container) error
	run      func(string, ...string) error
}

func (op previewCleanup) execute(ctx context.Context, path, action string) error {
	before, err := previewCleanupMembers(ctx, path, nil)
	if err == nil && op.validate != nil {
		err = op.validate(before)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return previewCleanupBlocked{err}
	}
	warning := "Stop may be partial. Please inspect Docker before retrying."
	if action == "destroy" {
		warning = destroyWarning
		err = op.run(path, "down", "--volumes", "--remove-orphans")
	} else {
		err = op.run(path, "stop")
	}
	if err == nil {
		err = verifyPreviewCleanup(ctx, path, action, before)
	}
	if err != nil {
		return fmt.Errorf("%w %s", err, warning)
	}
	return nil
}
