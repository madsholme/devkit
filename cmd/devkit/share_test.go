package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCloudflare is an in-memory stand-in for the parts of the Cloudflare API devkit uses.
type fakeCloudflare struct {
	deny       map[string]bool
	truncate   string
	beforeRead func(string)
	mu         sync.Mutex
	calls      []string
	tunnels    map[string]tunnel
	routes     map[string]any
	records    map[string]dnsRecord
	next       int
	refuse     string // a path part the token may not use, e.g. "cfd_tunnel"
}

func newFakeCloudflare(t *testing.T) *fakeCloudflare {
	f := &fakeCloudflare{tunnels: map[string]tunnel{}, routes: map[string]any{}, records: map[string]dnsRecord{}}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	swap(t, &cloudflareAPI, server.URL)
	return f
}

func (f *fakeCloudflare) id(prefix string) string {
	f.next++
	return fmt.Sprintf("%s-%d", prefix, f.next)
}

func (f *fakeCloudflare) called(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeCloudflare) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if f.beforeRead != nil && r.Method == "GET" {
		f.beforeRead(r.URL.Path)
	}
	reply := func(result any) {
		response := map[string]any{"success": true, "errors": []any{}, "result": result}
		if r.URL.Query().Has("per_page") {
			n := 0
			switch list := result.(type) {
			case []tunnel:
				n = len(list)
			case []dnsRecord:
				n = len(list)
			}
			info := map[string]int{"count": n, "page": 1, "per_page": 1000, "total_count": n, "total_pages": 1}
			if f.truncate == r.URL.Path {
				info["total_count"]++
				info["total_pages"]++
			}
			response["result_info"] = info
		}
		json.NewEncoder(w).Encode(response)
	}
	var body map[string]any
	data, _ := io.ReadAll(r.Body)
	json.Unmarshal(data, &body)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case f.deny[r.Method+" "+r.URL.Path] || f.refuse != "" && slices.Contains(parts, f.refuse):
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 10000, "message": "Provider payload with secret-token"}}})
	case r.URL.Path == "/zones":
		reply([]map[string]string{{"id": "zone-1"}})
	case len(parts) == 3 && parts[2] == "cfd_tunnel" && r.Method == "POST":
		t := tunnel{ID: f.id("tun"), Name: body["name"].(string), Status: "inactive", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		f.tunnels[t.ID] = t
		reply(t)
	case len(parts) == 3 && parts[2] == "cfd_tunnel" && r.Method == "GET":
		list := []tunnel{}
		for _, t := range f.tunnels {
			if strings.HasPrefix(t.Name, r.URL.Query().Get("include_prefix")) {
				list = append(list, t)
			}
		}
		reply(list)
	case len(parts) == 4 && parts[2] == "cfd_tunnel" && r.Method == "GET":
		t := f.tunnels[parts[3]]
		t.Status = "healthy"
		reply(t)
	case len(parts) == 4 && parts[2] == "cfd_tunnel" && r.Method == "DELETE":
		delete(f.tunnels, parts[3])
		reply(map[string]any{})
	case len(parts) == 5 && parts[4] == "token":
		reply("token-for-" + parts[3])
	case len(parts) == 5 && parts[4] == "configurations":
		f.routes[parts[3]] = body["config"]
		reply(map[string]any{})
	case len(parts) == 5 && parts[4] == "connections":
		reply(map[string]any{})
	case len(parts) == 3 && parts[2] == "dns_records" && r.Method == "GET":
		list := []dnsRecord{}
		for _, rec := range f.records {
			q := r.URL.Query()
			if (q.Get("name") == "" || q.Get("name") == rec.Name) && (q.Get("comment.exact") == "" || q.Get("comment.exact") == rec.Comment) {
				list = append(list, rec)
			}
		}
		reply(list)
	case len(parts) == 3 && parts[2] == "dns_records" && r.Method == "POST":
		rec := dnsRecord{ID: f.id("dns"), Type: body["type"].(string), Name: body["name"].(string),
			Content: body["content"].(string), Comment: body["comment"].(string), CreatedOn: time.Now().UTC().Format(time.RFC3339)}
		f.records[rec.ID] = rec
		reply(rec)
	case len(parts) == 4 && parts[2] == "dns_records" && r.Method == "GET":
		reply(f.records[parts[3]])
	case len(parts) == 4 && parts[2] == "dns_records" && r.Method == "PUT":
		rec := f.records[parts[3]]
		rec.Content, rec.Comment = body["content"].(string), body["comment"].(string)
		f.records[rec.ID] = rec
		reply(rec)
	case len(parts) == 4 && parts[2] == "dns_records" && r.Method == "DELETE":
		delete(f.records, parts[3])
		reply(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 404, "message": "no route " + r.URL.Path}}})
	}
}

// shareHost writes a host config for sharing under share.test and stubs this machine's name.
func shareHost(t *testing.T) {
	t.Setenv("DEVKIT_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("DEVKIT_CONFIG_DIR", dir)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"share": {"domain": "share.test",
		"account_id": "acct", "hosts": ["sso-1"], "default_hours": 8, "max_hours": 24}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "cloudflare-token"), []byte("secret-token\n"), 0o600)
	swap(t, &machine, func() string { return "m5" })
	swap(t, &tunnelWait, time.Duration(0))
	swap[io.Writer](t, &stdout, &bytes.Buffer{})
}

func runningWeb(preview string) container {
	c := labelled(map[string]string{"devkit.managed": "true", "devkit.preview": preview, "devkit.mode": "live",
		"devkit.project": "demo", "devkit.repository": "/repo/.git", "devkit.worktree": "/repo", "traefik.enable": "true",
		"traefik.http.services." + preview + ".loadbalancer.server.port": "8000", "com.docker.compose.service": "web"})
	c.ID, c.Name = preview+"-web-id", "/"+preview+"-web-1"
	c.State.Running, c.State.Status = true, "running"
	return c
}

func shareContainer(preview, host, tunnelID, dnsID string, expires time.Time) container {
	c := labelled(map[string]string{"devkit.managed": "true", "devkit.preview": preview, "devkit.service": "share",
		"devkit.repository": "/repo/.git", "devkit.share.host": host, "devkit.share.url": "https://" + host,
		"devkit.share.tunnel": tunnelID, "devkit.share.dns": dnsID, "devkit.share.fixed": "false",
		"devkit.share.expires": expires.UTC().Format(time.RFC3339)})
	c.ID, c.Name = preview+"-share-id", "/"+preview+"-share"
	c.State.Running, c.State.Status = true, "running"
	return c
}

