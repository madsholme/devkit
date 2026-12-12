package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Report evidence is never used for authorization. Pin each directory before
// reading below it, including the Git directory supplied by Docker labels.
func reportSubdir(dir *os.File, name string) (*os.File, error) {
	fd, err := syscall.Openat(int(dir.Fd()), name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func reportRuns(ctx context.Context, common string) (*os.File, error) {
	invalid := fail("Cannot verify Git common directory.")
	if !filepath.IsAbs(common) || filepath.Clean(common) != common || common == "/" {
		return nil, invalid
	}
	dir, err := os.Open("/")
	if err != nil {
		return nil, invalid
	}
	for _, part := range strings.Split(common[1:], "/") {
		next, err := reportSubdir(dir, part)
		dir.Close()
		if err != nil {
			return nil, invalid
		}
		dir = next
	}
	defer dir.Close()
	actual, err := observationGit(ctx, common, "--git-dir=.", "rev-parse", "--path-format=absolute", "--git-common-dir")
	pinned, pinErr := dir.Stat()
	current, statErr := os.Lstat(common)
	if err != nil || actual != common || pinErr != nil || statErr != nil || !os.SameFile(pinned, current) {
		return nil, invalid
	}
	parent, err := reportSubdir(dir, "devkit")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return reportSubdir(parent, "runs")
}

// Missing entries are only authoritative after a successful scan. A nil
// value reserves an affected ID without making other readable rows unknown.
func reportSaved(ctx context.Context, common string, visible map[string][]container, includeSaved bool) (map[string]map[string]string, error) {
	saved := map[string]map[string]string{}
	runs, err := reportRuns(ctx, common)
	if errors.Is(err, os.ErrNotExist) {
		return saved, nil
	}
	if err != nil {
		return nil, err
	}
	defer runs.Close()
	const maxRuns = 1024
	names, err := runs.Readdirnames(maxRuns + 1)
	if (err != nil && err != io.EOF) || len(names) > maxRuns {
		return nil, fail("Saved inventory unavailable.")
	}
	sort.Strings(names)
	remaining := int64(32 << 20)
	for _, id := range names {
		if !previewID.MatchString(id) || (!includeSaved && len(visible[id]) == 0) {
			continue
		}
		labels, err := readReportModel(runs, common, id, &remaining)
		if !errors.Is(err, os.ErrNotExist) {
			saved[id] = labels
		}
	}
	return saved, nil
}

func readReportModel(runs *os.File, common, id string, remaining *int64) (map[string]string, error) {
	dir, err := reportSubdir(runs, id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	fd, err := syscall.Openat(int(dir.Fd()), "compose.json", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "compose.json")
	defer f.Close()
	info, err := f.Stat()
	limit := min(*remaining, 16<<20)
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > limit {
		return nil, fail("Saved model unavailable.")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	*remaining -= int64(len(data))
	var model map[string]any
	if err != nil || int64(len(data)) > limit || json.Unmarshal(data, &model) != nil {
		return nil, fail("Saved model unreadable.")
	}
	if name, ok := model["name"]; ok && name != id {
		return nil, fail("Saved Compose project mismatch.")
	}
	for _, service := range object(model, "services") {
		if object(asObject(service), "labels")[managedLabel] != "true" {
			return nil, fail("Unmanaged service in saved configuration.")
		}
	}
	labels := savedSourceLabels(model, common, id)
	if labels[managedLabel] != "true" {
		return nil, fail("Saved source unavailable.")
	}
	return labels, nil
}
