package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func dashboardDockerFixture(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	const script = `#!/bin/sh
case "$1 $2" in
  'system df') echo '{"Type":"Images","Size":"24MB","Reclaimable":"8MB"}' ;;
  'stats --no-stream')
    echo '{"Name":"app","CPUPerc":"20%","MemUsage":"32MiB / 4GiB"}'
    echo '{"Name":"external","CPUPerc":"10%"}' ;;
  *) exit 42 ;;
esac
if [ "$BAD_DOCKER_ROW" = yes ]; then echo '{invalid'; fi
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("BAD_DOCKER_ROW", "")
}

func TestDashboardHostFacts(t *testing.T) {
	dashboardDockerFixture(t)
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	t.Setenv("DEV_DOMAIN", "facts.example.test")
	const host = "devkit.facts.example.test"
	certCache.Lock()
	certCache.values[host] = certResult{checked: time.Now(), expires: "fixture"}
	certCache.Unlock()
	t.Cleanup(func() {
		certCache.Lock()
		delete(certCache.values, host)
		certCache.Unlock()
	})
	proxy := webContainer("traefik", true, "healthy", false)
	proxy.Config.Labels["com.docker.compose.project"] = proxyProject
	rows := []container{displayContainer(proxy), webContainer("external", true, "", false), webContainer("stopped", false, "", false)}
	raw, err := hostFactsFn(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	hostData := raw.(hostInfo)
	if hostData.RunningContainers != 2 || len(hostData.Services) != 1 || hostData.Services[0].Status != "up" || hostData.Services[0].Detail != "healthy" ||
		len(hostData.Disk) != 1 || hostData.Disk[0].Size != "24MB" || hostData.CertificateExpires != "fixture" {
		t.Fatalf("unexpected host data %+v", hostData)
	}
	t.Setenv("BAD_DOCKER_ROW", "yes")
	if partial, err := hostFactsFn(t.Context(), rows); err == nil || partial != nil {
		t.Fatal("returned partial Docker disk data", partial, err)
	}
}

func TestResourceSampleContainers(t *testing.T) {
	dashboardDockerFixture(t)
	containerLabels := func(name string, managed string) container {
		c := labelled(map[string]string{managedLabel: managed, "devkit.preview": "demo-main", "com.docker.compose.service": "web"})
		c.Name = "/" + name
		return c
	}
	swap(t, &hostContainers, func(ctx context.Context) ([]container, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing sampling deadline")
		}
		return []container{containerLabels("app", "true"), containerLabels("external", "false")}, nil
	})
	rows, err := sampleContainers()
	if err != nil || len(rows) != 2 || rows[0].Preview != "demo-main" || rows[0].Service != "web" || rows[0].Mem != "32MiB" || rows[1].Preview != "" || rows[1].Service != "" {
		t.Fatal(rows, err)
	}
	t.Setenv("BAD_DOCKER_ROW", "yes")
	if partial, err := sampleContainers(); err == nil || partial != nil {
		t.Fatal("returned partial Docker stats", partial, err)
	}
}

func TestDashboardHarnessCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	disconnected := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		select {
		case <-r.Context().Done():
			disconnected <- true
		case <-time.After(time.Second):
			disconnected <- false
		}
	}))
	defer server.Close()
	s := harnessStatusContext(ctx, harnessConfig{Name: "fixture", URL: server.URL}, "example.test")
	if ctx.Err() == nil || !<-disconnected || s.Status != "down" {
		t.Fatal("canceled request did not release the harness probe", s)
	}
}

func TestDashboardCanceledTLSProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	const host = "cancel.example.test"
	if _, days := certExpiry(ctx, host); days != nil {
		t.Fatal("canceled TLS probe returned success")
	}
	certCache.Lock()
	defer certCache.Unlock()
	if _, ok := certCache.values[host]; ok {
		t.Fatal("canceled TLS probe polluted the certificate cache")
	}
}