type recorded struct {
	started   [][]string
	tokens    []string
	removed   []string
	publicURL []string
}

// stubDocker records what share does to containers and to the preview's public URL.
func stubDocker(t *testing.T, rec *recorded, fail error) {
	swap(t, &startCloudflared, func(cfg shareConfig, web container, s share, token string) (string, error) {
		rec.started = append(rec.started, shareLabels(web, s))
		rec.tokens = append(rec.tokens, token)
		return "new-share-container-id", fail
	})
	swap(t, &removeContainer, func(id string) error {
		rec.removed = append(rec.removed, id)
		return nil
	})
	swap(t, &setPublicURL, func(common, preview, url string, apply bool) error {
		rec.publicURL = append(rec.publicURL, fmt.Sprintf("%s %s %s %v", common, preview, url, apply))
		return nil
	})
}

func hasLabel(args []string, label string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--label" && args[i+1] == label {
			return true
		}
	}
	return false
}

func multiPortWeb(t *testing.T) container {
	t.Helper()
	web := runningWeb("demo-main")
	cfg := projectConfig{WebPort: 8000, Routes: []route{{Service: "web", Paths: []string{"/metrics"}, Port: 9000}}}
	env := []string{"DEVKIT_PREVIEW=demo-main", "DEVKIT_HOST=demo-main.dev.test"}
	labels := web.Config.Labels
	labels["devkit.url"] = "https://demo-main.dev.test"
	model, err := decorateCompose(map[string]any{"services": map[string]any{"web": map[string]any{}}}, cfg, "live", env, labels)
	if err != nil {
		t.Fatal(err)
	}
	web.Config.Labels = savedWebLabels(model)
	return web
}

func TestShareRequiresUniquePrimaryRoute(t *testing.T) {
	const primary = "traefik.http.services.demo-main.loadbalancer.server.port"
	const router = "traefik.http.routers.demo-main."
	for _, variant := range []string{"missing port", "invalid port", "wrong router", "missing router", "duplicate web", "duplicate router", "duplicate service", "ambiguous legacy"} {
		t.Run(variant, func(t *testing.T) {
			web := multiPortWeb(t)
			other := labelled(map[string]string{"devkit.preview": "demo-main"})
			other.ID = "other-id"
			switch variant {
			case "missing port":
				delete(web.Config.Labels, primary)
			case "invalid port":
				web.Config.Labels[primary] = "65536"
			case "wrong router":
				web.Config.Labels[router+"service"] = "demo-main-web-9000"
			case "missing router":
				delete(web.Config.Labels, router+"service")
			case "duplicate web":
				other.Config.Labels["devkit.web"] = "true"
			case "duplicate router":
				other.Config.Labels[router+"rule"] = "Host(`demo-main.dev.test`)"
			case "duplicate service":
				other.Config.Labels[primary] = "8001"
			case "ambiguous legacy":
				web = runningWeb("demo-main")
				web.Config.Labels["traefik.http.services.extra.loadbalancer.server.port"] = "9000"
			}
			swap(t, &dockerContainers, withContainers(web, other))
			if _, service, err := shareTarget("demo-main"); err == nil {
				t.Fatalf("accepted uncertain share target %q", service)
			}
		})
	}
}

func TestShareAndInventoryAgreeOnPrimaryPort(t *testing.T) {
	for _, web := range []container{runningWeb("demo-main"), multiPortWeb(t)} {
		swap(t, &dockerContainers, withContainers(web))
		_, target, err := shareTarget("demo-main")
		if err != nil || target != "http://demo-main-web-1:8000" {
			t.Fatalf("unexpected share target %q: %v", target, err)
		}
		ports := containerPorts(web)
		if len(ports) != 1 || ports[0].Port != 8000 || !ports[0].Routed {
			t.Fatalf("unexpected routed ports %v", ports)
		}
	}
}

func TestShareCreatesTunnelDNSAndConnector(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	swap(t, &dockerContainers, withContainers(multiPortWeb(t)))
	if err := sharePreview("demo-main", "", 2); err != nil {
		t.Fatal(err)
	}
	if len(cf.tunnels) != 1 || len(cf.records) != 1 {
		t.Fatalf("tunnels %v records %v", cf.tunnels, cf.records)
	}
	var tun tunnel
	for _, v := range cf.tunnels {
		tun = v
	}
	path := filepath.Join(stateDir(), "shares", "owner.json")
	data, err := readPrivate(path, 4096)
	var owner shareOwner
	if err != nil || json.Unmarshal(data, &owner) != nil || len(owner.ID) != 32 || strings.Trim(owner.ID, "0123456789abcdef") != "" || owner.Machine != "m5" || owner.Account != "acct" || owner.Zone != "zone-1" {
		t.Fatal("bad private share owner", owner, err)
	}
	if tun.Name != "devkit-m5-"+owner.ID+"-demo-main" {
		t.Errorf("tunnel name %q", tun.Name)
	}
	route, _ := json.Marshal(cf.routes[tun.ID])
	if !strings.Contains(string(route), `"hostname":"preview-demo-main.share.test","service":"http://demo-main-web-1:8000"`) ||
		!strings.Contains(string(route), "http_status:404") {
		t.Errorf("route %s", route)
	}
	for _, r := range cf.records {
		if r.Name != "preview-demo-main.share.test" || r.Content != tun.ID+".cfargotunnel.com" || r.Comment != "devkit share m5 "+owner.ID {
			t.Errorf("dns record %+v", r)
		}
	}
	if len(rec.tokens) != 1 || rec.tokens[0] != "token-for-"+tun.ID {
		t.Errorf("connector token %v", rec.tokens)
	}
	labels := rec.started[0]
	for _, want := range []string{"devkit.preview=demo-main", "devkit.service=share", "devkit.share.owner=" + owner.ID, "devkit.share.tunnel=" + tun.ID,
		"devkit.share.url=https://preview-demo-main.share.test", "devkit.repository=/repo/.git"} {
		if !hasLabel(labels, want) {
			t.Errorf("missing label %s in %v", want, labels)
		}
	}
	if len(rec.publicURL) != 1 || rec.publicURL[0] != "/repo/.git demo-main https://preview-demo-main.share.test true" {
		t.Errorf("public URL %v", rec.publicURL)
	}
}

