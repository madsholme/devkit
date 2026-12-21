package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/steenfeldt/devkit/web"
)

type asset struct {
	body  []byte
	kind  string
	cache string
}

func loadAssets() (map[string]asset, error) {
	assets := map[string]asset{}
	for path, file := range map[string]struct{ name, kind, cache string }{
		"/":                     {"dist/index.html", "text/html; charset=utf-8", "no-store"},
		"/logo.svg":             {"logo.svg", "image/svg+xml", "max-age=3600"},
		"/favicon.ico":          {"favicon.ico", "image/x-icon", "max-age=3600"},
		"/apple-touch-icon.png": {"apple-touch-icon.png", "image/png", "max-age=3600"},
	} {
		body, err := web.Files.ReadFile(file.name)
		if err != nil {
			return nil, err
		}
		// Browsers keep favicons in their own cache and may skip no-store responses.
		assets[path] = asset{body, file.kind, file.cache}
	}
	// Only compiled assets embedded at build time are published. Never serve source,
	// package files or arbitrary filesystem paths; unknown URLs remain 404s.
	err := fs.WalkDir(web.Files, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if _, known := assets["/"+strings.TrimPrefix(name, "dist/")]; known || name == "dist/index.html" {
			return nil
		}
		kind := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".woff2": "font/woff2", ".svg": "image/svg+xml"}[path.Ext(name)]
		if kind == "" {
			return fmt.Errorf("unsupported dashboard asset: %s", name)
		}
		body, err := web.Files.ReadFile(name)
		if err != nil {
			return err
		}
		assets["/"+strings.TrimPrefix(name, "dist/")] = asset{body, kind, "public, max-age=31536000, immutable"}
		return nil
	})
	return assets, err
}

func send(w http.ResponseWriter, code int, body []byte, kind, cache string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", cache)
	w.WriteHeader(code)
	w.Write(body)
}

func sendJSON(w http.ResponseWriter, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		send(w, http.StatusInternalServerError, []byte(err.Error()), "text/plain; charset=utf-8", "no-store")
		return
	}
	send(w, http.StatusOK, body, "application/json", "no-store")
}

// optional returns a query parameter, or nil when it is absent (an empty value is kept).
func optional(values map[string][]string, key string) *string {
	if v, ok := values[key]; ok && len(v) > 0 {
		return &v[0]
	}
	return nil
}

func newHandler() (http.Handler, error) {
	return newHandlerWithActions(newActionHandler())
}

func newHandlerWithActions(actions *actionHandler) (http.Handler, error) {
	assets, err := loadAssets()
	if err != nil {
		return nil, err
	}
	res := newResources()
	vms := newVMInventory()
	var inventory atomic.Pointer[dashboardReads]
	inventory.Store(newDashboardReads())
	actions.jobs.after = func(p plannedAction) {
		inventory.Store(newDashboardReads())
		if p.target == "vm lifecycle" || (len(p.args) > 1 && p.args[0] == "project" && p.args[1] == "cleanup") {
			vms.invalidate()
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plain := "text/plain; charset=utf-8"
		if a, ok := assets[r.URL.Path]; ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			send(w, http.StatusOK, a.body, a.kind, a.cache)
			return
		}
		if r.URL.Path == "/api/secrets/v1" {
			secretsAPIHandler(w, r)
			return
		}
		if r.URL.Path == "/api/secrets" {
			secretsWebHandler(w, r)
			return
		}
		if actions.handles(r.URL.Path) {
			actions.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet {
			send(w, http.StatusNotFound, []byte("Not found"), "text/plain", "no-store")
			return
		}
		if (r.URL.Path == "/api/container" || r.URL.Path == "/api/logs") && !signedIn(r) {
			sendError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		query := r.URL.Query()
		ctx := r.Context()
		reads := inventory.Load()
		switch r.URL.Path {
		case "/api/documents", "/api/document", "/api/document-image":
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, dashboardReadLimit)
			defer cancel()
		case "/api/overview", "/api/projects", "/api/containers", "/api/vms":
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, dashboardReadLimit)
			defer cancel()
			if query.Get("fresh") == "1" {
				if r.URL.Path == "/api/vms" {
					vms.invalidate()
				} else {
					batch := query.Get("batch")
					if len(batch) > 64 {
						batch = ""
					}
					for batch == "" || reads.batch != batch {
						next := newDashboardReads()
						next.batch = strings.Clone(batch)
						if inventory.CompareAndSwap(reads, next) {
							reads = next
							break
						}
						reads = inventory.Load()
					}
				}
			}
		}
		var err error
		switch r.URL.Path {
		case "/api/containers":
			var data containersData
			if data, err = reads.containers(ctx); err == nil {
				sendJSON(w, data)
			}
		case "/api/documents":
			var data documentList
			if data, err = listDocumentsWith(ctx, query.Get("worktree"), knownGitCheckoutContext); err == nil {
				sendJSON(w, data)
			}
		case "/api/document-image":
			err = serveDocumentImage(w, r.WithContext(ctx))
		case "/api/document":
			var data documentData
			if data, err = readDocumentWith(ctx, query.Get("worktree"), query.Get("path"), knownGitCheckoutContext); err == nil {
				sendJSON(w, data)
			}
		case "/api/projects":
			var data projectsData
			if data, err = reads.projects(ctx); err == nil {
				sendJSON(w, data)
			}
		case "/api/vms":
			sendJSON(w, vms.snapshot(ctx))
		case "/api/overview":
			var data overviewData
			if data, err = reads.overview(ctx); err == nil {
				sendJSON(w, data)
			}
		case "/api/history":
			limit, _ := strconv.Atoi(query.Get("limit"))
			if limit < 1 || limit > 1000 {
				limit = 300
			}
			var events []event
			if events, err = readHistory(query.Get("preview"), limit); err == nil {
				sendJSON(w, map[string]any{"events": dashboardHistory(events)})
			}
		case "/api/resources":
			sendJSON(w, res.snapshot(query.Get("full") == "1"))
		case "/api/container", "/api/logs":
			var c container
			if c, err = dashboardContainer(r.Context(), query); err != nil {
				break
			}
			if r.URL.Path == "/api/container" {
				if !signedIn(r) {
					sendError(w, http.StatusUnauthorized, "Sign in first.")
					return
				}
				sendJSON(w, containerDetailsView(c))
			} else if query.Get("follow") == "1" {
				stream(w, r, c.ID)
			} else {
				sendLogSnapshot(w, r, c.ID)
			}
		default:
			send(w, http.StatusNotFound, []byte("Not found"), "text/plain", "no-store")
		}
		if err != nil {
			send(w, http.StatusBadRequest, []byte(err.Error()), plain, "no-store")
		}
	}), nil
}

