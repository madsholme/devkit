package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRebuildMountsByDestination(t *testing.T) {
	// Compose config and Docker inspect use different names, ordering and
	// representations for the same storage. Keep the two fixtures independent.
	old, err := decodeObject([]byte(`{
		"services":{"api":{
			"volumes":[
				{"type":"bind","source":"/private/app","target":"/app","read_only":true,"bind":{"selinux":"z"}},
				{"type":"bind","source":"/private/lib","target":"/app/contracts","read_only":true},
				{"type":"volume","source":"assets","target":"/srv","read_only":true},
				{"type":"volume","source":"assets","target":"/build","volume":{"nocopy":true,"subpath":"public"}}
			],
			"secrets":[{"source":"key"},{"source":"key","target":"alias"},{"source":"key","target":"/custom"}],
			"configs":[{"source":"settings"}],
			"tmpfs":["/tmp","/cache:ro,size=16m"]
		}},
		"volumes":{"assets":{"name":"preview_assets"}},
		"secrets":{"key":{"file":"/private/secret-file"}},
		"configs":{"settings":{"file":"/private/config-file"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	op := rebuildOperation{Preview: "preview", Common: "repo", Root: "tree", Identity: "main", Old: old}
	const inspect = `{
		"State":{"Running":true},
		"HostConfig":{
			"Tmpfs":{"/tmp":"","/cache":"ro,size=16m"},
			"Mounts":[{"Type":"volume","Target":"/build","VolumeOptions":{"NoCopy":true,"Subpath":"public"}}]
		},
		"Mounts":[
			{"Type":"volume","Destination":"/srv","Name":"preview_assets","RW":false,"Mode":"ro"},
			{"Type":"bind","Destination":"/run/secrets/key","Source":"/private/secret-file","RW":false,"Propagation":"rprivate"},
			{"Type":"bind","Destination":"/app/contracts","Source":"/private/lib","RW":false,"Propagation":"rprivate"},
			{"Type":"bind","Destination":"/app","Source":"/private/app","RW":false,"Mode":"ro,z","Propagation":"rprivate"},
			{"Type":"volume","Destination":"/build","Name":"preview_assets","RW":true},
			{"Type":"bind","Destination":"/custom","Source":"/private/secret-file","RW":false,"Propagation":"rprivate"},
			{"Type":"bind","Destination":"/run/secrets/alias","Source":"/private/secret-file","RW":false,"Propagation":"rprivate"},
			{"Type":"bind","Destination":"/settings","Source":"/private/config-file","RW":false,"Propagation":"rprivate"}
		]
	}`
	for _, tc := range []struct {
		name, target, field string
		change              func(*container)
	}{
		{"equivalent", "", "", nil},
		{"volume", "/srv", "volume name", func(c *container) { c.Mounts[0].Name = "foreign" }},
		{"volume subpath", "/build", "volume options", func(c *container) { c.HostConfig.Mounts[0].VolumeOptions.Subpath = "private" }},
		{"volume copy", "/build", "volume options", func(c *container) { c.HostConfig.Mounts[0].VolumeOptions.NoCopy = false }},
		{"bind", "/app/contracts", "source", func(c *container) { c.Mounts[2].Source = "/private/other" }},
		{"secret", "/run/secrets/key", "source", func(c *container) { c.Mounts[1].Source = "/private/other" }},
		{"writable secret", "/run/secrets/key", "read-only", func(c *container) { c.Mounts[1].RW = true }},
		{"config", "/settings", "source", func(c *container) { c.Mounts[7].Source = "/private/other" }},
		{"type", "/srv", "type", func(c *container) { c.Mounts[0].Type = "bind" }},
		{"access", "/srv", "read-only", func(c *container) { c.Mounts[0].RW = true }},
		{"propagation", "/run/secrets/key", "propagation", func(c *container) { c.Mounts[1].Propagation = "rshared" }},
		{"relabel", "/app", "options", func(c *container) { c.Mounts[3].Mode = "ro,Z" }},
		{"tmpfs options", "/cache", "options", func(c *container) { c.HostConfig.Tmpfs["/cache"] = "rw,size=16m" }},
		{"missing tmpfs", "/tmp", "missing", func(c *container) { delete(c.HostConfig.Tmpfs, "/tmp") }},
		{"extra tmpfs", "/other", "unexpected", func(c *container) { c.HostConfig.Tmpfs["/other"] = "" }},
		{"duplicate", "/app", "duplicate", func(c *container) { c.Mounts[5].Destination = "/app" }},
		{"moved", "/srv", "missing", func(c *container) {
			c.Mounts[0].Destination = "/elsewhere"
			c.Mounts[2].RW = true // Report missing destinations before comparing values.
		}},
		{"extra bind", "/extra", "unexpected", func(c *container) {
			c.Mounts = append(c.Mounts, containerMount{Type: "bind", Destination: "/extra", Source: "/private/new"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c container
			if err := json.Unmarshal([]byte(inspect), &c); err != nil {
				t.Fatal(err)
			}
			c.Config.Labels = map[string]string{managedLabel: "true", "devkit.preview": "preview", "devkit.repository": "repo", "devkit.worktree": "tree", "devkit.identity": "main", "com.docker.compose.service": "api"}
			if tc.change != nil {
				tc.change(&c)
			}
			running, err := validateRebuildRuntime(op, []container{c})
			if tc.field == "" {
				if err != nil || !running {
					t.Fatal("equivalent mounts rejected", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "api") || !strings.Contains(err.Error(), tc.target) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("want api %s %s, got %v", tc.target, tc.field, err)
			}
			if strings.Contains(err.Error(), "/private") || strings.Contains(err.Error(), "foreign") {
				t.Fatal("leaked source identity", err)
			}
		})
	}
}
