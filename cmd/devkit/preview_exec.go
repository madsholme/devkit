package main

import (
	"context"
	"path/filepath"
	"time"
)

// Only discovery has a deadline. An interactive docker exec may run indefinitely.
func verifiedExecTarget(service string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root, common, err := observeRepository(ctx)
	if err != nil {
		return "", err
	}
	id, err := resolveExecTarget(ctx, root, common, service)
	if err != nil {
		return "", err
	}
	freshRoot, freshCommon, err := observeRepository(ctx)
	if err != nil || freshRoot != root || freshCommon != common {
		return "", fail("Checkout changed during exec selection. Inspect the live preview and retry.")
	}
	// A full Docker ID pins the container and its immutable ownership labels.
	current, err := resolveExecTarget(ctx, freshRoot, freshCommon, service)
	if err != nil {
		return "", err
	}
	if current != id || ctx.Err() != nil {
		return "", fail("Could not revalidate the live container for exec. Inspect the live preview and retry.")
	}
	return id, nil
}

func resolveExecTarget(ctx context.Context, root, common, service string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil || !filepath.IsAbs(root) {
		return "", fail("Cannot verify the checkout path.")
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil || !filepath.IsAbs(common) {
		return "", fail("Cannot verify the Git common directory.")
	}
	cfg, err := loadConfig(root)
	if err != nil {
		return "", err
	}
	if service == "" {
		service = cfg.webService()
	}
	branch, identity, err := liveIdentityWith(root, func(root string, args ...string) (string, error) {
		return observationGit(ctx, root, args...)
	})
	if err != nil || identity == "" {
		return "", fail("Cannot verify the current Git identity.")
	}
	rows, err := observeContainers(ctx)
	if err != nil || ctx.Err() != nil {
		return "", fail("Preview inventory unavailable.")
	}
	// A checkout can retain previews for other branches. Match this identity
	// before checking for conflicting claims on the selected preview name.
	var target observedPreviewTarget
	conflicts := map[string]bool{}
	for _, c := range rows {
		l := c.Config.Labels
		if l[managedLabel] != "true" || l["devkit.service"] == "share" {
			continue
		}
		name := l["devkit.preview"]
		if l["devkit.mode"] != "live" || l["devkit.worktree"] != root || l["devkit.repository"] != common ||
			l["devkit.project"] != cfg.Project || l["devkit.identity"] != identity || l["devkit.branch"] != branch {
			conflicts[name] = true
			continue
		}
		if !previewID.MatchString(name) || !fullContainerID.MatchString(c.ID) || !serviceName.MatchString(l["com.docker.compose.service"]) {
			return "", fail("Live preview has incomplete container identity.")
		}
		if target.ID != "" && target.ID != name {
			return "", fail("Several live previews match this checkout and Git identity.")
		}
		target.ID = name
		target.Containers = append(target.Containers, c)
	}
	if target.ID == "" || conflicts[target.ID] {
		return "", fail("No live preview with verified ownership and Git identity for this checkout. Inspect devkit ls and check the preview's identity labels.")
	}
	c, err := selectObservedService(target, service)
	if err != nil {
		return "", err
	}
	// Docker also sets Running on paused containers.
	if !c.State.Running || c.State.Status != "running" {
		return "", fail("The selected live service is not running. Inspect the preview with devkit ls.")
	}
	return c.ID, nil
}