// actionHandler serves signing in and out, and the actions a signed-in browser may start.
type actionHandler struct {
	limiter *loginLimiter
	jobs    *jobs
}

func newActionHandler() *actionHandler {
	return &actionHandler{&loginLimiter{failures: map[string][]time.Time{}}, &jobs{list: map[string]*job{}}}
}

func (h *actionHandler) handles(path string) bool {
	switch path {
	case "/api/session", "/api/login", "/api/logout", "/api/action", "/api/cleanup-plan", "/api/job", "/api/pair":
		return true
	}
	return false
}

func sendError(w http.ResponseWriter, code int, message string) {
	send(w, code, []byte(message), "text/plain; charset=utf-8", "no-store")
}

// session describes what the page may offer: whether a password is set, whether this browser is
// signed in, and the share options of this host.
func session(r *http.Request) map[string]any {
	result := map[string]any{"password_set": passwordHash() != "", "signed_in": signedIn(r), "share": nil, "pair": false}
	if cfg, err := loadHostConfig(); err == nil && cfg.Harness != nil && cfg.Harness.Name == t3Harness.Name && cfg.Harness.Host != "" {
		result["pair"] = true
	}
	if cfg, ok, err := loadShareConfig(); err == nil && ok {
		result["share"] = map[string]any{"domain": cfg.Domain, "prefix": *cfg.Prefix, "hosts": append([]string{}, cfg.Hosts...),
			"default_hours": cfg.DefaultHours, "max_hours": cfg.MaxHours}
	}
	return result
}

