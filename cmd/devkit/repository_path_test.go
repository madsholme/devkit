package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecGCExactRepositoryWhitespace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	sibling, current := newGitRepo(t), newGitRepo(t)
	root := sibling.root + " "
	if err := os.Rename(current.root, root); err != nil {
		t.Fatal(err)
	}
	common := filepath.Join(root, ".git")
	t.Chdir(root)

	// Both checkouts have the same project and branch but separate previews.
	live := func(name, path, id string) container {
		c := webContainer("web", true, "healthy", true)
		c.ID = strings.Repeat(id, 64)
		l := c.Config.Labels
		l[managedLabel], l["devkit.preview"] = "true", name
		l["devkit.worktree"], l["devkit.repository"] = path, filepath.Join(path, ".git")
		l["devkit.branch"], l["devkit.identity"] = "main", "main"
		return c
	}
	foreign, own := live("demo-sibling", sibling.root, "a"), live("demo-current", root, "b")
	swap(t, &observeContainers, func(context.Context) ([]container, error) { return []container{foreign, own}, nil })
	if id, err := verifiedExecTarget(""); err != nil || id != own.ID {
		t.Errorf("exec selected %q, want %q: %v", id, own.ID, err)
	}

	var out bytes.Buffer
	swap(t, &stdout, io.Writer(&out))
	swap(t, &savedPreviews, func(dir string) (map[string]map[string]string, error) {
		if dir != common {
			t.Errorf("GC read previews under %q, want %q", dir, common)
		}
		return nil, nil
	})
	if err := gc(false); err != nil {
		t.Error(err)
	}

	if checkout, err := inspectSecretCheckout(root); err != nil || checkout.Root != root || checkout.Common != common {
		t.Errorf("secret checkout selected %q, %q: %v", checkout.Root, checkout.Common, err)
	}
	if got, err := dashboardGit(t.Context(), root, "rev-parse", "--show-toplevel"); err != nil || got != root {
		t.Errorf("dashboard selected %q: %v", got, err)
	}
}

func TestCommandPreservesOnlyGitPathWhitespace(t *testing.T) {
	if out, err := capture("sh", "-c", "printf '  padded  \\n'", "--show-toplevel"); err != nil || out != "padded" {
		t.Fatal(out, err)
	}
}
