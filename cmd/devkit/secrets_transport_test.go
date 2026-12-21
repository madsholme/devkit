package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecretsCLIParsingNoValueArguments(t *testing.T) {
	q, _, _, e := parseSecretsArgs([]string{"generate", "PASSWORD", "--scope", "worktree", "--length", "40", "--json"})
	if e != nil || q.Operation != "generate" || q.Length != 40 {
		t.Fatalf("parse %+v %v", q, e)
	}
	for _, args := range [][]string{{"set", "KEY", "plaintext"}, {"set", "KEY", "--value", "plaintext"}, {"get", "../system"}, {"cleanup", "config", "set", "--branch-retention", "-1d"}} {
		if _, _, _, e := parseSecretsArgs(args); e == nil {
			t.Errorf("accepted unsafe args %v", args)
		}
	}
	q, _, _, e = parseSecretsArgs([]string{"cleanup", "config", "set", "--automatic", "off", "--branch-retention", "never"})
	if e != nil || q.Cleanup == nil || q.Cleanup.Automatic || q.Cleanup.Branch != "never" {
		t.Fatalf("cleanup off parse %+v %v", q, e)
	}
}
func TestSecretsAPIRequiresAuthAndNoRetainedReveal(t *testing.T) {
	secretFixture(t)
	req := httptest.NewRequest("POST", "http://devkit.test/api/secrets", strings.NewReader(`{"operation":"list"}`))
	w := httptest.NewRecorder()
	secretsWebHandler(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous read status %d", w.Code)
	}
}
func TestSecretsCleanupDisabledPersistsAndKeepsManualRecovery(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	run := func(q secretRequest) secretResponse {
		t.Helper()
		q.Root = repo.root
		o, e := executeSecret(context.Background(), q)
		if e != nil {
			t.Fatalf("%s %v", q.Operation, e)
		}
		return o
	}
	ctx := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "worktree", Key: "TEMP", Value: "stored-temporary-value"})
	cfg := defaultCleanupConfig()
	cfg.Automatic = false
	cfg.Worktree = "1h"
	q := secretRequest{Operation: "cleanup-config", Cleanup: &cfg}
	preview := run(q)
	q.Confirm = preview.Confirmation
	run(q)
	restored, e := loadCleanupConfig()
	if e != nil || restored.Automatic {
		t.Fatal("off not persisted")
	}
	q = secretRequest{Operation: "cleanup-retire", Resource: ctx.Worktree}
	preview = run(q)
	q.Confirm = preview.Confirmation
	run(q)
	q = secretRequest{Operation: "cleanup-restore", Resource: ctx.Worktree}
	preview = run(q)
	q.Confirm = preview.Confirmation
	run(q)
	got := run(secretRequest{Operation: "get", Key: "TEMP", Reveal: true})
	if got.Value != "stored-temporary-value" {
		b, _ := json.Marshal(got)
		t.Fatalf("manual recovery failed %s", b)
	}
}

func TestSecretsProjectProtocolRejectsOperatorRoutes(t *testing.T) {
	for _, op := range []string{"vault-update", "integration-set", "cleanup-config", "agents-install"} {
		r := httptest.NewRequest("POST", "http://localhost/project", strings.NewReader(`{"operation":"`+op+`"}`))
		w := httptest.NewRecorder()
		secretProtocolHandler(false).ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("%s was not rejected as operator-only: %d", op, w.Code)
		}
	}
}

func TestSecretsDashboardPinsKeyOwnersAcrossBranchChanges(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	cfg, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	cfg["projects_dir"] = repo.temp
	if err := writeConfigFile(cfg); err != nil {
		t.Fatal(err)
	}
	swap(t, &dockerContainers, withContainers())
	swap(t, &hostContainers, withDashboardContainers())
	run := cleanupTestRun(t, repo.root)
	main := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "branch", Key: "TOKEN", Value: "main-fixture"})
	run(secretRequest{Operation: "set", Scope: "project", Key: "SHARED", Value: "project-fixture"})
	repo.git("switch", "-c", "release")
	release := run(secretRequest{Operation: "register"}).Context
	run(secretRequest{Operation: "set", Scope: "branch", Key: "TOKEN", Value: "release-fixture"})

	request := func(q secretRequest, want int) secretResponse {
		t.Helper()
		q.Root = repo.root
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://devkit.test/api/secrets", strings.NewReader(string(b)))
		secretProtocolHandlerFor(true, true).ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s %s: got status %d, want %d", q.Operation, q.Key, w.Code, want)
		}
		var result secretResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatalf("%s: invalid JSON response: %v", q.Operation, err)
		}
		if want != http.StatusOK && (result.Value != "" || result.History != nil || result.Confirmation != "") {
			t.Errorf("%s returned a value, history or confirmation after an owner conflict", q.Operation)
		}
		return result
	}
	for _, op := range []string{"get", "history", "rotate", "set", "update", "generate", "delete", "restore"} {
		q := secretRequest{Operation: op, Scope: "branch", Resource: main.Branch, Key: "TOKEN", Expected: 1}
		if op == "get" {
			q.Reveal = true
		}
		if op == "set" || op == "update" {
			q.Value = "test-update"
		}
		request(q, http.StatusConflict)
		q.Resource = ""
		request(q, http.StatusConflict)
	}
	request(secretRequest{Operation: "generate", Scope: "branch", Resource: main.Branch, Key: "NEW"}, http.StatusConflict)
	if got := run(secretRequest{Operation: "get", Scope: "branch", Key: "TOKEN", Reveal: true}); got.Value != "release-fixture" {
		t.Fatal("stale request changed the other branch's value")
	}
	if len(run(secretRequest{Operation: "list", Scope: "branch"}).Records) != 2 {
		t.Fatal("stale request created a new secret")
	}
	get := secretRequest{Operation: "get", Scope: "worktree", Key: "TOKEN", Resource: main.Branch, Reveal: true}
	request(get, http.StatusConflict)
	get.Resource = release.Branch
	if request(get, http.StatusOK).Value != "release-fixture" {
		t.Fatal("did not return inherited value from the correct branch")
	}
	get.Key, get.Resource = "SHARED", main.Project
	if request(get, http.StatusOK).Value != "project-fixture" {
		t.Fatal("did not return inherited project value")
	}
	request(secretRequest{Operation: "generate", Scope: "worktree", Resource: release.Worktree, Key: "SHARED"}, http.StatusOK)
	request(get, http.StatusConflict)
	request(secretRequest{Operation: "rotate", Scope: "branch", Branch: main.Branch, Resource: main.Branch, Key: "TOKEN", Expected: 1}, http.StatusOK)
}
