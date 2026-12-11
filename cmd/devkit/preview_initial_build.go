package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// An unmarked saved model predates this protocol or has completed its build.
// Publish the marker first, so an interruption never turns a stale image into
// a resumable preview. Keep the rendered model (which can hold secrets) out of it.
type initialBuild struct {
	Common, Preview, Worktree, Project, Identity string
	Model, Lease                                 string
}

// Include the optional lease in the checksum. Losing its field must not turn
// a media build into an apparently valid build without any reservation.
func (p initialBuild) modelDigest(model []byte) string {
	return digest(p.Common, p.Preview, p.Worktree, p.Project, p.Identity, p.Lease, string(model))
}

func initialBuildPath(path string) string {
	return filepath.Join(filepath.Dir(path), "initial-build.pending")
}

func initialBuildGuard(path string) error {
	if _, err := os.Lstat(initialBuildPath(path)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fail("Initial build is unfinished. Retry devkit live in the original checkout or inspect initial-build.pending and compose.json.")
}

func initialBuildConflict() error {
	return fail("Initial build evidence is incomplete or changed. Inspect initial-build.pending, compose.json and any media lease before retrying in the original checkout.")
}

// The caller holds the preview lock and, for a media allocation, the media lock.
func publishPreviewCompose(path string, model map[string]any, metadata map[string]string, lease *mediaLease) error {
	build := hasBuild(model)
	if !build && lease == nil {
		return writeCompose(path, model)
	}
	data, err := json.MarshalIndent(model, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	var ports []byte
	if lease != nil {
		ports, err = json.MarshalIndent(lease, "", "  ")
		if err != nil {
			return err
		}
		ports = append(ports, '\n')
	}
	if build {
		pending := initialBuild{
			Common: metadata["devkit.repository"], Preview: metadata["devkit.preview"],
			Worktree: metadata["devkit.worktree"], Project: metadata["devkit.project"],
			Identity: metadata["devkit.identity"],
		}
		if lease != nil {
			pending.Lease = digest(string(ports))
		}
		pending.Model = pending.modelDigest(data)
		marker, err := json.Marshal(pending)
		if err != nil {
			return err
		}
		if err := writePrivate(initialBuildPath(path), marker); err != nil {
			return err
		}
	}
	if lease != nil {
		if err := writePrivate(mediaLeasePath(path), ports); err != nil {
			return err
		}
	}
	if err := writePreviewFile(path, data); err != nil {
		if lease != nil && !isFile(path) {
			os.Remove(mediaLeasePath(path))
		}
		return err
	}
	return nil
}

func pendingInitialBuild(path string) (*initialBuild, error) {
	file := initialBuildPath(path)
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, initialBuildConflict()
	}
	b, err := readPrivate(file, 16384)
	var p initialBuild
	if err != nil || json.Unmarshal(b, &p) != nil || p.Common == "" || !previewID.MatchString(p.Preview) ||
		p.Worktree == "" || p.Project == "" || p.Identity == "" || path != filepath.Join(runDir(p.Common, p.Preview), "compose.json") {
		return nil, initialBuildConflict()
	}
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, initialBuildConflict()
	}
	model, err := readPrivate(path, info.Size())
	if err != nil || p.Model != p.modelDigest(model) {
		return nil, initialBuildConflict()
	}
	if p.Lease != "" {
		ports, err := readPrivate(mediaLeasePath(path), 1<<20)
		if err != nil || p.Lease != digest(string(ports)) {
			return nil, initialBuildConflict()
		}
	}
	return &p, nil
}

func (p initialBuild) checkSource() error {
	root, common, err := repository()
	if err != nil || root != p.Worktree || common != p.Common {
		return initialBuildConflict()
	}
	cfg, err := loadConfig(root)
	if err != nil || cfg.Project != p.Project {
		return initialBuildConflict()
	}
	_, identity, err := liveIdentity(root)
	if err != nil || identity != p.Identity {
		return initialBuildConflict()
	}
	return nil
}

func finishInitialBuild(path string, p *initialBuild) error {
	if p == nil || p.checkSource() != nil {
		return initialBuildConflict()
	}
	if err := composeRun(path, "build"); err != nil {
		return err
	}
	current, err := pendingInitialBuild(path)
	if err != nil || current == nil || *p != *current || p.checkSource() != nil {
		return initialBuildConflict()
	}
	return os.Remove(initialBuildPath(path))
}
