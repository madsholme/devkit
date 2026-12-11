package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A filtered worktree list cannot distinguish a removed checkout from one
// Git still knows about but the host cannot currently access.
type worktreeEvidence struct {
	complete bool
	records  []worktreeRecord
}

type worktreeRecord struct {
	worktree
	locked, prunable bool
	info             os.FileInfo
	err              error
}

var worktreeLstat = os.Lstat

func worktreeEvidenceOf(root string) (worktreeEvidence, error) {
	out, err := git(root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return worktreeEvidence{}, err
	}
	return parseWorktreeEvidence(out)
}

func gcEvidence(root, common string) (worktreeEvidence, error) {
	inventory, err := worktreeEvidenceOf(root)
	if err != nil {
		return worktreeEvidence{}, err
	}
	return inventory.verifyRegistrations(common)
}

// Git can silently omit even a locked checkout when its registration's
// gitdir file is unreadable. Each linked checkout needs one record in
// addition to the repository's main worktree (or bare directory).
func (inventory worktreeEvidence) verifyRegistrations(common string) (worktreeEvidence, error) {
	dir := filepath.Join(common, "worktrees")
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && len(inventory.records) == 1 {
		return inventory, nil
	}
	if err == nil && info.IsDir() {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries)+1 == len(inventory.records) {
			return inventory, nil
		}
	}
	return worktreeEvidence{}, fail("Cannot verify all Git worktree registrations.")
}

// -z preserves embedded newlines in paths and lock reasons. Require complete
// records, including the final empty field, before trusting a missing row.
func parseWorktreeEvidence(out string) (worktreeEvidence, error) {
	invalid := fail("Git worktree inventory is incomplete.")
	data, ok := strings.CutSuffix(out, "\x00\x00")
	if !ok {
		return worktreeEvidence{}, invalid
	}
	var inventory worktreeEvidence
	seen := map[string]bool{}
	for block := range strings.SplitSeq(data, "\x00\x00") {
		first, rest, _ := strings.Cut(block, "\x00")
		path, ok := strings.CutPrefix(first, "worktree ")
		if !ok || !filepath.IsAbs(path) || filepath.Clean(path) != path || seen[path] {
			return worktreeEvidence{}, invalid
		}
		seen[path] = true
		record := worktreeRecord{worktree: worktree{Path: path}}
		head, ref, bare := "", false, false
		for field := range strings.SplitSeq(rest, "\x00") {
			key, value, _ := strings.Cut(field, " ")
			switch {
			case key == "HEAD" && head == "" && (len(value) == 40 || len(value) == 64) && strings.Trim(value, "0123456789abcdef") == "":
				head = value
			case key == "branch" && !ref && strings.HasPrefix(value, "refs/heads/") && value != "refs/heads/":
				record.Branch = strings.TrimPrefix(value, "refs/heads/")
				ref = true
			case field == "detached" && !ref:
				ref = true
			case field == "bare" && !bare:
				bare = true
			case key == "locked" && !record.locked:
				record.locked = true
			case key == "prunable" && !record.prunable:
				record.prunable = true
			default:
				return worktreeEvidence{}, invalid
			}
		}
		if (bare && (head != "" || ref)) || (!bare && (head == "" || !ref)) {
			return worktreeEvidence{}, invalid
		}
		// A zero HEAD is valid for an unborn branch. A detached zero HEAD
		// can mean Git failed to read a registered branch.
		if !bare && record.Branch == "" && strings.Trim(head, "0") == "" {
			return worktreeEvidence{}, invalid
		}
		record.info, record.err = worktreeLstat(path)
		inventory.records = append(inventory.records, record)
	}
	inventory.complete = true
	return inventory, nil
}

func (inventory worktreeEvidence) trees() []worktree {
	var trees []worktree
	for _, r := range inventory.records {
		if r.locked || r.present() {
			trees = append(trees, r.worktree)
		}
	}
	return trees
}

func (r worktreeRecord) present() bool {
	return !r.prunable && r.err == nil && r.info.IsDir()
}

// ENOENT can also mean an ancestor disappeared or was replaced by a link.
// Require an accessible immediate parent and an unambiguous directory chain.
func confirmedAbsent(path string, err error) bool {
	if !errors.Is(err, os.ErrNotExist) {
		return false
	}
	parent := filepath.Dir(path)
	for dir := parent; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		info, err := worktreeLstat(dir)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	f, err := os.OpenRoot(parent)
	if err != nil {
		return false
	}
	_, err = f.Lstat(filepath.Base(path))
	return f.Close() == nil && errors.Is(err, os.ErrNotExist)
}

const (
	sourceUnknown = "source_unknown"
	sourcePresent = "source_present"
	sourceRemoved = "source_removed"
)

func gcSourceState(labels map[string]string, inventory worktreeEvidence) (path, state string) {
	path = labels["devkit.worktree"]
	if !inventory.complete {
		return path, sourceUnknown
	}
	if path != "" {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return path, sourceUnknown
		}
		for _, r := range inventory.records {
			if r.Path != path {
				continue
			}
			if r.present() {
				return path, sourcePresent
			}
			if !r.locked && r.prunable && confirmedAbsent(path, r.err) {
				return path, sourceRemoved
			}
			return path, sourceUnknown
		}
		if _, err := worktreeLstat(path); confirmedAbsent(path, err) {
			return path, sourceRemoved
		}
		return path, sourceUnknown
	}

	// Legacy live previews only recorded the branch. Even a prunable
	// registration on that branch prevents inferring removal.
	branch := labels["devkit.branch"]
	if labels["devkit.mode"] != "live" || branch == "" {
		return "", sourceUnknown
	}
	for _, r := range inventory.records {
		if r.Branch == branch {
			if r.present() {
				return r.Path, sourcePresent
			}
			return r.Path, sourceUnknown
		}
	}
	return "(branch " + branch + ")", sourceRemoved
}

// A failed rebind may have saved a new source while old containers still
// own the data. Require the same repository as assertOwner, and agreement
// on every nonempty source field, including across retained services.
func gcContainersAgree(name, common string, saved map[string]string, inventory worktreeEvidence, rows []container) bool {
	source := previewSourceLabels(saved)
	for _, c := range rows {
		labels := c.Config.Labels
		if labels["devkit.preview"] != name {
			continue
		}
		if labels["devkit.repository"] != common {
			return false
		}
		// A legacy branch-only model cannot override an exact Docker path.
		if source["devkit.worktree"] == "" && labels["devkit.worktree"] != "" {
			if _, state := gcSourceState(labels, inventory); state != sourceRemoved {
				return false
			}
		}
		for key, value := range previewSourceLabels(labels) {
			if value == "" {
				continue
			}
			if source[key] != "" && source[key] != value {
				return false
			}
			source[key] = value
		}
	}
	return true
}
