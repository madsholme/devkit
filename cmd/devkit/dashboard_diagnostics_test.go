package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func diagnosticCookie(t *testing.T, now time.Time) *http.Cookie {
	t.Helper()
	cfg, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	const hash = "fixture-hash"
	ensureObject(cfg, "web")["password_hash"] = hash
	if err := writeConfigFile(cfg); err != nil {
		t.Fatal(err)
	}
	secret, err := sessionSecret()
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: sessionCookie, Value: newSession(secret, hash, now)}
}

// Run a real subprocess with disposable Docker state, including the same pipes
// and HTTP request cancellation used by the dashboard.
func dashboardLogFixture(t *testing.T, script string) (http.Handler, *http.Cookie, *container, *container) {
	t.Helper()
	_, registered := registeredContainerFixture(t)
	web := runningWeb("demo-main")
	web.ID = strings.Repeat("a", 64)
	swap(t, &hostContainers, func(ctx context.Context) ([]container, error) {
		return []container{web, *registered}, nil
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n[ \"$1\" = logs ] || exit 1\n"+script+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	h, err := newHandler()
	if err != nil {
		t.Fatal(err)
	}
	return h, diagnosticCookie(t, time.Now()), &web, registered
}

func TestDashboardDiagnosticAccess(t *testing.T) {
	h, signed, web, registered := dashboardLogFixture(t, "echo sensitive-log")
	web.Config.Cmd = []string{"sensitive-command"}
	registered.Config.Env = []string{"OTHER=sensitive-value"}
	calls := 0
	var revoke func()
	swap(t, &hostContainers, func(context.Context) ([]container, error) {
		calls++
		if revoke != nil {
			revoke()
		}
		return []container{*web, *registered}, nil
	})
	get := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		return r
	}
	check := func(state string, cookie *http.Cookie, allowed bool) {
		t.Helper()
		for _, selector := range []string{"preview=demo-main&service=web", "container=" + registered.ID} {
			for _, endpoint := range []string{"/api/container?", "/api/logs?", "/api/logs?follow=1&"} {
				before := calls
				r := get(endpoint+selector, cookie)
				if !allowed {
					if r.Code != http.StatusUnauthorized || calls != before {
						t.Errorf("%s %s%s: status %d, lookups %d", state, endpoint, selector, r.Code, calls-before)
					}
					continue
				}
				if r.Code != http.StatusOK || calls == before {
					t.Errorf("%s%s: status %d, lookups %d", endpoint, selector, r.Code, calls-before)
				} else if endpoint == "/api/container?" {
					if strings.Contains(r.Body.String(), "sensitive-") {
						t.Error("unsafe container details")
					}
				} else if r.Body.String() != "sensitive-log\n" {
					t.Error("missing authorized log")
				}
			}
		}
	}
	expired := diagnosticCookie(t, time.Now().Add(-sessionLife-time.Minute))
	check("anonymous", nil, false)
	check("expired", expired, false)
	check("signed in", signed, true)
	cfg, err := readConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	// Revoke this session while the handler is waiting for Docker.
	delete(cfg, "web")
	revoke = func() {
		if err := writeConfigFile(cfg); err != nil {
			t.Fatal(err)
		}
	}
	if r := get("/api/container?preview=demo-main", signed); r.Code != http.StatusUnauthorized {
		t.Errorf("session ended during inspection: %d", r.Code)
	}
	revoke = nil
	check("password removed", signed, false)
	root := url.QueryEscape(documentHost(t))
	for _, path := range []string{"/api/containers", "/api/resources", "/api/documents?worktree=" + root, "/api/document?worktree=" + root + "&path=docs/plans/one.md"} {
		if r := get(path, nil); r.Code != http.StatusOK || strings.Contains(r.Body.String(), "sensitive-") {
			t.Errorf("anonymous summary %s: %d", path, r.Code)
		}
	}
}

func TestDashboardHistoryProjection(t *testing.T) {
	path := freshHistory(t)
	projectHost(t, t.TempDir())
	record(event{Action: "stop", Preview: "demo-main", Detail: "sensitive-old", By: "sensitive-actor"})
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	record(event{Action: "start", Preview: "demo-main", Detail: "sensitive-new", By: "dashboard", OK: true})
	h, err := newHandler()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/api/history?preview=demo-main", nil))
	var response struct{ Events []historyEventView }
	if r.Code != http.StatusOK || strings.Contains(r.Body.String(), "sensitive-") || strings.Contains(r.Body.String(), "detail") ||
		json.Unmarshal(r.Body.Bytes(), &response) != nil || len(response.Events) != 2 ||
		response.Events[0].Action != "start" || !response.Events[0].OK || response.Events[1].By != "other" || response.Events[1].OK {
		t.Fatalf("unsafe or unexpected dashboard history: %d %s", r.Code, r.Body.String())
	}
	local, err := readHistory("", 0)
	if err != nil || len(local) != 2 || local[1].Detail != "sensitive-old" {
		t.Fatal("original local history lost", err)
	}
}

func TestHistoryFailureSummaries(t *testing.T) {
	path := freshHistory(t)
	_, err := hook(t.TempDir(), projectConfig{Hooks: map[string]string{"check": ": sensitive-hook; exit 23"}}, "check", os.Environ())
	if err == nil {
		t.Fatal("expected failed hook")
	}
	if strings.Contains(err.Error(), "sensitive-") || !strings.Contains(err.Error(), "sh failed with exit status 23") {
		t.Error("hook error should contain only the operation and exit status")
	}
	failed("live", "", fmt.Errorf("sensitive-context: %w", err))
	failed("review", "", fail("sensitive-message"))
	failed("start", "demo-main", fmt.Errorf("sensitive-context: %w", fail("No saved preview configuration in this repository.")))
	failed("setup", "", &commandError{"sensitive-executable", fmt.Errorf("sensitive-cause")})
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "sensitive-") || !strings.Contains(string(data), "sh failed with exit status 23") || !strings.Contains(string(data), "No saved preview configuration") {
		t.Fatalf("unsafe or uninformative history: %s %v", data, err)
	}
}

func TestDashboardProcessArguments(t *testing.T) {
	cmd := exec.Command("sh", "-c", "read line", "sensitive-argument")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer in.Close()
	res := resources{users: map[uint32]string{}}
	res.processes = res.sampleProcesses(1 << 20)
	for _, p := range res.processes {
		if p.PID == cmd.Process.Pid {
			data, err := json.Marshal(p)
			if err != nil || p.Name == "" || strings.Contains(string(data), "sensitive-") || strings.Contains(string(data), "\"command\"") {
				t.Fatal("process arguments disclosed or name missing", err)
			}
			return
		}
	}
	t.Fatal("test process absent")
}

func TestHistoryRejectsUntrustedCommandMetadata(t *testing.T) {
	path := freshHistory(t)
	root := t.TempDir()
	projectHost(t, root)
	swap(t, &repository, func() (string, string, error) { return root, root, nil })
	const bad = "https://user:sensitive-marker@example.invalid/demo"
	// Older CLI versions wrote unchecked command arguments, including in the
	// action name for unrecognized Git subcommands.
	legacyEvents := []event{
		{Action: "start", Preview: bad}, {Action: "git-" + bad, Worktree: root},
		{Action: "git-sync", Worktree: bad}, {Action: "document-save", Preview: "docs/" + bad + ".md"},
		{Action: "vm-stop", Preview: bad}, {Action: "container-start", Preview: bad},
	}
	for _, legacy := range legacyEvents {
		if err := appendEvent(legacy); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", bad}, {"git", bad}} {
		if _, err := dispatch(args); err == nil {
			t.Fatal("invalid command succeeded")
		}
	}
	actions := []string{"share", "unshare", "vm-cleanup", "container-stop", "project-create", "document-save"}
	for _, action := range actions {
		failed(action, bad, fail("sensitive-marker"))
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "sensitive-marker") {
		t.Fatal("failed CLI input persisted", err)
	}
	h, err := newHandler()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/api/history", nil))
	var response struct{ Events []historyEventView }
	if r.Code != http.StatusOK || strings.Contains(r.Body.String(), "sensitive-marker") ||
		json.Unmarshal(r.Body.Bytes(), &response) != nil || len(response.Events) != len(legacyEvents)+len(actions)+2 {
		t.Fatal("history leaked failed CLI input or lost events")
	}
	if data, err := json.Marshal(historyReport("", 30)); err != nil || strings.Contains(string(data), "sensitive-marker") {
		t.Fatal("structured CLI history leaked failed input", err)
	}
}

func TestHistoryRetainsRecognizedTargets(t *testing.T) {
	freshHistory(t)
	root := filepath.Join(t.TempDir(), "feature branch")
	for _, e := range []event{
		{Action: "document-save", Preview: "docs/plans/Design notes.md"},
		{Action: "vm-start", Preview: "Rød VM (Ubuntu 24.04)"},
		{Action: "vm-stop", Preview: "live-" + digest("fixture")},
		{Action: "vm-restart", Preview: "11111111-2222-3333-4444-555555555555"},
		{Action: "container-start", Preview: "devkit_db-1"},
		{Action: "container-stop", Preview: strings.Repeat("a", 64)},
		{Action: "git credentials bind", Preview: root},
		{Action: "git-fetch", Worktree: root},
		{Action: "live", Preview: "demo-main", Worktree: root},
	} {
		if e.Worktree == "" {
			failed(e.Action, e.Preview, fail("operation failed"))
			rows, err := readHistory("", 1)
			if err != nil || len(rows) != 1 || rows[0].Action != e.Action || rows[0].Preview != e.Preview {
				t.Fatalf("failed event lost valid target: %+v", e)
			}
		}
		view := dashboardHistory([]event{e})[0]
		if view.Action != e.Action || view.Preview != e.Preview || view.Worktree != e.Worktree {
			t.Fatalf("projected event lost valid metadata: %+v", e)
		}
	}
}