func (h *actionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/session" && r.Method == http.MethodGet {
		sendJSON(w, session(r))
		return
	}
	if r.URL.Path == "/api/job" && r.Method == http.MethodGet {
		if !signedIn(r) {
			sendError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		j := h.jobs.get(r.URL.Query().Get("id"))
		if j == nil {
			sendError(w, http.StatusNotFound, "No such job.")
			return
		}
		offset, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		output, next, done, ok, truncated := j.since(offset)
		sendJSON(w, map[string]any{"title": j.Title, "output": output, "next": next, "done": done, "ok": ok, "truncated": truncated})
		return
	}
	if r.Method != http.MethodPost {
		sendError(w, http.StatusMethodNotAllowed, "Use POST.")
		return
	}
	// Only the dashboard's own page may post; the session cookie is SameSite=Strict as well.
	if !sameOrigin(r) {
		sendError(w, http.StatusForbidden, "Cross-site request refused.")
		return
	}
	var body struct {
		Password string `json:"password"`
		actionRequest
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&body); err != nil && r.URL.Path != "/api/logout" {
		sendError(w, http.StatusBadRequest, "Send JSON.")
		return
	}
	switch r.URL.Path {
	case "/api/login":
		ip := clientIP(r)
		if h.limiter.blocked(ip, time.Now()) {
			sendError(w, http.StatusTooManyRequests, "Too many wrong passwords; try again in a few minutes.")
			return
		}
		hash := passwordHash()
		if hash == "" {
			sendError(w, http.StatusConflict, "No password is set; run devkit web password on the host.")
			return
		}
		if !checkPassword(body.Password, hash) {
			h.limiter.fail(ip, time.Now())
			time.Sleep(500 * time.Millisecond)
			sendError(w, http.StatusUnauthorized, "Wrong password.")
			return
		}
		h.limiter.reset(ip)
		secret, err := sessionSecret()
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		setSessionCookie(w, r, newSession(secret, hash, time.Now()), int(sessionLife.Seconds()))
		sendJSON(w, map[string]any{"signed_in": true})
	case "/api/logout":
		setSessionCookie(w, r, "", -1)
		sendJSON(w, map[string]any{"signed_in": false})
	case "/api/action", "/api/cleanup-plan":
		if !signedIn(r) {
			sendError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), dashboardReadLimit)
		defer cancel()
		if r.URL.Path == "/api/cleanup-plan" {
			p, err := dashboardCleanupPlan(ctx, body.actionRequest)
			switch {
			case ctx.Err() != nil:
				sendError(w, http.StatusRequestTimeout, "Cleanup discovery timed out.")
			case !signedIn(r):
				sendError(w, http.StatusUnauthorized, "Sign in first.")
			case err != nil:
				sendError(w, http.StatusBadRequest, err.Error())
			default:
				sendJSON(w, p)
			}
			return
		}
		plan, err := planActionContext(ctx, body.actionRequest)
		if ctx.Err() != nil {
			sendError(w, http.StatusRequestTimeout, "Action discovery timed out.")
			return
		}
		if err != nil {
			sendError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !signedIn(r) {
			sendError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		j, err := h.jobs.start(plan)
		if err != nil {
			sendError(w, http.StatusConflict, err.Error())
			return
		}
		fmt.Printf("devkit web: %s started %q\n", clientIP(r), j.Title)
		sendJSON(w, map[string]any{"id": j.ID, "title": j.Title})
	case "/api/pair":
		// Not a job: the pairing link is a secret, so it goes to this page only and is not kept.
		if !signedIn(r) {
			sendError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		out, err := runPair()
		if err != nil {
			sendError(w, http.StatusBadGateway, err.Error())
			return
		}
		fmt.Printf("devkit web: %s paired a device with T3 Code\n", clientIP(r))
		send(w, http.StatusOK, out, "application/json", "no-store")
	}
}

// runPair runs devkit pair --json as the dashboard; tests replace it.
var runPair = func() ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(self, "pair", "--json")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = withEnv(os.Environ(), map[string]string{"DEVKIT_BY": "dashboard"})
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(stderr.String()), "devkit: "))
		if message == "" {
			message = err.Error()
		}
		return nil, fail("%s", message)
	}
	return stdout.Bytes(), nil
}

// reapLoop removes expired shares every minute, sweeps leftover Cloudflare resources every ten
// and, unless the host config turns it off, prunes Docker once a day, starting an hour in.
func reapLoop() {
	for tick := 0; ; tick++ {
		removed, err := reapExpired(time.Now())
		for _, r := range removed {
			fmt.Printf("devkit web: unshared expired %s\n", r)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "devkit web: expiring shares: %v\n", err)
		}
		if tick%10 == 0 {
			scheduledSweep(os.Stdout, os.Stderr)
		}
		if tick%(24*60) == 60 && dailyPrune() {
			if err := prune(true); err != nil {
				failed("prune", "", err)
				fmt.Fprintf(os.Stderr, "devkit web: pruning Docker: %v\n", err)
			}
		}
		time.Sleep(time.Minute)
	}
}

// dailyPrune says whether the web service prunes Docker by itself; it reads the config each time
// so a change takes effect without a restart.
func dailyPrune() bool {
	cfg, err := loadHostConfig()
	return err == nil && *cfg.Prune.Daily
}

// serve runs the web overview. Bind to localhost; Traefik publishes it on the tailnet.
func serve(host string, port int) error {
	// What this process does by itself, such as expiring shares, shows as "auto" in the history.
	actor = "auto"
	actions := newActionHandler()
	handler, err := newHandlerWithActions(actions)
	if err != nil {
		return err
	}
	stopSecrets, err := startSecretSocket()
	if err != nil {
		return err
	}
	defer stopSecrets()
	stopMaintenance := startSecretsMaintenance()
	defer stopMaintenance()
	address := net.JoinHostPort(host, strconv.Itoa(port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	fmt.Printf("devkit web on http://%s\n", address)
	go reapLoop()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go actions.jobs.cleanup(ctx)
	return server.Serve(listener)
}
