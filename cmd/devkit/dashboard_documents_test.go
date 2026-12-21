package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDashboardDocumentRequestBudget(t *testing.T) {
	r := newGitRepo(t)
	linked := filepath.Join(t.TempDir(), "feature")
	r.git("worktree", "add", "-b", "docs-budget", linked)
	projectHost(t, r.temp)
	if err := os.WriteFile(filepath.Join(linked, "logo.svg"), []byte("<svg/>"), 0600); err != nil {
		t.Fatal(err)
	}
	swap(t, &dockerContainers, func() ([]container, error) {
		t.Error("dashboard document read used unbounded CLI discovery")
		return nil, nil
	})
	h, err := newHandler()
	if err != nil {
		t.Fatal(err)
	}
	for route, path := range map[string]string{"/api/documents": "", "/api/document": "AGENTS.md", "/api/document-image": "logo.svg"} {
		t.Run(route, func(t *testing.T) {
			target := route + "?" + url.Values{"worktree": {linked}, "path": {path}}.Encode()
			// Exercise cancellation on the Docker-only registration path.
			projectHost(t, t.TempDir())
			ctx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			stopped := make(chan bool, 1)
			swap(t, &hostContainers, func(probe context.Context) ([]container, error) {
				deadline, bounded := probe.Deadline()
				disconnect()
				select {
				case <-probe.Done():
					stopped <- bounded && time.Until(deadline) <= 15*time.Second && errors.Is(probe.Err(), context.Canceled)
				case <-time.After(time.Second):
					stopped <- false
				}
				return nil, probe.Err()
			})
			res := httptest.NewRecorder()
			h.ServeHTTP(res, httptest.NewRequestWithContext(ctx, http.MethodGet, target, nil))
			if res.Code < 400 {
				t.Fatalf("canceled checkout lookup returned HTTP %d", res.Code)
			}
			select {
			case ok := <-stopped:
				if !ok {
					t.Fatal("checkout lookup escaped the request deadline or cancellation")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("checkout lookup did not stop")
			}
			swap(t, &hostContainers, func(context.Context) ([]container, error) {
				return nil, errors.New("docker offline")
			})
			projectHost(t, r.temp)
			res = httptest.NewRecorder()
			h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
			if res.Code != http.StatusOK {
				t.Fatalf("linked checkout unavailable without Docker: %d", res.Code)
			}
			projectHost(t, t.TempDir())
			res = httptest.NewRecorder()
			h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
			if res.Code < 400 {
				t.Fatalf("read a revoked checkout: %d", res.Code)
			}
		})
	}
}
