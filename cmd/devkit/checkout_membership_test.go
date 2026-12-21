package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLinkedCheckoutReplacement(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "--lock", "-b", "feature", linked)
	projectHost(t, r.temp)
	swap(t, &hostContainers, withDashboardContainers())
	swap(t, &dockerContainers, withContainers())
	if !knownGitCheckoutContext(t.Context(), linked) || !knownGitCheckout(linked) {
		t.Fatal("locked checkout rejected")
	}
	if err := os.Rename(linked, linked+"-saved"); err != nil {
		t.Fatal(err)
	}
	if knownGitCheckoutContext(t.Context(), linked) || knownGitCheckout(linked) {
		t.Error("missing locked checkout accepted")
	}
	replacement := newGitRepo(t)
	if err := os.Rename(replacement.root, linked); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linked, "README.md"), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := planGitAction(t.Context(), actionRequest{Action: "git-fetch", Worktree: linked})
	if err == nil || knownGitCheckout(linked) {
		t.Error("Git accepted replacement checkout")
	}
	if _, err := readDocumentWith(t.Context(), linked, "README.md", knownGitCheckoutContext); err == nil {
		t.Error("read replacement document")
	}
	if _, err := planActionContext(t.Context(), actionRequest{Action: "live", Worktree: linked}); err == nil {
		t.Error("planned live in replacement checkout")
	}
	if _, err := existingContainerProjects(nil); err == nil {
		t.Error("accepted replacement for Compose registration")
	}
	trees, _ := newDashboardReads().trees(t.Context(), r.common)
	if _, ok := branchOf(trees, linked); ok {
		t.Error("dashboard exposed replacement checkout")
	}
	if _, ok := branchOf(trees, r.root); !ok {
		t.Error("dashboard hid valid main checkout")
	}
	if trees, _ := registeredProjectTrees(t.Context(), r.common); len(trees) > 1 {
		t.Error("CLI exposed replacement checkout")
	}
}

func TestLinkedDocumentReadBudget(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "-b", "feature", linked)
	projectHost(t, r.temp)
	for range 9 {
		target, err := os.MkdirTemp(r.temp, "repo-")
		if err != nil {
			t.Fatal(err)
		}
		if e := exec.Command("git", "init", "-b", "main", target).Run(); e != nil {
			t.Fatal(e)
		}
	}
	scans := 0
	swap(t, &hostContainers, func(context.Context) ([]container, error) { scans++; return nil, nil })
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\necho git >>\"$GIT_COUNT\"\nexec \"$REAL_GIT\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("GIT_COUNT", count)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	for range 4 {
		if _, e := readDocumentWith(t.Context(), linked, "AGENTS.md", knownGitCheckoutContext); e != nil {
			t.Fatal(e)
		}
	}
	data, err := os.ReadFile(count)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("4 linked document reads, 10 repos, Git", bytes.Count(data, []byte("\n")), "Docker", scans)
	if bytes.Count(data, []byte("\n")) > 16 || scans != 0 {
		t.Fatal("unrelated repositories or containers scanned")
	}
}

func TestCheckoutPlanningSkipsOfflineSibling(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "--lock", "-b", "feature", linked)
	projectHost(t, r.temp)
	swap(t, &hostContainers, withDashboardContainers())
	if err := os.Rename(linked, linked+"-saved"); err != nil {
		t.Fatal(err)
	}
	if _, err := planActionContext(t.Context(), actionRequest{Action: "live", Worktree: r.root}); err != nil {
		t.Error(err)
	}
	if _, err := registeredProjectTrees(t.Context(), r.root); err == nil {
		t.Error("incomplete ownership catalog accepted")
	}
}

func TestCheckoutPlanningSkipsBareRecord(t *testing.T) {
	r := newGitRepo(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	r.git("clone", "--bare", r.root, bare)
	projects := t.TempDir()
	linked := filepath.Join(projects, "linked")
	r.git("--git-dir="+bare, "worktree", "add", linked, "main")
	projectHost(t, projects)
	swap(t, &hostContainers, withDashboardContainers())
	if _, err := planActionContext(t.Context(), actionRequest{Action: "live", Worktree: linked}); err != nil {
		t.Error(err)
	}
	if _, err := planActionContext(t.Context(), actionRequest{Action: "live", Worktree: bare}); err == nil {
		t.Error("bare directory accepted as checkout")
	}
}

func TestDashboardLaunchRejectsReplacedCheckout(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "--lock", "-b", "feature", linked)
	projectHost(t, r.temp)
	swap(t, &hostContainers, withDashboardContainers())
	swap(t, &dockerContainers, withContainers())
	plan, err := planActionContext(t.Context(), actionRequest{Action: "up", Worktree: linked})
	if err != nil || plan.checkoutID != digest(r.common, linked) {
		t.Fatal("missing launch identity", err)
	}
	if err := os.Rename(linked, linked+"-saved"); err != nil {
		t.Fatal(err)
	}
	replacement := newGitRepo(t)
	if err := os.Rename(replacement.root, linked); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVKIT_BY", "dashboard")
	t.Setenv("DEVKIT_JOB_CHECKOUT", plan.checkoutID)
	t.Chdir(linked)
	called := false
	swap(t, &hook, func(string, projectConfig, string, []string) (bool, error) { called = true; return false, fail("stop") })
	swap(t, &assertOwner, noOwnerCheck)
	t.Setenv("DEV_DOMAIN", "devkit.test")
	if _, _, err := repository(); err == nil {
		t.Error("mismatched planned identity allowed")
	}
	if err := preparePreview("live", ""); err == nil || called {
		t.Error("replacement reached hooks")
	}
}

func TestDocumentSaveRetainsLinkedRepository(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "--lock", "-b", "feature", linked)
	projectHost(t, r.temp)
	swap(t, &hostContainers, withDashboardContainers())
	swap(t, &dockerContainers, withContainers())
	plan, err := planDocumentSave(actionRequest{Worktree: linked, Path: "docs/new.md", Expected: "new", Content: "Original project"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(linked, linked+"-saved"); err != nil {
		t.Fatal(err)
	}
	replacement := newGitRepo(t)
	replacement.git("worktree", "add", "-b", "branch", linked)
	projectHost(t, replacement.temp)
	if !knownGitCheckout(linked) {
		t.Fatal("expected independently registered worktree")
	}
	t.Setenv("DEVKIT_BY", "dashboard")
	t.Setenv("DEVKIT_JOB_CHECKOUT", plan.checkoutID)
	if err := saveDocument(linked, "docs/new.md", "new", plan.stdin); err == nil {
		t.Fatal("saved to another project")
	}
}
