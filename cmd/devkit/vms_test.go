package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestQEMUHeadlessAndSPICE(t *testing.T) {
	head := parseQEMU(42, []string{"qemu-system-x86_64", "-name", "native-test", "-display", "none", "-smp", "2", "-m", "2048", "-netdev", "user,id=n,hostfwd=tcp:127.0.0.1:22238-:22", "-drive", "if=pflash,file=/private/fw", "-drive", "if=virtio,format=qcow2,file=/private/disk", "-serial", "file:/private/serial"})
	if head.Display != "headless" || head.VCPUs != 2 || head.MemoryBytes != 2<<30 || len(head.Connections) != 1 || head.Connections[0].Kind != "ssh" {
		t.Fatalf("headless: %+v", head)
	}
	if len(head.disks) != 1 {
		t.Fatalf("firmware counted: %+v", head.disks)
	}
	gui := parseQEMU(43, []string{"qemu-system-x86_64", "-name", "guest=desktop,debug-threads=on", "-display", "none", "-spice", "addr=127.0.0.1,port=5931,password=PRIVATE", "-device", "qxl-vga", "-m", "size=4G", "-smp", "cpus=4,maxcpus=8"})
	if gui.Name != "desktop" || gui.Display != "spice" || gui.MemoryBytes != 4<<30 || gui.VCPUs != 4 || len(gui.Connections) != 1 || len(gui.Graphics) != 1 {
		t.Fatalf("graphical: %+v", gui)
	}
	addVMCommands(&gui, "mads", "100.126.112.0")
	if !strings.Contains(gui.Connections[0].Tunnel, "127.0.0.1:5931:127.0.0.1:5931") || gui.Connections[0].Command != "remote-viewer spice://127.0.0.1:5931" {
		t.Fatalf("connection: %+v", gui.Connections)
	}
	for _, vm := range []virtualMachine{head, gui} {
		b, _ := json.Marshal(vm)
		for _, secret := range []string{"PRIVATE", "/private/", "password=", "debug-threads"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("metadata leak: %s", b)
			}
		}
	}
}

func TestVMUnsupportedEndpointsAndShellSafety(t *testing.T) {
	for _, value := range []string{"port=0", "tls-port=5932", "port=5931,tls-port=5932,tls-channel=main", "addr=evil.example,port=5931", "addr=192.0.2.1,port=5931", "unix=on,addr=/tmp/spice", "port=70000"} {
		vm := parseQEMU(1, []string{"qemu-kvm", "-spice", value})
		addVMCommands(&vm, "mads", "100.64.0.1")
		if len(vm.Connections) != 0 || vm.ConnectionNote == "" {
			t.Fatalf("unsafe or unexplained %s: %+v", value, vm)
		}
	}
	vm := parseQEMU(1, []string{"qemu-kvm", "-nographic", "-netdev", "user,hostfwd=udp::2222-:22,hostfwd=tcp:127.0.0.1:2223-:80,hostfwd=tcp::2224-:22"})
	addVMCommands(&vm, "bad;user", "100.64.0.1")
	if len(vm.Connections) != 1 || vm.Connections[0].Tunnel != "" {
		t.Fatalf("invalid user accepted: %+v", vm)
	}
}

func TestLibvirtMetadataAndDedup(t *testing.T) {
	xml := `<domain><name>test</name><uuid>11111111-1111-1111-1111-111111111111</uuid><memory unit="KiB">4194304</memory><vcpu current="2">4</vcpu><devices><graphics type="spice" port="5931" listen="127.0.0.1" passwd="PRIVATE"/><video><model type="qxl"/></video><disk device="disk"><driver type="qcow2"/><source file="/private/disk"/></disk></devices></domain>`
	vm, err := parseDomain(xml, "qemu:///session")
	if err != nil {
		t.Fatal(err)
	}
	if vm.MemoryBytes != 4<<30 || vm.VCPUs != 2 || vm.Display != "spice" {
		t.Fatalf("domain: %+v", vm)
	}
	proc := parseQEMU(42, []string{"qemu-kvm", "-uuid", vm.UUID, "-name", "duplicate", "-display", "none"})
	proc.RSSBytes = 123
	rows := mergeVMs([]virtualMachine{proc}, []virtualMachine{vm})
	if len(rows) != 1 || rows[0].PID != 42 || rows[0].Name != "test" || rows[0].RSSBytes != 123 {
		t.Fatalf("dedup: %+v", rows)
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "PRIVATE") || strings.Contains(string(b), "/private") {
		t.Fatalf("leaked XML: %s", b)
	}
}