func TestShareAcceptsCustomDNSLabelAndBoundsHours(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main")))
	if err := sharePreview("demo-main", "other.example", 2); err == nil {
		t.Error("accepted a multi-label host")
	}
	if err := sharePreview("demo-main", "", 25); err == nil {
		t.Error("accepted more than max_hours")
	}
	if len(cf.tunnels) != 0 {
		t.Errorf("tunnels created: %v", cf.tunnels)
	}
	if err := sharePreview("demo-main", "team-demo", 0); err != nil {
		t.Fatal(err)
	}
	for _, r := range cf.records {
		if r.Name != "team-demo.share.test" {
			t.Errorf("fixed host record %q", r.Name)
		}
	}
	if !hasLabel(rec.started[0], "devkit.share.fixed=true") {
		t.Errorf("fixed label missing: %v", rec.started[0])
	}
}

func TestShareRefusesAForeignDNSRecord(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	cf.records["x"] = dnsRecord{ID: "x", Type: "A", Name: "preview-demo-main.share.test", Content: "192.0.2.1"}
	var rec recorded
	stubDocker(t, &rec, nil)
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main")))
	if err := sharePreview("demo-main", "", 2); err == nil || !strings.Contains(err.Error(), "did not create") {
		t.Errorf("expected refusal, got %v", err)
	}
	if len(cf.tunnels) != 0 || len(cf.records) != 1 {
		t.Errorf("changed Cloudflare: %v %v", cf.tunnels, cf.records)
	}
}

func TestShareReusesOnlyVerifiedLeftoverRecord(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	seedShareOwner(t)
	cf.records["old"] = dnsRecord{ID: "old", Type: "CNAME", Name: "sso-1.share.test", Content: "gone.cfargotunnel.com", Comment: testComment}
	var rec recorded
	stubDocker(t, &rec, nil)
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main")))
	if err := sharePreview("demo-main", "sso-1", 2); err == nil || cf.called("POST")+cf.called("PUT") > 0 {
		t.Fatal("unverified target reused", err, cf.calls)
	}
	cf.tunnels["gone"] = tunnel{ID: "gone", Name: testTunnelPrefix + "demo-main"}
	if err := sharePreview("demo-main", "sso-1", 2); err != nil {
		t.Fatal(err)
	}
	if len(cf.records) != 1 || cf.records["old"].Content == "gone.cfargotunnel.com" {
		t.Errorf("record not repointed: %v", cf.records)
	}
}

func TestShareRollsBackWhenTheConnectorFails(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, errors.New("docker run failed"))
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main")))
	if err := sharePreview("demo-main", "", 2); err == nil {
		t.Fatal("expected failure")
	}
	if len(cf.tunnels) != 0 || len(cf.records) != 0 {
		t.Errorf("left behind: tunnels %v records %v", cf.tunnels, cf.records)
	}
	if len(rec.publicURL) != 2 || !strings.HasSuffix(rec.publicURL[1], "demo-main  true") {
		t.Errorf("public URL not reverted: %v", rec.publicURL)
	}
}

func TestShareRefusesAStoppedPreviewAndAHostInUse(t *testing.T) {
	shareHost(t)
	newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	stopped := runningWeb("demo-main")
	stopped.State.Running = false
	swap(t, &dockerContainers, withContainers(stopped))
	if err := sharePreview("demo-main", "", 2); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("stopped preview: %v", err)
	}
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main"), runningWeb("demo-other"),
		shareContainer("demo-other", "sso-1.share.test", "tun-x", "dns-x", time.Now().Add(time.Hour))))
	if err := sharePreview("demo-main", "sso-1", 2); err == nil || !strings.Contains(err.Error(), "demo-other") {
		t.Errorf("host in use: %v", err)
	}
}

func TestSharingAgainExtendsWithoutANewTunnel(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	seedShareOwner(t)
	swap(t, &machine, func() string { return "renamed" })
	cf.tunnels["tun-1"] = tunnel{ID: "tun-1", Name: testTunnelPrefix + "demo-main"}
	cf.records["dns-1"] = dnsRecord{ID: "dns-1", Name: "preview-demo-main.share.test", Type: "CNAME", Content: "tun-1.cfargotunnel.com", Comment: testComment}
	c := shareContainer("demo-main", "preview-demo-main.share.test", "tun-1", "dns-1", time.Now().Add(time.Hour))
	c.Config.Labels["devkit.share.owner"] = testShareID
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main"), c))
	if err := sharePreview("demo-main", "", 5); err != nil {
		t.Fatal(err)
	}
	if cf.called("POST") != 0 {
		t.Errorf("created Cloudflare resources: %v", cf.calls)
	}
	if len(rec.removed) != 1 || rec.removed[0] != "demo-main-share-id" || len(rec.started) != 1 {
		t.Errorf("connector not replaced: removed %v started %d", rec.removed, len(rec.started))
	}
	if !hasLabel(rec.started[0], "devkit.share.tunnel=tun-1") || rec.tokens[0] != "token-for-tun-1" {
		t.Errorf("extended share lost its tunnel: %v", rec.started[0])
	}
	if err := sharePreview("demo-main", "sso-1", 5); err == nil {
		t.Error("switched host without unsharing")
	}
}

