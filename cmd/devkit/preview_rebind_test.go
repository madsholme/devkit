package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Move a real linked checkout, retaining its branch, Compose model and lease.
func movedLivePreview(t *testing.T, media bool) (*gitRepo, string) {
	t.Helper()
	shareHost(t)
	r := newGitRepo(t)
	fakeMediaHost(t)
	swap(t, &dockerContainers, withContainers())
	t.Setenv("DEV_DOMAIN", "share.test")
	old := filepath.Join(r.temp, "old")
	r.git("worktree", "add", "-b", "task", old)
	if media {
		cfg := `{"project":"demo","media_ports":[{"name":"sfu_udp","service":"web","protocol":"udp"}]}`
		if err := os.WriteFile(configFile(old), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
	}
	swap(t, &render, func(_ string, cfg projectConfig, mode string, env []string, metadata map[string]string) (map[string]any, error) {
		model := map[string]any{"services": map[string]any{
			"web": map[string]any{"build": "."},
			"api": map[string]any{"labels": map[string]any{"devkit.share.public-url": "true"}},
			"db":  map[string]any{"image": "db"},
		}}
		return decorateCompose(model, cfg, mode, env, metadata)
	})
	swap(t, &composeRun, func(string, ...string) error { return nil })
	swap(t, &repository, func() (string, string, error) { return old, r.common, nil })
	if err := preparePreview("live", ""); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(r.temp, "new")
	r.git("worktree", "move", old, next)
	r.root = next
	swap(t, &repository, func() (string, string, error) { return next, r.common, nil })
	return r, filepath.Join(runDir(r.common, "demo-task"), "compose.json")
}

func mediaPublisher(t *testing.T, common string) container {
	t.Helper()
	var c container
	if err := json.Unmarshal([]byte(`{"HostConfig":{"PortBindings":{"20000/udp":[{"HostIp":"100.64.0.10","HostPort":"20000"}]}}}`), &c); err != nil {
		t.Fatal(err)
	}
	c.Config.Labels = map[string]string{managedLabel: "true", "devkit.repository": common, "devkit.preview": "demo-task", "com.docker.compose.project": "demo-task"}
	return c
}

func TestLiveRebindKeepsMedia(t *testing.T) {
	r, path := movedLivePreview(t, true)
	before, err := os.ReadFile(mediaLeasePath(path))
	if err != nil {
		t.Fatal(err)
	}
	swap(t, &mediaContainers, withContainers(mediaPublisher(t, r.common)))
	if err := preparePreview("live", ""); err != nil {
		t.Fatal(err)
	}
	model, err := readCompose(path)
	if err != nil {
		t.Fatal(err)
	}
	labels := savedWebLabels(model)
	if labels["devkit.worktree"] != r.root || labels["devkit.media.sfu_udp"] != "100.64.0.10:20000/udp" {
		t.Errorf("wrong worktree or port: %v", labels)
	}
	after, err := os.ReadFile(mediaLeasePath(path))
	if err != nil || !bytes.Equal(before, after) {
		t.Error("rebind changed the lease")
	}
}

func TestLiveRebindRefusesInvalidMedia(t *testing.T) {
	for _, change := range []string{"address", "mismatched lease", "duplicate reservation", "foreign container", "incomplete lease"} {
		t.Run(change, func(t *testing.T) {
			_, path := movedLivePreview(t, true)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "foreign container":
				swap(t, &mediaContainers, withContainers(mediaPublisher(t, "/another/.git")))
			case "incomplete lease":
				data, err := os.ReadFile(mediaLeasePath(path))
				if err != nil {
					t.Fatal(err)
				}
				if err := writePrivate(mediaLeasePath(path), bytes.ReplaceAll(data, []byte("sfu_udp"), []byte("other"))); err != nil {
					t.Fatal(err)
				}
			case "address":
				swap(t, &mediaHostIP, func() (string, error) { return "100.64.0.11", nil })
			case "mismatched lease":
				data, err := os.ReadFile(mediaLeasePath(path))
				if err != nil {
					t.Fatal(err)
				}
				if err := writePrivate(mediaLeasePath(path), bytes.ReplaceAll(data, []byte("20000"), []byte("20100"))); err != nil {
					t.Fatal(err)
				}
			case "duplicate reservation":
				other := filepath.Join(t.TempDir(), "compose.json")
				if err := os.WriteFile(other, before, 0600); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(mediaLeasePath(path))
				if err != nil {
					t.Fatal(err)
				}
				if err := writePrivate(mediaLeasePath(other), bytes.ReplaceAll(data, []byte(path), []byte(other))); err != nil {
					t.Fatal(err)
				}
			}
			if err := preparePreview("live", ""); err == nil {
				t.Fatal("accepted uncertain media ownership")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Fatal("changed saved preview")
			}
		})
	}
}