func TestVMProviderFailureAndBudget(t *testing.T) {
	old := vmProbe
	defer func() { vmProbe = old }()
	vmProbe = func(ctx context.Context, args ...string) (string, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("no deadline")
		}
		return "sensitive raw error", errors.New("private path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rows, warnings := libvirtVMs(ctx)
	if len(rows) != 0 || len(warnings) != 2 || strings.Contains(strings.Join(warnings, " "), "private") {
		t.Fatalf("provider isolation: %v %v", rows, warnings)
	}
}

func TestVMCPURespectsProcessIdentity(t *testing.T) {
	c := newVMInventory()
	now := time.Now()
	rows := []virtualMachine{{ID: "pid-1", ticks: 100, start: 10, RSSBytes: 1}}
	c.sampleCPU(rows, now)
	if rows[0].CPUPercent != nil {
		t.Fatal("first sample must be unknown")
	}
	rows[0].ticks = 200
	c.sampleCPU(rows, now.Add(time.Second))
	if rows[0].CPUPercent == nil || *rows[0].CPUPercent != 100 {
		t.Fatalf("cpu: %+v", rows[0])
	}
	rows[0].start = 20
	rows[0].CPUPercent = nil
	c.sampleCPU(rows, now.Add(2*time.Second))
	if rows[0].CPUPercent != nil {
		t.Fatal("reused PID inherited CPU")
	}
}

func TestVMProcessScanAndDiskCapacity(t *testing.T) {
	root := t.TempDir()
	swap(t, &vmProcRoot, root)
	dir := filepath.Join(root, "123")
	os.Mkdir(dir, 0700)
	os.Symlink("/usr/bin/qemu-system-x86_64", filepath.Join(dir, "exe"))
	os.Symlink(root, filepath.Join(dir, "cwd"))
	os.WriteFile(filepath.Join(dir, "cmdline"), []byte("qemu-system-x86_64\x00-name\x00test\x00-nographic\x00"), 0600)
	fields := make([]string, 22)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[11] = "100"
	fields[12] = "25"
	fields[19] = "999"
	fields[21] = "12"
	os.WriteFile(filepath.Join(dir, "stat"), []byte("123 (qemu (test)) "+strings.Join(fields, " ")), 0600)
	rows, w := processVMs()
	if len(rows) != 1 || len(w) != 0 || rows[0].ticks != 125 || rows[0].start != 999 || rows[0].RSSBytes != uint64(12*os.Getpagesize()) {
		t.Fatalf("process stat: %+v %v", rows, w)
	}
	disk := filepath.Join(root, "disk")
	os.WriteFile(disk, []byte("fixture"), 0600)
	swap(t, &vmProbe, func(ctx context.Context, args ...string) (string, error) {
		if strings.Join(args, " ") != "qemu-img info --force-share --output=json -f qcow2 "+disk {
			t.Fatalf("unsafe probe: %v", args)
		}
		return `{"virtual-size":1048576,"filename":"PRIVATE"}`, nil
	})
	if n := diskCapacity(context.Background(), []vmDisk{{disk, "qcow2"}}); n == nil || *n != 1048576 {
		t.Fatalf("capacity: %v", n)
	}
	if diskCapacity(context.Background(), []vmDisk{{"https://example/disk", "qcow2"}}) != nil {
		t.Fatal("network disk accepted")
	}
	if diskCapacity(context.Background(), []vmDisk{{disk, "qcow2"}, {"", ""}}) != nil {
		t.Fatal("partial total presented as complete")
	}
}

func TestVMVNCAndHeadlessConsole(t *testing.T) {
	vm := parseQEMU(7, []string{"qemu-kvm", "-vnc", "127.0.0.1:31,password=on"})
	addVMCommands(&vm, "mads", "100.64.0.1")
	if vm.Display != "vnc" || len(vm.Connections) != 1 || vm.Connections[0].Command != "remote-viewer vnc://127.0.0.1:5931" {
		t.Fatalf("vnc: %+v", vm)
	}
	vm, err := parseDomain(`<domain><name>headless</name><uuid>11111111-1111-1111-1111-111111111111</uuid><memory unit="MiB">1024</memory><vcpu>2</vcpu></domain>`, "qemu:///system")
	if err != nil {
		t.Fatal(err)
	}
	addVMCommands(&vm, "mads", "100.64.0.1")
	if vm.Display != "headless" || len(vm.Connections) != 1 || vm.Connections[0].Kind != "console" || !strings.Contains(vm.Connections[0].Command, "virsh --connect qemu:///system console") {
		t.Fatalf("console: %+v", vm)
	}
}

func TestVMProviderReadsActiveDomains(t *testing.T) {
	id := "11111111-1111-1111-1111-111111111111"
	swap(t, &vmProbe, func(ctx context.Context, args ...string) (string, error) {
		if len(args) < 5 || args[0] != "virsh" || args[1] != "--readonly" {
			t.Fatalf("not read-only: %v", args)
		}
		if args[3] == "qemu:///system" {
			return "", nil
		}
		switch args[4] {
		case "list":
			return id, nil
		case "dumpxml":
			return `<domain><name>demo</name><uuid>` + id + `</uuid><devices><disk device="disk"><target dev="vda"/><source file="/inaccessible/disk"/></disk><disk device="cdrom"><target dev="sda"/></disk></devices></domain>`, nil
		case "domstats":
			return "state.state=3\ncpu.time=2000000000\nballoon.rss=1024\nblock.count=2\nblock.0.name=vda\nblock.0.capacity=10737418240\nblock.1.name=sda\nblock.1.capacity=1024", nil
		}
		t.Fatalf("unexpected probe: %v", args)
		return "", nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rows, w := libvirtVMs(ctx)
	if len(rows) != 1 || len(w) != 0 || rows[0].State != "paused" || rows[0].ticks != 200 || rows[0].RSSBytes != 1<<20 || rows[0].DiskBytes == nil || *rows[0].DiskBytes != 10<<30 {
		t.Fatalf("domain stats: %+v %v", rows, w)
	}
}

func TestVMIPv6TunnelIsShellQuoted(t *testing.T) {
	vm := parseQEMU(1, []string{"qemu-kvm", "-spice", "addr=::1,port=5931"})
	addVMCommands(&vm, "machine$", "fd7a:115c:a1e0::1")
	if len(vm.Connections) != 1 || !strings.Contains(vm.Connections[0].Tunnel, "-L '127.0.0.1:5931:[::1]:5931' 'machine$@[fd7a:115c:a1e0::1]'") {
		t.Fatalf("unquoted shell metacharacters: %+v", vm.Connections)
	}
}

func TestLibvirtTLSDoesNotOfferPlaintextViewer(t *testing.T) {
	vm, err := parseDomain(`<domain><name>tls</name><uuid>11111111-1111-1111-1111-111111111111</uuid><devices><graphics type="spice" port="5931" tlsPort="5932" listen="127.0.0.1"/></devices></domain>`, "qemu:///system")
	if err != nil {
		t.Fatal(err)
	}
	addVMCommands(&vm, "demo", "100.64.0.1")
	if len(vm.Connections) != 0 || !strings.Contains(vm.ConnectionNote, "TLS") {
		t.Fatalf("TLS lost: %+v", vm)
	}
}

func TestVMBothViewerProtocolsAndArgumentOrder(t *testing.T) {
	for _, args := range [][]string{
		{"-spice", "addr=127.0.0.1,port=5931", "-vnc", "127.0.0.1:44", "-display", "gtk"},
		{"-vnc", "127.0.0.1:44", "-spice", "addr=127.0.0.1,port=5931"},
	} {
		vm := parseQEMU(42, append([]string{"qemu-system-x86_64"}, args...))
		assertBothViewers(t, vm)
	}
	vm, err := parseDomain(`<domain><name>desktop</name><uuid>11111111-1111-1111-1111-111111111111</uuid><devices><graphics type="spice" port="5931" listen="127.0.0.1"/><graphics type="vnc" port="5944" listen="127.0.0.1"/><graphics type="sdl"/></devices></domain>`, "qemu:///session")
	if err != nil {
		t.Fatal(err)
	}
	assertBothViewers(t, vm)
}

func assertBothViewers(t *testing.T, vm virtualMachine) {
	t.Helper()
	if vm.Display != "vnc+spice" {
		t.Errorf("both protocols must be visible, got %q", vm.Display)
	}
	addVMCommands(&vm, "operator", "100.64.0.1")
	commands := map[string]string{}
	for _, c := range vm.Connections {
		commands[c.Kind] = c.Command
	}
	if commands["vnc"] != "remote-viewer vnc://127.0.0.1:5944" || commands["spice"] != "remote-viewer spice://127.0.0.1:5931" {
		t.Fatalf("missing viewer commands: %+v", vm.Connections)
	}
}

func TestExitedQEMUZombieDoesNotBlockInventory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "42")
	os.Mkdir(dir, 0700)
	os.WriteFile(filepath.Join(dir, "comm"), []byte("qemu-system-x86\n"), 0600)
	os.WriteFile(filepath.Join(dir, "stat"), []byte("42 (qemu-system-x86) Z 1 2 3\n"), 0600)
	swap(t, &vmProcRoot, root)
	rows, warnings := processVMs()
	if len(rows) != 0 || len(warnings) != 0 {
		t.Fatalf("exited guest treated as unreadable: %v %v", rows, warnings)
	}
}

func TestVMDirectConnections(t *testing.T) {
	swap(t, &vmInterfaceAddrs, func() ([]net.Addr, error) {
		var result []net.Addr
		for _, address := range []string{"127.0.0.1/8", "192.168.1.20/24", "100.64.0.9/32", "fd00::20/64", "fe80::1/64", "203.0.113.1/24", "192.168.1.20/24"} {
			ip, network, _ := net.ParseCIDR(address)
			network.IP = ip
			result = append(result, network)
		}
		return result, nil
	})
	for _, tc := range []struct {
		listen string
		direct []string
		target string
	}{
		{"127.0.0.1", nil, "127.0.0.1"}, {"::1", nil, "[::1]"},
		{"192.168.1.20", []string{"192.168.1.20"}, "192.168.1.20"},
		{"100.64.0.9", []string{"100.64.0.9"}, "100.64.0.9"},
		{"fd00::20", []string{"fd00::20"}, "[fd00::20]"},
		{"0.0.0.0", []string{"100.64.0.9", "192.168.1.20"}, "127.0.0.1"},
		{"", []string{"100.64.0.9", "192.168.1.20"}, "127.0.0.1"},
		{"::", []string{"fd00::20"}, "[::1]"},
	} {
		t.Run(tc.listen, func(t *testing.T) {
			vm := parseQEMU(1, []string{"qemu-kvm", "-spice", "addr=" + tc.listen + ",port=5931,password=PRIVATE"})
			addVMCommands(&vm, "demo", "100.64.0.9")
			if len(vm.Connections) != 1 {
				t.Fatalf("missing endpoint: %+v", vm)
			}
			c := vm.Connections[0]
			if !strings.Contains(c.Tunnel, ":"+tc.target+":5931") || len(c.Direct) != len(tc.direct) {
				t.Fatalf("connection: %+v", c)
			}
			for i, host := range tc.direct {
				uri := "spice://" + net.JoinHostPort(host, "5931")
				if c.Direct[i].Host != host || c.Direct[i].URI != uri || c.Direct[i].Command != "remote-viewer '"+uri+"'" {
					t.Fatalf("direct: %+v", c.Direct)
				}
			}
			if len(tc.direct) == 0 && !strings.Contains(c.DirectNote, "loopback") {
				t.Fatalf("unexplained: %+v", c)
			}
			encoded, _ := json.Marshal(c)
			if strings.Contains(string(encoded), "PRIVATE") {
				t.Fatal("credential leak")
			}
		})
	}
}

func TestVMDirectUnavailableAndSSHIndependent(t *testing.T) {
	swap(t, &vmInterfaceAddrs, func() ([]net.Addr, error) { return nil, errors.New("private error") })
	vm := parseQEMU(1, []string{"qemu-kvm", "-spice", "port=5931"})
	addVMCommands(&vm, "demo", "100.64.0.9")
	if len(vm.Connections[0].Direct) != 0 || vm.Connections[0].DirectNote == "" {
		t.Fatalf("invented endpoint: %+v", vm)
	}
	vm = parseQEMU(1, []string{"qemu-kvm", "-nic", "user,hostfwd=tcp:192.168.1.20:2222-:22"})
	addVMCommands(&vm, "bad;user", "bad;host")
	if len(vm.Connections) != 1 || len(vm.Connections[0].Direct) != 1 || vm.Connections[0].Tunnel != "" {
		t.Fatalf("direct requires host SSH: %+v", vm)
	}
	c := vm.Connections[0].Direct[0]
	if !strings.Contains(c.Command, `ssh -p 2222 -l "$guest_user" '192.168.1.20'`) || c.URI != "" {
		t.Fatalf("guest SSH: %+v", c)
	}
}

func TestVMPrivateLibvirtAndSPICEPreference(t *testing.T) {
	vm, err := parseDomain(`<domain><name>desktop</name><uuid>11111111-1111-1111-1111-111111111111</uuid><devices><graphics type="vnc" port="5944" listen="192.168.1.20"/><graphics type="spice" port="5931"><listen type="address" address="fd00::20"/></graphics></devices></domain>`, "qemu:///system")
	if err != nil {
		t.Fatal(err)
	}
	addVMCommands(&vm, "demo", "100.64.0.9")
	if len(vm.Connections) != 2 || vm.Connections[0].Kind != "spice" || vm.Connections[1].Kind != "vnc" || len(vm.Connections[0].Direct) != 1 {
		t.Fatalf("preference/libvirt: %+v", vm)
	}
	for _, address := range []string{"8.8.8.8", "169.254.1.1", "fe80::1", "224.0.0.1", "evil;host", "fd00::1%eth0"} {
		vm := parseQEMU(1, []string{"qemu-kvm", "-spice", "addr=" + address + ",port=5931"})
		if len(vm.Connections) != 0 || vm.ConnectionNote == "" {
			t.Fatalf("unsupported address accepted: %s", address)
		}
	}
}

func TestVMUnknownLibvirtBindDoesNotInventDirect(t *testing.T) {
	swap(t, &vmInterfaceAddrs, func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.1.20"), Mask: net.CIDRMask(24, 32)}}, nil
	})
	vm, err := parseDomain(`<domain><name>desktop</name><uuid>11111111-1111-1111-1111-111111111111</uuid><devices><graphics type="spice" port="5931"/></devices></domain>`, "qemu:///system")
	if err != nil {
		t.Fatal(err)
	}
	addVMCommands(&vm, "demo", "100.64.0.9")
	if len(vm.Connections) != 1 || len(vm.Connections[0].Direct) != 0 || vm.Connections[0].DirectNote == "" {
		t.Fatalf("invented direct bind: %+v", vm)
	}
}