func TestReapRemovesOnlyExpiredShares(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	cf.tunnels["tun-old"] = tunnel{ID: "tun-old", Name: "devkit-m5-demo-old"}
	cf.tunnels["tun-new"] = tunnel{ID: "tun-new", Name: "devkit-m5-demo-new"}
	cf.records["dns-old"] = dnsRecord{ID: "dns-old", Name: "demo-old.share.test", Type: "CNAME", Content: "tun-old.cfargotunnel.com", Comment: "devkit share m5"}
	cf.records["dns-new"] = dnsRecord{ID: "dns-new"}
	var rec recorded
	stubDocker(t, &rec, nil)
	now := time.Now()
	swap(t, &dockerContainers, withContainers(
		shareContainer("demo-old", "demo-old.share.test", "tun-old", "dns-old", now.Add(-time.Minute)),
		shareContainer("demo-new", "demo-new.share.test", "tun-new", "dns-new", now.Add(time.Hour))))
	removed, err := reapExpired(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "https://demo-old.share.test" {
		t.Errorf("removed %v", removed)
	}
	if _, ok := cf.tunnels["tun-old"]; ok || cf.tunnels["tun-new"].ID == "" {
		t.Errorf("tunnels %v", cf.tunnels)
	}
	if _, ok := cf.records["dns-old"]; ok || cf.records["dns-new"].ID == "" {
		t.Errorf("records %v", cf.records)
	}
	if len(rec.removed) != 1 || rec.removed[0] != "demo-old-share-id" {
		t.Errorf("containers removed %v", rec.removed)
	}
	if len(rec.publicURL) != 1 || rec.publicURL[0] != "/repo/.git demo-old  true" {
		t.Errorf("public URL %v", rec.publicURL)
	}
}

func TestSweepDeletesOnlyOldLeftoversOfThisMachine(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	young := time.Now().UTC().Format(time.RFC3339)
	seedShareOwner(t)
	cf.tunnels = map[string]tunnel{
		"live":   {ID: "live", Name: testTunnelPrefix + "demo-live", CreatedAt: old},
		"orphan": {ID: "orphan", Name: testTunnelPrefix + "demo-crashed", CreatedAt: old},
		"young":  {ID: "young", Name: testTunnelPrefix + "demo-starting", CreatedAt: young},
		"other":  {ID: "other", Name: "devkit-other-box-demo", CreatedAt: old},
	}
	cf.records = map[string]dnsRecord{
		"r-live":   {ID: "r-live", Type: "CNAME", Name: "demo-live.share.test", Content: "live.cfargotunnel.com", Comment: testComment, CreatedOn: old},
		"r-orphan": {ID: "r-orphan", Type: "CNAME", Name: "demo-crashed.share.test", Content: "orphan.cfargotunnel.com", Comment: testComment, CreatedOn: old},
		"r-other":  {ID: "r-other", Type: "CNAME", Content: "gone.cfargotunnel.com", Comment: "devkit share other-box", CreatedOn: old},
		"r-mine":   {ID: "r-mine", Type: "A", Content: "192.0.2.1", CreatedOn: old},
	}
	swap(t, &dockerContainers, withContainers(shareContainer("demo-live", "demo-live.share.test", "live", "r-live", time.Now().Add(time.Hour))))
	cfg, _, err := loadShareConfig()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sweepOrphans(cfg, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"live", "young", "other"} {
		if _, ok := cf.tunnels[id]; !ok {
			t.Errorf("tunnel %s was deleted", id)
		}
	}
	if _, ok := cf.tunnels["orphan"]; ok {
		t.Error("orphan tunnel kept")
	}
	for _, id := range []string{"r-live", "r-other", "r-mine"} {
		if _, ok := cf.records[id]; !ok {
			t.Errorf("record %s was deleted", id)
		}
	}
	if _, ok := cf.records["r-orphan"]; ok {
		t.Error("orphan record kept")
	}
}

func TestSetPublicURLChangesWebAndOptedInServices(t *testing.T) {
	common := t.TempDir()
	path := filepath.Join(runDir(common, "demo-main"), "compose.json")
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(`{"services": {
		"web": {"labels": {"traefik.enable": "true", "devkit.url": "https://demo-main.share.test", "traefik.http.routers.demo-main.service": "demo-main"}, "environment": {"DOMAIN": "https://demo-main.dev"}},
		"api": {"labels": {"devkit.share.public-url": "true"}},
		"db": {"labels": {"traefik.enable": "false"}}}}`), 0o600)
	ups := 0
	swap(t, &composeRun, func(string, ...string) error { ups++; return nil })
	if err := setPublicURL(common, "demo-main", "https://p1.share.test", true); err != nil {
		t.Fatal(err)
	}
	project, _ := readCompose(path)
	services := object(project, "services")
	const rule = "traefik.http.routers.devkit_share_demo-main.rule"
	if got := object(object(services, "web"), "labels")[rule]; got != "Host(`p1.share.test`)" {
		t.Fatalf("missing LAN route: %v", got)
	}
	if env := object(object(services, "web"), "environment"); env["DEVKIT_PUBLIC_URL"] != "https://p1.share.test" || env["DEVBOX_PUBLIC_URL"] != env["DEVKIT_PUBLIC_URL"] || env["DOMAIN"] != "https://demo-main.dev" {
		t.Errorf("web environment %v", env)
	}
	if env := object(object(services, "api"), "environment"); env["DEVKIT_PUBLIC_URL"] != "https://p1.share.test" {
		t.Fatalf("missing API share URL: %v", env)
	}
	if _, has := object(services, "db")["environment"]; has {
		t.Error("db got an environment")
	}
	if ups != 1 {
		t.Errorf("up ran %d times", ups)
	}
	setPublicURL(common, "demo-main", "", false)
	project, _ = readCompose(path)
	if _, has := object(object(object(project, "services"), "api"), "environment")["DEVKIT_PUBLIC_URL"]; has {
		t.Fatal("API retained expired share URL")
	}
	if _, found := object(object(object(project, "services"), "web"), "labels")[rule]; found {
		t.Fatal("retained LAN route")
	}
	env := object(object(object(project, "services"), "web"), "environment")
	if _, has := env["DEVKIT_PUBLIC_URL"]; has || env["DEVBOX_PUBLIC_URL"] != nil || ups != 1 {
		t.Errorf("not removed, or restarted (%d)", ups)
	}
}

func TestShareConfigNeedsAPrivateToken(t *testing.T) {
	shareHost(t)
	os.Chmod(filepath.Join(os.Getenv("DEVKIT_CONFIG_DIR"), "cloudflare-token"), 0o644)
	if _, _, err := loadShareConfig(); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("readable token accepted: %v", err)
	}
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	if _, ok, err := loadShareConfig(); ok || err != nil {
		t.Errorf("missing config: ok=%v err=%v", ok, err)
	}
	if _, err := requireShareConfig(); err == nil || !strings.Contains(err.Error(), "account_id") {
		t.Errorf("missing config should explain the setup: %v", err)
	}
}

