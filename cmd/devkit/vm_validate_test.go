package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVMRestartStoppedMatchesDryRun(t *testing.T) {
	root := controlFixture(t)
	t.Chdir(root)
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error {
		t.Fatal("restart launched a stopped VM")
		return nil
	})
	code, report := validationCLI(t, "restart", "--vm", "worker", "--dry-run", "--json")
	if code != 1 || report["complete"] != true {
		t.Fatal(code, report)
	}
	if _, err := dispatch([]string{"restart", "--vm", "worker"}); err == nil {
		t.Fatal("stopped VM accepted for restart")
	}
	if _, err := dispatch([]string{"stop", "--vm", "worker"}); err != nil {
		t.Fatal("stop should be idempotent", err)
	}
}

func TestVMValidationParsedPublicListeners(t *testing.T) {
	root := cleanupFixture(t, `{"name":"worker"}`)
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	swap(t, &vmInterfaceAddrs, func() ([]net.Addr, error) { return nil, nil })
	const uuid = "aaaaaaaa-1111-1111-1111-111111111111"
	domain := func(graphics string) virtualMachine {
		t.Helper()
		vm, err := parseDomain(`<domain><name>worker</name><uuid>`+uuid+`</uuid><devices>`+graphics+`</devices></domain>`, "qemu:///session")
		if err != nil {
			t.Fatal(err)
		}
		return vm
	}
	qemu := func(args ...string) virtualMachine {
		return parseQEMU(100, append([]string{"qemu-system-x86_64", "-name", "worker", "-uuid", uuid}, args...))
	}
	const private = `<graphics type="spice" listen="192.168.1.20" port="5930"/>`
	const public = `<graphics type="vnc" port="5922"><listen type="address" address="203.0.113.2"/></graphics>`
	for _, tc := range []struct {
		name string
		vm   virtualMachine
		kept int
	}{
		{"QEMU SPICE", qemu("-spice", "addr=203.0.113.2,port=5930"), 0},
		{"QEMU mixed", qemu("-vnc", "203.0.113.2:1", "-spice", "addr=192.168.1.20,port=5930"), 1},
		{"QEMU TLS", qemu("-spice", "addr=203.0.113.2,tls-port=5930"), 0},
		{"libvirt VNC", domain(public), 0},
		{"libvirt mixed", domain(public + private), 1},
		{"libvirt TLS", domain(`<graphics type="spice" listen="203.0.113.2" tlsPort="5930"/>`), 0},
		{"merged SSH", mergeVMs([]virtualMachine{qemu("-nic", "user,hostfwd=tcp:203.0.113.2:2222-:22")}, []virtualMachine{domain(private)})[0], 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.vm
			addVMCommands(&v, "demo", "100.64.0.9")
			swap(t, &vmObservation, func(context.Context) ([]virtualMachine, []projectConfig, []string) {
				return []virtualMachine{v}, []projectConfig{cfg}, nil
			})
			code, report := validationCLI(t, "project", "validate", "--runtime", "vms", "--json")
			data := string(mustJSON(t, report))
			if code != 1 || !strings.Contains(data, "vm.listener-public") {
				t.Fatal(code, report)
			}
			if len(v.Connections) != tc.kept || strings.Contains(data+string(mustJSON(t, v)), "203.0.113.2") {
				t.Fatal("unsafe or missing connection", v.Connections)
			}
		})
	}
}

func TestVMValidationStoppedOpaqueAndPlain(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	os.WriteFile(filepath.Join(root, "devkit.json"), []byte(`{"project":"vm-test","vms":[{"name":"guest","control":{"start":"SECRET-start","stop":"SECRET-stop"}},{"name":"plain"}]}`), 0600)
	swap(t, &vmObservation, func(context.Context) ([]virtualMachine, []projectConfig, []string) {
		cfg, _ := loadConfig(root)
		return nil, []projectConfig{cfg}, nil
	})
	swap(t, &vmControlRun, func(context.Context, []string, runOpts) error { t.Fatal("executed VM action"); return nil })
	code, report := validationCLI(t, "project", "validate", "--json")
	if code != 0 || strings.Contains(string(mustJSON(t, report)), "SECRET") {
		t.Fatal(code, report)
	}
	code, report = validationCLI(t, "restart", "--vm", "guest", "--dry-run", "--json")
	if code != 1 {
		t.Fatal(code, report)
	}
}
func TestVMRestartPlanRunningAndIncomplete(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	cfg := projectConfig{root: root, Project: "guest", VMs: []vmSelector{{Name: "guest", Control: &vmControl{Start: "secret", Stop: "secret"}}}}
	rows := []virtualMachine{{ID: "qemu-1", Name: "guest", State: "running", Source: "qemu"}}
	warnings := []string{}
	swap(t, &vmObservation, func(context.Context) ([]virtualMachine, []projectConfig, []string) {
		return rows, []projectConfig{cfg}, warnings
	})
	code, r := validationCLI(t, "restart", "--vm", "guest", "--dry-run", "--json")
	if code != 0 {
		t.Fatal(r)
	}
	warnings = []string{"secret error"}
	code, r = validationCLI(t, "restart", "--vm", "guest", "--dry-run", "--json")
	if code != 1 || r["complete"] != false || strings.Contains(string(mustJSON(t, r)), "secret") {
		t.Fatal(r)
	}
}

func TestVMValidationAuthorityAndConnections(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	cfg := projectConfig{root: root, Project: "test", VMs: []vmSelector{{Name: "guest", Control: &vmControl{Start: "opaque", Stop: "opaque"}}}}
	for _, state := range []string{"paused", "unknown"} {
		t.Run(state, func(t *testing.T) {
			swap(t, &vmObservation, func(context.Context) ([]virtualMachine, []projectConfig, []string) {
				return []virtualMachine{{Name: "guest", Source: "qemu", State: state}}, []projectConfig{cfg}, nil
			})
			code, _ := validationCLI(t, "restart", "--vm", "guest", "--dry-run", "--json")
			if code != 1 {
				t.Fatal("invalid state allowed restart")
			}
		})
	}
	for _, listen := range []string{"0.0.0.0", "127.0.0.1", "203.0.113.2", "192.168.1.2"} {
		r := newReport("test", nil)
		validateVMConnections(&r, virtualMachine{ID: "test", Connections: []vmConnection{{Kind: "spice", Listen: listen, Port: 5900}}})
		if listen == "203.0.113.2" && r.exitCode() != 1 {
			t.Fatal(r)
		}
		if listen != "203.0.113.2" && r.exitCode() != 0 {
			t.Fatal(r)
		}
	}
	duplicate := cfg
	duplicate.root = t.TempDir()
	swap(t, &vmObservation, func(context.Context) ([]virtualMachine, []projectConfig, []string) {
		return []virtualMachine{{Name: "guest", State: "running", Source: "qemu"}}, []projectConfig{cfg, duplicate}, nil
	})
	code, _ := validationCLI(t, "restart", "--vm", "guest", "--dry-run", "--json")
	if code != 1 {
		t.Fatal("ambiguous target permitted")
	}
}