func TestVMHomeAndAwayTunnelCommands(t *testing.T) {
	swap(t, &vmInterfaceAddrs, func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("192.168.0.198"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("100.126.112.0"), Mask: net.CIDRMask(32, 32)},
			&net.IPNet{IP: net.ParseIP("fd7a:115c:a1e0::1"), Mask: net.CIDRMask(128, 128)},
		}, nil
	})
	vm := parseQEMU(1, []string{"qemu-kvm", "-spice", "addr=127.0.0.1,port=5931"})
	addVMCommands(&vm, "demo", "100.126.112.0")
	c := vm.Connections[0]
	if len(c.Tunnels) != 3 || c.Tunnels[0].Network != "lan" {
		t.Fatalf("home/away tunnels: %+v", c)
	}
	found := map[string]bool{}
	for _, tunnel := range c.Tunnels {
		found[tunnel.Network+":"+tunnel.Host] = true
		if !strings.Contains(tunnel.Command, "127.0.0.1:5931:127.0.0.1:5931") {
			t.Fatalf("tunnel target changed: %+v", tunnel)
		}
	}
	if !found["lan:192.168.0.198"] || !found["tailscale:100.126.112.0"] || !found["tailscale:fd7a:115c:a1e0::1"] {
		t.Fatalf("wrong networks: %v", found)
	}
	vm = parseQEMU(1, []string{"qemu-kvm", "-spice", "port=5931"})
	addVMCommands(&vm, "demo", "100.126.112.0")
	console, err := parseDomain(`<domain><name>headless</name><uuid>11111111-1111-1111-1111-111111111111</uuid><devices/></domain>`, "qemu:///system")
	if err != nil {
		t.Fatal(err)
	}
	addVMCommands(&console, "demo", "100.126.112.0")
	if len(console.Connections) != 1 || len(console.Connections[0].Tunnels) != 3 {
		t.Fatalf("console routes: %+v", console)
	}
	for _, route := range console.Connections[0].Tunnels {
		if !strings.Contains(route.Command, "virsh --connect qemu:///system console "+console.UUID) {
			t.Fatalf("bad console route: %+v", route)
		}
	}
	for _, endpoint := range vm.Connections[0].Direct {
		if endpoint.Host == "192.168.0.198" && endpoint.Network != "lan" {
			t.Fatalf("not LAN: %+v", endpoint)
		}
		if endpoint.Host == "100.126.112.0" && endpoint.Network != "tailscale" {
			t.Fatalf("not away: %+v", endpoint)
		}
	}
}