func TestOverviewShowsTheShare(t *testing.T) {
	web := runningWeb("demo-main")
	web.Config.Labels["devkit.branch"], web.Config.Labels["devkit.commit"] = "main", "abc123"
	// Docker lists the newest container first, so the share comes before the web container.
	swap(t, &hostContainers, withDashboardContainers(
		shareContainer("demo-main", "demo-main.share.test", "tun-1", "dns-1", time.Now().Add(time.Hour)), web))
	swap(t, &hostFactsFn, func(context.Context, []container) (any, error) { return map[string]any{}, nil })
	data, err := newDashboardReads().overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := data.Previews[0]
	if p.Share == nil || p.Share.URL != "https://demo-main.share.test" || p.Status != "running" {
		t.Errorf("share %+v status %q", p.Share, p.Status)
	}
	if p.Branch != "main" || p.Commit != "abc123" {
		t.Errorf("preview fields came from the share container: %q %q", p.Branch, p.Commit)
	}
	names := []string{}
	for _, s := range p.Services {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "web,share" {
		t.Errorf("services %v", names)
	}
}

func TestShareArgumentsInAnyOrder(t *testing.T) {
	positional, values, err := splitArgs([]string{"--hours", "4", "demo-main", "--host=sso-1"},
		map[string]bool{"--host": true, "--hours": true}, nil)
	if err != nil || strings.Join(positional, ",") != "demo-main" || values["--hours"] != "4" || values["--host"] != "sso-1" {
		t.Errorf("parsed %v %v %v", positional, values, err)
	}
	if _, _, err := splitArgs([]string{"--hosts", "x"}, map[string]bool{"--host": true}, nil); err == nil {
		t.Error("accepted an unknown option")
	}
}

func TestShareNamesFitADNSLabel(t *testing.T) {
	if got := shareName("preview-", "qrbase-v2"); got != "preview-qrbase-v2" {
		t.Errorf("shareName = %q", got)
	}
	if got := shareName("", "qrbase-v2"); got != "qrbase-v2" {
		t.Errorf("no prefix = %q", got)
	}
	long := strings.Repeat("a", 40) + "-" + strings.Repeat("b", 17)
	a, b := shareName("preview-", long), shareName("preview-", long+"x")
	if len(a) > 63 || len(b) > 63 || a == b || !domainLabel.MatchString(a) {
		t.Errorf("long names %q %q", a, b)
	}
}

func TestDoctorChecksSharesWithoutChangingThem(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	seedShareOwner(t)
	cf.tunnels = map[string]tunnel{
		"up":     {ID: "up", Name: "devkit-m5-demo-up", Status: "healthy", CreatedAt: old},
		"down":   {ID: "down", Name: "devkit-m5-demo-down", Status: "down", CreatedAt: old},
		"orphan": {ID: "orphan", Name: testTunnelPrefix + "demo-crashed", Status: "inactive", CreatedAt: old},
	}
	cf.records = map[string]dnsRecord{
		"r-orphan": {ID: "r-orphan", Type: "CNAME", Name: "preview-crashed.share.test", Content: "orphan.cfargotunnel.com", Comment: testComment, CreatedOn: old},
	}
	exited := shareContainer("demo-exited", "demo-exited.share.test", "up", "", time.Now().Add(time.Hour))
	exited.State.Running, exited.State.Status = false, "exited"
	swap(t, &dockerContainers, withContainers(
		shareContainer("demo-up", "demo-up.share.test", "up", "", time.Now().Add(time.Hour)),
		shareContainer("demo-down", "demo-down.share.test", "down", "", time.Now().Add(time.Hour)),
		shareContainer("demo-late", "demo-late.share.test", "up", "", time.Now().Add(-time.Minute)),
		exited))
	var details []string
	for _, c := range shareChecks() {
		details = append(details, c.Status+" "+c.Detail)
	}
	report := strings.Join(details, "\n")
	for _, want := range []string{
		"fail https://demo-down.share.test: Cloudflare reports its tunnel down",
		"fail https://demo-exited.share.test: cloudflared is exited",
		"warn https://demo-late.share.test expired at",
		"warn leftovers of this machine in Cloudflare (tunnel " + testTunnelPrefix + "demo-crashed, DNS record preview-crashed.share.test)",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in\n%s", want, report)
		}
	}
	if strings.Contains(report, "demo-up.share.test") || cf.called("DELETE") > 0 || cf.called("POST") > 0 {
		t.Errorf("a healthy share was reported, or doctor changed something:\n%s\n%v", report, cf.calls)
	}

	swap(t, &dockerContainers, withContainers(shareContainer("demo-up", "demo-up.share.test", "up", "", time.Now().Add(time.Hour))))
	delete(cf.tunnels, "orphan")
	delete(cf.tunnels, "down")
	delete(cf.records, "r-orphan")
	if checks := shareChecks(); len(checks) != 1 || checks[0].Status != "ok" || !strings.Contains(checks[0].Detail, "1 active") {
		t.Errorf("all well: %+v", checks)
	}
	cf.refuse = "cfd_tunnel"
	if checks := shareChecks(); len(checks) != 1 || checks[0].Status != "fail" || !strings.Contains(checks[0].Detail, "Cloudflare Tunnel") {
		t.Errorf("no tunnel access: %+v", checks)
	}
	cf.refuse = "dns_records"
	if checks := shareChecks(); len(checks) != 1 || checks[0].Status != "fail" || !strings.Contains(checks[0].Detail, "DNS") {
		t.Errorf("no DNS access: %+v", checks)
	}
}

func TestLANShareRoute(t *testing.T) {
	labels := map[string]any{"devkit.url": "https://demo-main.dev.test", "traefik.http.routers.demo-main.service": "demo-main"}
	const prefix = "traefik.http.routers.devkit_share_demo-main."
	for _, tc := range []struct{ url, rule string }{
		{"https://p1.dev.test", "Host(`p1.dev.test`)"},
		{"https://p2.dev.test", "Host(`p2.dev.test`)"},
		{"", ""},
		{"https://p1.public.test", ""},
		{"https://demo-main.dev.test", ""},
	} {
		setLANShareRoute(labels, "demo-main", tc.url)
		if tc.rule != "" {
			if labels[prefix+"rule"] != tc.rule || labels[prefix+"service"] != "demo-main" || labels[prefix+"tls"] != "true" || labels[prefix+"priority"] != "1" {
				t.Fatal(labels)
			}
		} else if len(labels) != 2 {
			t.Fatalf("stale alias for %q: %v", tc.url, labels)
		}
		if setLANShareRoute(labels, "demo-main", tc.url) {
			t.Fatalf("repeated update changed %q", tc.url)
		}
	}
}