func sharedMovedPreview(t *testing.T, r *gitRepo) (*fakeCloudflare, container) {
	t.Helper()
	cf := newFakeCloudflare(t)
	seedShareOwner(t)
	cf.tunnels["tun-1"] = tunnel{ID: "tun-1", Name: testTunnelPrefix + "demo-task"}
	cf.records["dns-1"] = dnsRecord{ID: "dns-1", Name: "custom.share.test", Type: "CNAME", Content: "tun-1.cfargotunnel.com", Comment: testComment}
	c := shareContainer("demo-task", "custom.share.test", "tun-1", "dns-1", time.Now().Add(time.Hour))
	c.Config.Labels["devkit.repository"] = r.common
	c.Config.Labels["devkit.share.owner"] = testShareID
	swap(t, &dockerContainers, withContainers(c))
	if err := setPublicURL(r.common, "demo-task", "https://custom.share.test", false); err != nil {
		t.Fatal(err)
	}
	return cf, c
}

func TestLiveRebindKeepsShare(t *testing.T) {
	r, path := movedLivePreview(t, true)
	cf, _ := sharedMovedPreview(t, r)
	if err := preparePreview("live", ""); err != nil {
		t.Fatal(err)
	}
	model, err := readCompose(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web", "api", "db"} {
		env := object(object(object(model, "services"), name), "environment")
		want := "https://custom.share.test"
		if name == "db" {
			want = ""
		}
		for _, k := range []string{"DEVKIT_PUBLIC_URL", "DEVBOX_PUBLIC_URL"} {
			if str(env, k) != want {
				t.Errorf("incorrect %s for %s", k, name)
			}
		}
	}
	l := savedWebLabels(model)
	if l["devkit.worktree"] != r.root || l["traefik.http.routers.devkit_share_demo-task.rule"] != "Host(`custom.share.test`)" {
		t.Error("missing new checkout or LAN share route")
	}
	if cf.called("POST")+cf.called("PUT")+cf.called("DELETE") != 0 {
		t.Fatal("changed a remote resource")
	}
}

func TestLiveRebindProtectsSharedPreview(t *testing.T) {
	for _, change := range []string{"expired", "foreign", "duplicate", "wrong DNS", "build failure", "expired during build", "old path restored", "changed route"} {
		t.Run(change, func(t *testing.T) {
			r, path := movedLivePreview(t, false)
			cf, c := sharedMovedPreview(t, r)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			expire := func() {
				c.Config.Labels["devkit.share.expires"] = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
			}
			switch change {
			case "expired":
				expire()
			case "foreign":
				c.Config.Labels["devkit.share.owner"] = "foreign"
			case "duplicate":
				swap(t, &dockerContainers, withContainers(c, c))
			case "wrong DNS":
				delete(cf.records, "dns-1")
			case "changed route":
				if err := os.WriteFile(configFile(r.root), []byte(`{"project":"demo","web_port":9090}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			built := false
			swap(t, &composeRun, func(_ string, args ...string) error {
				if args[0] != "build" {
					t.Fatal("started an unverified preview")
				}
				built = true
				if change == "build failure" {
					return errors.New("build failed")
				}
				if change == "old path restored" {
					return os.Mkdir(filepath.Join(r.temp, "old"), 0700)
				}
				if change == "expired during build" {
					expire()
				}
				return nil
			})
			if err := preparePreview("live", ""); err == nil {
				t.Fatal("accepted unsafe rebind")
			}
			if built != (change == "build failure" || change == "expired during build" || change == "old path restored") {
				t.Fatal("unexpected build state")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) || isFile(initialBuildPath(path)) {
				t.Fatal("previous shared preview no longer resumable")
			}
		})
	}
}

func TestLiveRebindRealCompose(t *testing.T) {
	requireCompose(t)
	realRender := render
	r, path := movedLivePreview(t, true)
	sharedMovedPreview(t, r)
	swap(t, &render, realRender)
	if err := preparePreview("live", ""); err != nil {
		t.Fatal(err)
	}
	model, err := readCompose(path)
	if err != nil {
		t.Fatal(err)
	}
	web := object(object(model, "services"), "web")
	mounts, _ := web["volumes"].([]any)
	bound := false
	for _, v := range mounts {
		mount := asObject(v)
		if str(mount, "target") == "/app" && str(mount, "source") == r.root {
			bound = true
		}
	}
	ports, _ := web["ports"].([]any)
	if !bound || len(ports) != 1 || str(asObject(ports[0]), "published") != "20000" || str(object(web, "environment"), "DEVKIT_PUBLIC_URL") != "https://custom.share.test" {
		t.Error("rendered Compose must use the new source mount, retained media port and active URL")
	}
}
