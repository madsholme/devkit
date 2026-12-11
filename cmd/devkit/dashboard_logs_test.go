package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDashboardLogBudgets(t *testing.T) {
	h, cookie, web, registered := dashboardLogFixture(t, `
case "$LOG_MODE" in
fail) printf 'PRIVATE-FAILURE' >&2; sleep 0.3; exit 42;;
stderr) printf 'raw stderr' >&2;;
overflow) head -c 4194305 /dev/zero;;
limit) head -c 4194304 /dev/zero;;
hang) printf 'PRIVATE-PARTIAL'; exec sleep 3;;
*) printf '%s' "$*";;
esac`)
	for _, target := range []struct{ query, id string }{
		{"preview=demo-main", web.ID},
		{"container=" + registered.ID, registered.ID},
	} {
		for _, mode := range []string{"normal", "fail", "overflow", "limit", "hang", "follow-fail", "follow-stderr"} {
			t.Run(target.query+"/"+mode, func(t *testing.T) {
				t.Setenv("LOG_MODE", strings.TrimPrefix(mode, "follow-"))
				path := "/api/logs?" + target.query
				if strings.HasPrefix(mode, "follow-") {
					path += "&follow=1"
				}
				req := httptest.NewRequest("GET", path, nil)
				req.AddCookie(cookie)
				if mode == "hang" {
					ctx, cancel := context.WithTimeout(req.Context(), 150*time.Millisecond)
					defer cancel()
					req = req.WithContext(ctx)
				}
				rec := httptest.NewRecorder()
				start := time.Now()
				h.ServeHTTP(rec, req)
				switch mode {
				case "normal":
					if rec.Code != 200 || rec.Body.String() != "logs --tail 200 --timestamps "+target.id {
						t.Fatalf("unexpected logs %d %q", rec.Code, rec.Body.String())
					}
				case "follow-stderr":
					if rec.Code != 200 || rec.Body.String() != "raw stderr" {
						t.Fatalf("missing application stderr %d %q", rec.Code, rec.Body.String())
					}
				case "limit":
					if rec.Code != 200 || rec.Body.Len() != 4194304 {
						t.Fatalf("snapshot %d, bytes %d", rec.Code, rec.Body.Len())
					}
				default:
					if rec.Code < 400 || rec.Body.Len() > 1024 || strings.Contains(rec.Body.String(), "PRIVATE") || time.Since(start) > 2*time.Second {
						t.Fatalf("unsafe log response %d, bytes %d, elapsed %s", rec.Code, rec.Body.Len(), time.Since(start))
					}
				}
			})
		}
	}
}

func TestDashboardContainerOwnership(t *testing.T) {
	for _, which := range []string{"ambiguous", "duplicate ID", "unmanaged", "short id", "registered name impersonates id"} {
		t.Run(which, func(t *testing.T) {
			h, cookie, web, registered := dashboardLogFixture(t, "echo PRIVATE")
			query := "preview=demo-main&service=web"
			switch which {
			case "ambiguous":
				other := *web
				other.ID = strings.Repeat("c", 64)
				swap(t, &hostContainers, func(context.Context) ([]container, error) { return []container{other, *web}, nil })
			case "duplicate ID":
				registered.ID = web.ID
			case "unmanaged":
				web.Config.Labels[managedLabel] = "false"
			case "short id":
				web.ID = web.ID[:12]
			case "registered name impersonates id":
				id := strings.Repeat("d", 64)
				registered.Name = "/" + id
				query = "container=" + id
			}
			for _, path := range []string{"/api/container?", "/api/logs?", "/api/logs?follow=1&"} {
				req := httptest.NewRequest("GET", path+query, nil)
				req.AddCookie(cookie)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code < 400 || rec.Code == 401 || strings.Contains(rec.Body.String(), "PRIVATE") {
					t.Errorf("unauthorized %s: %d", path, rec.Code)
				}
			}
		})
	}
}

func TestDashboardFollowCancellation(t *testing.T) {
	for _, reason := range []string{"disconnect", "expiry"} {
		t.Run(reason, func(t *testing.T) {
			h, cookie, _, _ := dashboardLogFixture(t, `
[ "$5" = "--follow" ] || exit 1
printf '2026-03-08T11:25:00.123456789Z %010d' "$$" >&2
exec sleep 8`)
			done := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				h.ServeHTTP(w, r)
			}))
			defer server.Close()
			if reason == "expiry" {
				cookie = diagnosticCookie(t, time.Now().Add(2*time.Second-sessionLife))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/logs?preview=demo-main&follow=1", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(cookie)
			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			const prefix = "2026-03-08T11:25:00.123456789Z "
			buf := make([]byte, len(prefix)+10)
			if _, err := io.ReadFull(response.Body, buf); err != nil || response.StatusCode != 200 {
				t.Fatalf("no unterminated log: %d %v", response.StatusCode, err)
			}
			pid, err := strconv.Atoi(strings.TrimPrefix(string(buf), prefix))
			if err != nil || pid <= 0 {
				t.Fatal("unexpected child PID", string(buf))
			}
			if reason == "disconnect" {
				response.Body.Close()
			}
			select {
			case <-done:
				if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
					t.Fatal("follow child still present", err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("idle stream still active")
			}
		})
	}
}

func TestDashboardPreviewIdentity(t *testing.T) {
	h, cookie, web, _ := dashboardLogFixture(t, "echo PRIVATE")
	db := labelled(map[string]string{managedLabel: "true", "devkit.preview": "demo-main", "com.docker.compose.service": "db"})
	db.ID = strings.Repeat("c", 64)
	share := shareContainer("demo-main", "demo.test", "tunnel", "dns", time.Now())
	swap(t, &hostContainers, func(context.Context) ([]container, error) { return []container{db, share, *web}, nil })
	for _, tc := range []struct {
		name, repo, mode, webMode string
		want                      int
	}{
		{"live", "/repo/.git", "live", "live", 200},
		{"review", "/repo/.git", "review", "review", 200},
		{"different repository", "/other/.git", "live", "live", 400},
		{"no repository", "", "live", "live", 400},
		{"mixed modes", "/repo/.git", "live", "review", 400},
		{"unknown mode", "/repo/.git", "other", "other", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db.Config.Labels["devkit.repository"] = tc.repo
			db.Config.Labels["devkit.mode"] = tc.mode
			web.Config.Labels["devkit.mode"] = tc.webMode
			for _, path := range []string{"/api/container?preview=demo-main", "/api/logs?preview=demo-main&service=db", "/api/logs?preview=demo-main&follow=1&service=web"} {
				req := httptest.NewRequest("GET", path, nil)
				req.AddCookie(cookie)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != tc.want || (tc.want != 200 && strings.Contains(rec.Body.String(), "PRIVATE")) {
					t.Errorf("%s status %d, want %d", path, rec.Code, tc.want)
				}
			}
		})
	}
}