const testShareID = "0123456789abcdef0123456789abcdef"
const testTunnelPrefix = "devkit-m5-" + testShareID + "-"
const testComment = "devkit share m5 " + testShareID

func seedShareOwner(t *testing.T) string {
	t.Helper()
	path := filepath.Join(stateDir(), "shares", "owner.json")
	if err := writePrivate(path, []byte(`{"id":"`+testShareID+`","machine":"m5","account":"acct","zone":"zone-1"}`)); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShareOwnerIsolation(t *testing.T) {
	t.Run("hostname overlap and identical slugs", func(t *testing.T) {
		shareHost(t)
		cf := newFakeCloudflare(t)
		seedShareOwner(t)
		old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		for id, name := range map[string]string{
			"neighbor":  "devkit-m5-pro-demo-main",
			"foreign":   "devkit-m5-" + strings.Repeat("a", 32) + "-demo-main",
			"legacy":    "devkit-m5-demo-main",
			"malformed": testTunnelPrefix + "invalid.preview",
		} {
			cf.tunnels[id] = tunnel{ID: id, Name: name, Status: "healthy", CreatedAt: old}
		}
		cf.records["legacy"] = dnsRecord{ID: "legacy", Name: "demo-main.share.test", Type: "CNAME", Content: "legacy.cfargotunnel.com", Comment: "devkit share m5", CreatedOn: old}
		swap(t, &dockerContainers, withContainers())
		cfg, err := requireShareConfig()
		if err != nil {
			t.Fatal(err)
		}
		removed, err := sweepOrphans(cfg, 10*time.Minute)
		if len(removed) != 0 || cf.called("DELETE") != 0 || err == nil {
			t.Fatalf("unproven leftovers: %v, %v, %v", removed, err, cf.calls)
		}
	})
	t.Run("changed DNS target", func(t *testing.T) {
		shareHost(t)
		cf := newFakeCloudflare(t)
		seedShareOwner(t)
		cf.tunnels["tun"] = tunnel{ID: "tun", Name: testTunnelPrefix + "demo-main"}
		cf.records["dns"] = dnsRecord{ID: "dns", Name: "preview-demo-main.share.test", Type: "CNAME", Content: "foreign.cfargotunnel.com", Comment: testComment}
		var rec recorded
		stubDocker(t, &rec, nil)
		c := shareContainer("demo-main", "preview-demo-main.share.test", "tun", "dns", time.Now().Add(time.Hour))
		c.Config.Labels["devkit.share.owner"] = testShareID
		swap(t, &dockerContainers, withContainers(c, runningWeb("demo-main")))
		if err := sharePreview("demo-main", "", 2); err == nil || len(rec.removed) > 0 || len(rec.started) > 0 {
			t.Errorf("extended changed share: %v, %+v", err, rec)
		}
		if err := unsharePreview("demo-main"); err == nil || cf.called("DELETE") != 0 || len(rec.removed) != 1 || len(rec.publicURL) != 1 {
			t.Fatalf("unshare should be local only: %v, %+v, %v", err, rec, cf.calls)
		}
	})
}

func TestShareOwnerMissingOrInvalid(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt", "wrong account", "wrong zone", "public file", "legacy drift"} {
		t.Run(kind, func(t *testing.T) {
			shareHost(t)
			cf := newFakeCloudflare(t)
			var rec recorded
			stubDocker(t, &rec, nil)
			c := shareContainer("demo-main", "preview-demo-main.share.test", "tun", "dns", time.Now().Add(-time.Hour))
			c.Config.Labels["devkit.share.owner"] = testShareID
			cf.tunnels["tun"] = tunnel{ID: "tun", Name: testTunnelPrefix + "demo-main", CreatedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
			cf.records["dns"] = dnsRecord{ID: "dns", Name: "preview-demo-main.share.test", Type: "CNAME", Content: "tun.cfargotunnel.com", Comment: testComment}
			if kind == "legacy drift" {
				delete(c.Config.Labels, "devkit.share.owner")
				cf.tunnels["tun"] = tunnel{ID: "tun", Name: "devkit-m5-demo-main"}
				cf.records["dns"] = dnsRecord{ID: "dns", Name: "preview-demo-main.share.test", Type: "CNAME", Content: "other.cfargotunnel.com", Comment: "devkit share m5"}
			} else if kind != "missing" {
				path := seedShareOwner(t)
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				switch kind {
				case "wrong account":
					data = bytes.ReplaceAll(data, []byte("acct"), []byte("other"))
				case "wrong zone":
					data = bytes.ReplaceAll(data, []byte("zone-1"), []byte("zone-2"))
				case "corrupt":
					data = []byte("{")
				case "public file":
					if err := os.Chmod(path, 0644); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			swap(t, &dockerContainers, withContainers(c, runningWeb("demo-main")))
			shareChecks()
			if err := sharePreview("demo-main", "", 1); err == nil || len(rec.removed) > 0 || len(rec.started) > 0 {
				t.Fatal("extended unsafe share", err)
			}
			if removed, err := reapExpired(time.Now()); err == nil || len(removed) != 0 || len(rec.removed) != 1 || len(rec.publicURL) != 1 {
				t.Fatal("expected local expiry and remote warning", removed, err, rec)
			}
			swap(t, &dockerContainers, withContainers())
			cfg, err := requireShareConfig()
			if err != nil {
				t.Fatal(err)
			}
			sweepOrphans(cfg, 10*time.Minute)
			if cf.called("POST")+cf.called("PUT")+cf.called("DELETE") != 0 {
				t.Fatal("unexpected mutations", cf.calls)
			}
			if kind == "missing" || kind == "legacy drift" {
				if _, err := os.Lstat(filepath.Join(stateDir(), "shares", "owner.json")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("created share owner", err)
				}
			}
		})
	}
}

func TestShareLockSerializesCreationAndExtension(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	cfg, err := requireShareConfig()
	if err != nil {
		t.Fatal(err)
	}
	web, other := runningWeb("demo-main"), runningWeb("demo-other")
	swap(t, &dockerContainers, withContainers(web, other))
	var current share
	swap(t, &startCloudflared, func(_ shareConfig, _ container, s share, _ string) (string, error) {
		current = s
		// During replacement the old connector is gone but the new one is not visible yet.
		if removed, err := sweepOrphans(cfg, 0); err == nil || len(removed) > 0 {
			t.Fatal("overlapping sweep", removed, err)
		}
		if err := sharePreview("demo-other", "", 1); err == nil {
			t.Fatal("overlapping sharing allowed")
		}
		return "new", nil
	})
	if err := sharePreview("demo-main", "", 1); err != nil {
		t.Fatal(err)
	}
	first := current
	c := shareContainer(first.Preview, first.Host, first.Tunnel, first.DNS, first.Expires)
	c.Config.Labels["devkit.share.owner"] = first.Owner
	swap(t, &dockerContainers, withContainers(web, other, c))
	if err := sharePreview("demo-main", "", 2); err != nil {
		t.Fatal(err)
	}
	if first.Owner == "" || current.Owner != first.Owner || cf.called("DELETE") != 0 || len(cf.tunnels) != 1 {
		t.Fatal(first, current, cf.calls)
	}
	c.Config.Labels["devkit.share.expires"] = current.Expires.Format(time.RFC3339)
	if removed, err := reapExpired(current.Expires); err != nil || len(removed) != 1 || len(cf.tunnels)+len(cf.records) != 0 {
		t.Fatal(removed, err, cf.calls)
	}
}

func TestSweepRechecksConnectorsAndRecords(t *testing.T) {
	for _, kind := range []string{"connector", "DNS target", "tunnel name"} {
		t.Run(kind, func(t *testing.T) {
			shareHost(t)
			cf := newFakeCloudflare(t)
			seedShareOwner(t)
			old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
			cf.tunnels["tun"] = tunnel{ID: "tun", Name: testTunnelPrefix + "demo-main", CreatedAt: old}
			cf.records["dns"] = dnsRecord{ID: "dns", Name: "preview-demo-main.share.test", Type: "CNAME", Content: "tun.cfargotunnel.com", Comment: testComment, CreatedOn: old}
			calls := 0
			swap(t, &dockerContainers, func() ([]container, error) {
				calls++
				if calls > 1 && kind == "connector" {
					return []container{shareContainer("demo-main", "preview-demo-main.share.test", "tun", "dns", time.Now().Add(time.Hour))}, nil
				}
				return nil, nil
			})
			cf.beforeRead = func(path string) {
				if kind == "DNS target" && strings.HasSuffix(path, "/dns") {
					r := cf.records["dns"]
					r.Content = "foreign.cfargotunnel.com"
					cf.records["dns"] = r
				}
				if kind == "tunnel name" && strings.HasSuffix(path, "/tun") {
					r := cf.tunnels["tun"]
					r.Name = "devkit-m5-pro-demo-main"
					cf.tunnels["tun"] = r
				}
			}
			cfg, err := requireShareConfig()
			if err != nil {
				t.Fatal(err)
			}
			if removed, err := sweepOrphans(cfg, 10*time.Minute); err == nil || len(removed) > 0 || cf.called("DELETE") > 0 {
				t.Fatal(removed, err, cf.calls)
			}
		})
	}
}

func setupSweep(t *testing.T) (*fakeCloudflare, shareConfig) {
	t.Helper()
	shareHost(t)
	cf := newFakeCloudflare(t)
	seedShareOwner(t)
	swap(t, &dockerContainers, withContainers())
	cfg, err := requireShareConfig()
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for _, id := range []string{"dns-dependent", "tunnel-failed", "success"} {
		cf.tunnels[id] = tunnel{ID: id, Name: testTunnelPrefix + id, CreatedAt: old}
	}
	cf.records["blocked"] = dnsRecord{ID: "blocked", Name: "blocked.share.test", Content: "dns-dependent.cfargotunnel.com", Type: "CNAME", Comment: testComment, CreatedOn: old}
	cf.deny = map[string]bool{
		"DELETE /zones/zone-1/dns_records/blocked":                   true,
		"DELETE /accounts/acct/cfd_tunnel/tunnel-failed/connections": true,
	}
	return cf, cfg
}

func TestSweepPartialFailures(t *testing.T) {
	t.Run("independent failures and fresh retry", func(t *testing.T) {
		cf, cfg := setupSweep(t)
		removed, err := sweepOrphans(cfg, 10*time.Minute)
		if err == nil || !slices.Equal(removed, []string{"tunnel " + testTunnelPrefix + "success"}) || !strings.Contains(err.Error(), "blocked.share.test") || !strings.Contains(err.Error(), "tunnel-failed") || strings.Contains(err.Error(), "secret-token") {
			t.Fatal("incomplete or unsafe result", removed, err)
		}
		if cf.called("DELETE /accounts/acct/cfd_tunnel/dns-dependent") > 0 {
			t.Fatal("removed tunnel after failed DNS deletion")
		}
		cf.deny = nil
		removed, err = sweepOrphans(cfg, 10*time.Minute)
		if err != nil || len(removed) != 3 || len(cf.tunnels)+len(cf.records) != 0 || cf.called("DELETE /accounts/acct/cfd_tunnel/success") != 2 {
			t.Fatal(removed, err, cf.calls)
		}
		events, err := readHistory("", 0)
		if err != nil || len(events) != 4 {
			t.Fatal("duplicate sweep events", events, err)
		}
	})
	for _, path := range []string{"/accounts/acct/cfd_tunnel", "/zones/zone-1/dns_records"} {
		for _, failure := range []string{"truncated", "denied"} {
			t.Run(failure+path, func(t *testing.T) {
				cf, cfg := setupSweep(t)
				if failure == "truncated" {
					cf.truncate = path
				} else {
					cf.deny["GET "+path] = true
				}
				removed, err := sweepOrphans(cfg, 10*time.Minute)
				if err == nil || len(removed) > 0 || cf.called("DELETE") != 0 || strings.Contains(err.Error(), "secret-token") {
					t.Fatal(removed, err, cf.calls)
				}
			})
		}
	}
	t.Run("cli", func(t *testing.T) {
		setupSweep(t)
		_, err := dispatch([]string{"unshare", "--expired"})
		if err == nil || !strings.Contains(stdout.(*bytes.Buffer).String(), "removed leftover tunnel "+testTunnelPrefix+"success") {
			t.Fatal(stdout, err)
		}
		events, err := readHistory("", 0)
		if err != nil || len(events) != 2 || events[0].OK || !events[1].OK || strings.Contains(events[0].Detail, "secret-token") {
			t.Fatal(events, err)
		}
	})
}

func TestScheduledSweepReportsPartialFailuresAndContinues(t *testing.T) {
	cf, _ := setupSweep(t)
	swap(t, &actor, "auto")
	var out, diagnostics bytes.Buffer
	scheduledSweep(&out, &diagnostics)
	if !strings.Contains(out.String(), "removed leftover tunnel "+testTunnelPrefix+"success") || !strings.Contains(diagnostics.String(), "blocked.share.test") || strings.Contains(diagnostics.String(), "secret-token") {
		t.Fatal(out.String(), diagnostics.String())
	}
	cf.deny = nil
	diagnostics.Reset()
	scheduledSweep(&out, &diagnostics)
	events, err := readHistory("", 0)
	if err != nil || len(events) != 5 || diagnostics.Len() != 0 || len(cf.tunnels)+len(cf.records) != 0 {
		t.Fatal(events, err, diagnostics.String())
	}
	failures := 0
	for _, e := range events {
		if !e.OK {
			failures++
		}
		if e.By != "auto" || e.Action != "sweep" || strings.Contains(e.Detail, "secret-token") {
			t.Fatal(e)
		}
	}
	if failures != 1 {
		t.Fatal(events)
	}
}

func TestShareConcurrentFirstUse(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	swap(t, &dockerContainers, func() ([]container, error) {
		select {
		case <-entered:
		default:
			close(entered)
			<-release
		}
		return []container{runningWeb("demo-main"), runningWeb("demo-other")}, nil
	})
	done := make(chan error, 1)
	go func() { done <- sharePreview("demo-main", "", 1) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal(err)
	}
	err := sharePreview("demo-other", "", 1)
	close(release)
	if firstErr := <-done; firstErr != nil || err == nil || len(cf.tunnels) != 1 || len(rec.started) != 1 {
		t.Fatal(firstErr, err, cf.calls)
	}
}

func TestShareRollbackRechecksDNS(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	var rec recorded
	stubDocker(t, &rec, nil)
	swap(t, &dockerContainers, withContainers(runningWeb("demo-main")))
	swap(t, &startCloudflared, func(_ shareConfig, _ container, s share, _ string) (string, error) {
		cf.mu.Lock()
		defer cf.mu.Unlock()
		r := cf.records[s.DNS]
		r.Content = "foreign.cfargotunnel.com"
		cf.records[s.DNS] = r
		return "", errors.New("connector failed")
	})
	if err := sharePreview("demo-main", "", 1); err == nil || cf.called("DELETE") != 0 || len(rec.publicURL) != 2 {
		t.Fatal(err, rec, cf.calls)
	}
}

func TestShareDoctorWarnsMissingOwner(t *testing.T) {
	shareHost(t)
	cf := newFakeCloudflare(t)
	c := shareContainer("demo-main", "preview-demo-main.share.test", "tun", "dns", time.Now().Add(time.Hour))
	c.Config.Labels["devkit.share.owner"] = testShareID
	cf.tunnels["tun"] = tunnel{ID: "tun", Name: testTunnelPrefix + "demo-main", Status: "healthy"}
	swap(t, &dockerContainers, withContainers(c))
	checks := shareChecks()
	if len(checks) == 0 || checks[0].Status == "ok" {
		t.Fatal("missing share owner not reported", checks)
	}
	if _, err := os.Lstat(filepath.Join(stateDir(), "shares")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("doctor created share state", err)
	}
}

func TestShareRevocationBeforeLifecycle(t *testing.T) {
	for _, scenario := range []string{"busy", "connector", "ambiguous", "public URL", "remote only"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir()) // no provider, remote cleanup will fail
			realUnshare := unshareIfShared
			p := gcFixture(t)
			swap(t, &unshareIfShared, realUnshare)
			c := shareContainer("b", "b.share.test", "tun", "dns", time.Now().Add(time.Hour))
			c.Config.Labels["devkit.repository"] = p.Common
			swap(t, &dockerContainers, withContainers(c))
			var rec recorded
			stubDocker(t, &rec, nil)
			switch scenario {
			case "busy":
				release, err := lockShares()
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			case "ambiguous":
				second := c
				second.ID = "other-connector"
				swap(t, &dockerContainers, withContainers(c, second))
			case "connector":
				swap(t, &removeContainer, func(string) error { return fail("removal failed") })
			case "public URL":
				swap(t, &setPublicURL, func(string, string, string, bool) error { return fail("compose write failed") })
			}
			var calls []string
			swap(t, &composeRun, func(_ string, args ...string) error { calls = append(calls, args...); return nil })
			swap(t, &destroyPreview, func(string) error { calls = append(calls, "destroy"); return nil })
			for _, action := range []string{"stop", "destroy"} {
				err := lifecycle(action, "b")
				if scenario == "remote only" {
					if err != nil || !slices.Equal(calls, []string{action}) {
						t.Fatal(action, err, calls)
					}
				} else if err == nil || len(calls) != 0 {
					t.Errorf("%s continued despite local cleanup failure: %v %v", action, err, calls)
				}
				calls = nil
			}
		})
	}
}