// Observe the socket through the same /proc fields used by live discovery.
func qmpProcessFixture(t *testing.T, cwd string, endpoints ...string) virtualMachine {
	t.Helper()
	root := t.TempDir()
	swap(t, &vmProcRoot, root)
	dir := filepath.Join(root, strconv.Itoa(os.Getpid()))
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/bin/qemu-kvm", filepath.Join(dir, "exe")); err != nil {
		t.Fatal(err)
	}
	if cwd != "" {
		if err := os.Symlink(cwd, filepath.Join(dir, "cwd")); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"qemu-kvm", "-name", "guest"}
	for _, ep := range endpoints {
		args = append(args, "-qmp", ep)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(strings.Join(args, "\x00")+"\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte("1 (guest) S "+strings.Repeat("0 ", 18)+"42 0 0"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, warnings := processVMs()
	incomplete := cwd == "" || strings.HasSuffix(cwd, " (deleted)")
	if len(rows) != 1 || (len(warnings) != 0) != incomplete || rows[0].start != 42 {
		t.Fatalf("unexpected process inventory: %v, %v", rows, warnings)
	}
	return rows[0]
}

func TestQMPRelativeSocket(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "guest")
	dir := filepath.Join(cwd, "run")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "private.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// A replacement directory with the kernel's deleted suffix cannot
	// stand in for the guest's former cwd, even with a real socket inside.
	deleted := cwd + " (deleted)"
	if err := os.MkdirAll(filepath.Join(deleted, "run"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(deleted, "run", "private.sock")); err != nil {
		t.Fatal(err)
	}
	for name, dest := range map[string]string{
		filepath.Join(root, "linked"): cwd,
		filepath.Join(cwd, "linked"):  dir,
		filepath.Join(cwd, "alias"):   path,
	} {
		if err := os.Symlink(dest, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cwd, "regular"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	const good = "unix:./run/private.sock,server=on,wait=off"
	for _, tc := range []struct {
		name, cwd, endpoint string
		extra               []string
	}{
		{"valid", cwd, good, nil},
		{"missing cwd", "", good, nil},
		{"deleted cwd", deleted, good, nil},
		{"linked cwd", filepath.Join(root, "linked"), good, nil},
		{"traversal", cwd, "unix:../guest/run/private.sock,server", nil},
		{"linked directory", cwd, "unix:linked/private.sock,server", nil},
		{"linked socket", cwd, "unix:alias,server", nil},
		{"missing socket", cwd, "unix:missing,server", nil},
		{"ordinary file", cwd, "unix:regular,server", nil},
		{"ambiguous", cwd, good, []string{"unix:" + path + ",server"}},
		{"conflicting options", cwd, good + ",server=off", nil},
		{"abstract", cwd, good + ",abstract=on", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := qmpProcessFixture(t, tc.cwd, append([]string{tc.endpoint}, tc.extra...)...)
			addLiveVMControls(&v)
			if tc.name == "valid" {
				if v.qmp != path || !strings.HasPrefix(v.ControlID, "live-") || strings.Join(v.Actions, ",") != "stop" {
					t.Fatalf("missing relative QMP stop: %v %q", v.Actions, v.ControlNote)
				}
			} else if v.ControlID != "" || len(v.Actions) != 0 || !strings.Contains(v.ControlNote, "absolute") {
				t.Fatalf("expected refusal with absolute-path guidance: %v %q", v.Actions, v.ControlNote)
			}
			b, err := json.Marshal(v)
			if err != nil || strings.Contains(string(b), root) || strings.Contains(string(b), "private.sock") {
				t.Fatalf("private QMP metadata in inventory: %s (%v)", b, err)
			}
		})
	}
	assertNoQMPDial(t, listener)
}

func TestQMPAdditionalServerRefusesNativeStop(t *testing.T) {
	v := parseQEMU(42, []string{"qemu-kvm", "-qmp", "unix:/tmp/sock,server", "-qmp-pretty", "unix:other,server"})
	v.start = 1
	addLiveVMControls(&v)
	if v.ControlID != "" || len(v.Actions) != 0 {
		t.Fatal("ambiguous QMP servers were granted stop authority")
	}
}

func assertNoQMPDial(t *testing.T, listener *net.UnixListener) {
	t.Helper()
	if err := listener.SetDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err == nil {
		conn.Close()
		t.Fatal("unexpected QMP connection")
	}
	if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatal(err)
	}
}

func TestLiveVMControlLimit(t *testing.T) {
	// Two valid recipes jointly exceed the host limit. The final guest
	// must never fall back to native control when adapters are truncated.
	t.Chdir(t.TempDir())
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	cleanupTools(t)
	first, last := t.TempDir(), t.TempDir()
	if err := writeConfigFile(map[string]any{"vm_projects": []string{first, last}, "tailscale_ip": "100.64.0.1"}); err != nil {
		t.Fatal(err)
	}
	write := func(root, project string, names ...string) {
		t.Helper()
		cfg := projectConfig{Project: project}
		for _, name := range names {
			cfg.VMs = append(cfg.VMs, vmSelector{Name: name, Control: &vmControl{Start: "start", Stop: "stop"}})
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "devkit.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	names := make([]string, 128)
	for i := range names {
		names[i] = "other-" + strconv.Itoa(i)
	}
	write(first, "first", names...)
	server, _ := fakeQMP(t, "running", false)
	observed := qmpProcessFixture(t, filepath.Dir(server.qmp), "unix:qmp,server=on")
	id := liveVMControlID(observed)
	ctx := context.Background()
	if _, err := resolveLiveVM(ctx, id); err != nil {
		t.Fatalf("unmanaged guest unavailable at exact control limit: %v", err)
	}
	write(last, "last", "penultimate", "guest")
	snap := newVMInventory().snapshot(ctx)
	if !strings.Contains(strings.Join(snap.Warnings, " "), "128") {
		t.Error("over-limit inventory lacked a warning")
	}
	found := false
	for _, v := range snap.VMs {
		if v.Name == "guest" {
			found = true
		}
		if len(v.Actions) != 0 || strings.HasPrefix(v.ControlID, "live-") {
			t.Errorf("over-limit inventory offered controls for %q", v.Name)
		}
	}
	if !found {
		t.Error("lost running guest from over-limit inventory")
	}
	if _, err := resolveLiveVM(ctx, id); err == nil {
		t.Fatal("accepted a stale native action for the 130th configured guest")
	}
}

func TestQMPDeletedCwdSnapshot(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	cleanupTools(t)
	if err := writeConfigFile(map[string]any{"tailscale_ip": "100.64.0.1"}); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir() + " (deleted)"
	qmpProcessFixture(t, cwd, "unix:private.sock,server=on")
	snap := newVMInventory().snapshot(context.Background())
	if len(snap.VMs) != 1 || len(snap.Warnings) == 0 {
		t.Fatal("expected a partial inventory with one guest")
	}
	v := snap.VMs[0]
	if v.ControlID != "" || len(v.Actions) != 0 || !strings.Contains(v.ControlNote, "absolute") || !strings.Contains(v.ControlNote, "next launch") {
		t.Fatalf("partial inventory must retain future launch guidance and withhold actions: %q, %v", v.ControlNote, v.Actions)
	}
	raw, err := json.Marshal(snap)
	if err != nil || strings.Contains(string(raw), cwd) || strings.Contains(string(raw), "private.sock") {
		t.Fatal("partial inventory leaked QMP metadata")
	}
}

func TestVMCleanupMissingCwd(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DEVKIT_CONFIG_DIR", t.TempDir())
	cleanupTools(t)
	qmpProcessFixture(t, "", "unix:relative.sock,server=on")
	if _, err := vmCleanupCatalog(context.Background()); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("cleanup ignored unavailable guest project root: %v", err)
	}
	snap := newVMInventory().snapshot(context.Background())
	if len(snap.VMs) != 1 || len(snap.Warnings) == 0 || len(snap.VMs[0].Actions) != 0 {
		t.Fatal("expected a visible guest without actions and an inventory warning")
	}
}
