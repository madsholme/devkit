package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// The preview lock excludes share changes by devkit. Verify the exact live
// connector and remote bindings under the share lock, never extending expiry.
func verifyRebindShare(s share, common string) error {
	release, err := lockShares()
	if err != nil {
		return err
	}
	defer release()
	rows, err := dockerContainers()
	if err != nil {
		return err
	}
	var shares []share
	found := 0
	for _, c := range rows {
		if current, ok := shareOf(c); ok {
			shares = append(shares, current)
			if current == s && c.State.Running {
				found++
			}
		}
	}
	if found != 1 || s.Container == "" || s.Owner == "" || s.Repository != common || !time.Now().Before(s.Expires) {
		return fail("Cannot verify an active share for this checkout. End sharing before rebinding.")
	}
	if err := s.checkConnectors(shares); err != nil {
		return err
	}
	cfg, err := requireShareConfig()
	if err != nil {
		return err
	}
	cf := newCloudflare(cfg)
	if _, err := cf.zoneID(cfg.Domain); err != nil {
		return err
	}
	owner, err := cf.loadShareOwner(false)
	if err != nil {
		return err
	}
	return owner.checkShare(cf, cfg.Domain, s)
}

// Shared previews already have a working model. Stage builds beside it so
// failure or expiry can never strand unshare behind an initial-build marker.
func rebindSharedPreview(root string, cfg projectConfig, env []string, metadata map[string]string, path string, s share) (map[string]any, error) {
	common := metadata["devkit.repository"]
	before, err := readPrivate(path, 16<<20)
	if err != nil {
		return nil, err
	}
	old, err := decodeObject(before)
	if err != nil {
		return nil, err
	}
	web := object(object(old, "services"), cfg.webService())
	labels := stringMap(object(web, "labels"))
	if !isWeb(labels) || labels["traefik.http.services."+s.Preview+".loadbalancer.server.port"] != cfg.webPort() || str(object(web, "environment"), "DEVKIT_PUBLIC_URL") != s.URL {
		return nil, fail("The saved share target changed. End sharing before rebinding.")
	}
	if err := verifyRebindShare(s, common); err != nil {
		return nil, err
	}
	var lease *mediaLease
	if len(cfg.MediaPorts) > 0 {
		unlock, err := lockMediaPorts()
		if err != nil {
			return nil, err
		}
		lease, err = previewMediaLease(path, cfg.MediaPorts, false)
		unlock()
		if err != nil {
			return nil, err
		}
		env = lease.environment(env, cfg.MediaPorts)
	} else if isFile(mediaLeasePath(path)) {
		return nil, fail("End sharing before changing media allocations.")
	}
	model, err := render(root, cfg, "live", env, metadata)
	if err != nil {
		return nil, err
	}
	applyPublicURL(model, s.Preview, s.URL)
	data, err := json.MarshalIndent(model, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if hasBuild(model) {
		candidate := filepath.Join(filepath.Dir(path), "rebind.json")
		if err := writePreviewFile(candidate, data); err != nil {
			return nil, err
		}
		defer os.Remove(candidate)
		if err := composeRun(candidate, "build"); err != nil {
			return nil, err
		}
	}
	source := initialBuild{Worktree: root, Common: common, Project: cfg.Project, Identity: metadata["devkit.identity"]}
	if err := source.checkSource(); err != nil {
		return nil, fail("Checkout identity changed while rebinding the shared preview.")
	}
	if err := verifyRebindShare(s, common); err != nil {
		return nil, err
	}
	inventory, err := gcEvidence(root, common)
	if err != nil {
		return nil, err
	}
	if _, state := gcSourceState(labels, inventory); state != sourceRemoved {
		return nil, fail("Cannot confirm removal of the previous checkout after building.")
	}
	if lease != nil {
		unlock, err := lockMediaPorts()
		if err != nil {
			return nil, err
		}
		defer unlock()
		current, err := previewMediaLease(path, cfg.MediaPorts, false)
		if err != nil || !sameModel(current, lease) {
			return nil, fail("Media allocation changed during rebind.")
		}
	}
	current, err := readPrivate(path, 16<<20)
	if err != nil || !bytes.Equal(current, before) || !time.Now().Before(s.Expires) {
		return nil, fail("Preview changed or share expired during rebind.")
	}
	return model, writePreviewFile(path, data)
}