func TestShareContentionStopsGCWithPartialResults(t *testing.T) {
	for _, silent := range []bool{false, true} {
		t.Run(fmt.Sprint("silent=", silent), func(t *testing.T) {
			realUnshare := unshareIfShared
			p := gcFixture(t)
			p.silent = silent
			swap(t, &unshareIfShared, realUnshare)
			swap(t, &gcSilentUnshare, func(id string) error { return unshareCleanupWith(id, io.Discard, removeContainer) })
			c := shareContainer("b", "b.share.test", "tun", "dns", time.Now().Add(time.Hour))
			c.Config.Labels["devkit.repository"] = p.Common
			swap(t, &dockerContainers, withContainers(c))
			var rec recorded
			stubDocker(t, &rec, nil)
			var destroyed []string
			destroy := func(path string) error { destroyed = append(destroyed, filepath.Base(filepath.Dir(path))); return nil }
			swap(t, &destroyPreview, destroy)
			swap(t, &gcSilentDestroy, destroy)
			release, err := lockShares()
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			result, err := applyGC(p)
			if err == nil || !slices.Equal(destroyed, []string{"a"}) || result.Targets[0].Outcome != "destroyed" || result.Targets[1].Outcome != "failed" || result.Targets[2].Outcome != "not_attempted" || len(rec.removed)+len(rec.publicURL) != 0 {
				t.Fatal(result, err, destroyed, rec)
			}
		})
	}
}
