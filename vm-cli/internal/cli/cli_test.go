package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"vm-cli/internal/pve"
)

// fakePVE is a tiny Proxmox API: enough for the commands, end to end over
// the HTTP backend.
type fakePVE struct {
	mu    sync.Mutex
	calls []string
	forms map[string]string // last body per path
	// badConfig is a VMID whose config cannot be read.
	badConfig string
	// stopped lists extra stopped VMs, with their onboot value (nil = not set).
	stopped map[int]any
	// backupConfig is the configuration saved in every backup.
	backupConfig string
}

const testUPID = "UPID:pve1:0001:0002:0003:task:100:root@pam:"

func (f *fakePVE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api2/json")
	f.calls = append(f.calls, r.Method+" "+path)
	q := r.URL.RawQuery
	if len(body) > 0 {
		q = string(body)
	}
	f.forms[r.Method+" "+path] = q
	f.mu.Unlock()

	if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!t=s3cret" {
		http.Error(w, "no auth", http.StatusUnauthorized)
		return
	}
	data := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
	switch {
	case path == "/cluster/resources" && r.URL.Query().Get("type") == "node":
		data([]map[string]any{{"node": "pve1", "status": "online", "maxcpu": 8, "maxmem": 16 << 30}})
	case path == "/cluster/resources" && r.URL.Query().Get("type") == "storage":
		data([]map[string]any{
			{"storage": "local", "node": "pve1", "plugintype": "dir", "content": "iso,backup", "shared": 0, "status": "available", "disk": 1 << 30, "maxdisk": 100 << 30},
			{"storage": "local-lvm", "node": "pve1", "plugintype": "lvmthin", "content": "images,rootdir", "shared": 0, "status": "available", "disk": 10 << 30, "maxdisk": 200 << 30},
		})
	case path == "/cluster/resources":
		guests := []map[string]any{
			{"vmid": 100, "name": "web", "node": "pve1", "type": "qemu", "status": "running", "uptime": 3700, "cpu": 0.05, "maxcpu": 2, "mem": 1 << 30, "maxmem": 2 << 30, "pool": "prod"},
			{"vmid": 101, "name": "db", "node": "pve1", "type": "lxc", "status": "stopped", "maxcpu": 1, "maxmem": 512 << 20, "pool": "prod"},
			{"vmid": 1000, "name": "tpl", "node": "pve1", "type": "qemu", "status": "stopped", "template": 1},
		}
		for id := range f.stopped {
			guests = append(guests, map[string]any{"vmid": id, "name": fmt.Sprintf("vm%d", id), "node": "pve1", "type": "qemu", "status": "stopped"})
		}
		data(guests)
	case path == "/nodes/pve1/storage":
		data([]map[string]any{
			{"storage": "local", "type": "dir", "content": "iso,backup", "active": 1, "enabled": 1},
			{"storage": "local-lvm", "type": "lvmthin", "content": "images,rootdir", "active": 1, "enabled": 1, "avail": 190 << 30, "total": 200 << 30},
			{"storage": "vms", "type": "zfspool", "content": "vm-vol", "active": 1, "enabled": 1},
			{"storage": "down", "type": "nfs", "content": "images,rootdir", "active": 0, "enabled": 1},
		})
	case path == "/nodes/pve1/vzdump/extractconfig":
		if f.backupConfig == "" {
			http.Error(w, "no config", http.StatusInternalServerError)
			return
		}
		data(f.backupConfig)
	case path == "/nodes/pve1/storage/local/content":
		all := []map[string]any{
			{"volid": "local:backup/vzdump-qemu-100-2026_01_01-02_00_00.vma.zst", "vmid": 100, "subtype": "qemu", "format": "vma.zst", "size": 1 << 30, "ctime": 1767232800},
			{"volid": "local:backup/vzdump-qemu-100-2026_01_02-02_00_00.vma.zst", "vmid": "100", "format": "vma.zst", "size": 2 << 30, "ctime": 1767319200, "protected": 1, "notes": "before upgrade"},
			{"volid": "local:backup/vzdump-lxc-101-2026_01_01-03_00_00.tar.zst", "vmid": 101, "subtype": "lxc", "format": "tar.zst", "size": 1 << 20, "ctime": 1767236400},
			{"volid": "local:backup/vzdump-qemu-900-2026_01_01-04_00_00.vma.zst", "vmid": 900, "subtype": "qemu", "format": "vma.zst", "size": 1 << 20, "ctime": 1767240000},
		}
		out := []map[string]any{}
		for _, a := range all {
			if id := r.URL.Query().Get("vmid"); id == "" || id == fmt.Sprint(a["vmid"]) {
				out = append(out, a)
			}
		}
		data(out)
	case path == "/cluster/nextid":
		data("102")
	case f.badConfig != "" && strings.HasSuffix(path, "/"+f.badConfig+"/config"):
		http.Error(w, "config broken", http.StatusInternalServerError)
	case strings.HasSuffix(path, "/config") && r.Method == "PUT", strings.HasSuffix(path, "/resize"):
		data(nil)
	case strings.HasSuffix(path, "/config") && r.Method == "POST":
		data(testUPID)
	case strings.HasSuffix(path, "/pending"):
		data([]map[string]any{{"key": "cores", "value": 2, "pending": 4}, {"key": "net0", "value": "x", "delete": 1}, {"key": "name", "value": "web"}})
	case strings.HasSuffix(path, "/config"):
		cfg := map[string]any{"name": "web", "cores": 2, "memory": 2048, "net0": "virtio=AA:BB,bridge=vmbr0", "scsi0": "local-lvm:vm-100-disk-0,size=32G", "digest": "abc"}
		for id, onboot := range f.stopped {
			if onboot != nil && strings.HasSuffix(path, fmt.Sprintf("/%d/config", id)) {
				cfg["onboot"] = onboot
			}
		}
		data(cfg)
	case strings.Contains(path, "/tasks/") && strings.HasSuffix(path, "/status"):
		data(map[string]any{"status": "stopped", "exitstatus": "OK"})
	case r.Method == "POST" || r.Method == "DELETE":
		data(testUPID)
	default:
		http.NotFound(w, r)
	}
}

func run(t *testing.T, f *fakePVE, srv *httptest.Server, args ...string) (string, int) {
	t.Helper()
	pve.PollInterval = 0
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	full := append([]string{"vm", "--host", srv.URL, "--token-id", "root@pam!t", "--token-secret", "s3cret", "--insecure"}, args...)
	code := Run(full)
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	return string(out), code
}

func newFake(t *testing.T) (*fakePVE, *httptest.Server) {
	f := &fakePVE{forms: map[string]string{}, backupConfig: "rootfs: local-lvm:vm-101-disk-0,size=8G\nscsi0: local-lvm:vm-100-disk-0,size=32G\n"}
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func TestListAndConfig(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "list", "--sort", "id", "-r")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if i, j := strings.Index(out, "1000"), strings.Index(out, "web"); i < 0 || j < 0 || i > j {
		t.Errorf("reverse numeric sort expected 1000 first:\n%s", out)
	}
	if !strings.Contains(out, "1h 1m") || !strings.Contains(out, "template") {
		t.Errorf("uptime or template missing:\n%s", out)
	}

	out, code = run(t, f, srv, "config", "show", "100")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, want := range []string{"General", "CPU / Memory", "2048 MiB (2.0 GiB)", "Disks", "Network"} {
		if !strings.Contains(out, want) {
			t.Errorf("config output misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "digest") {
		t.Error("digest should be hidden")
	}
}

func TestPowerCommands(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "start", "100.101")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !strings.Contains(out, "already running") || !strings.Contains(out, "started") {
		t.Errorf("start output:\n%s", out)
	}
	if f.forms["POST /nodes/pve1/lxc/101/status/start"] == "" && !contains(f.calls, "POST /nodes/pve1/lxc/101/status/start") {
		t.Errorf("101 not started: %v", f.calls)
	}

	_, code = run(t, f, srv, "stop", "web", "--force", "--timeout", "30s")
	if code != 0 {
		t.Fatal("stop failed")
	}
	form := f.forms["POST /nodes/pve1/qemu/100/status/shutdown"]
	if !strings.Contains(form, "forceStop=1") || !strings.Contains(form, "timeout=30") {
		t.Errorf("shutdown form %q", form)
	}

	_, code = run(t, f, srv, "stop", "999")
	if code != 2 {
		t.Errorf("unknown vmid should exit 2, got %d", code)
	}
}

func TestStartAtBoot(t *testing.T) {
	f, srv := newFake(t)
	f.stopped = map[int]any{201: 1, 202: 0, 203: nil, 204: "1"}
	started := func(id int) bool {
		return contains(f.calls, fmt.Sprintf("POST /nodes/pve1/qemu/%d/status/start", id))
	}

	out, code := run(t, f, srv, "start", "all", "--atboot")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for id, want := range map[int]bool{100: false, 201: true, 202: false, 203: false, 204: true, 1000: false} {
		if started(id) != want {
			t.Errorf("%d started = %v, want %v", id, !want, want)
		}
	}
	if contains(f.calls, "POST /nodes/pve1/lxc/101/status/start") {
		t.Error("101 has no onboot and should not start")
	}
	if !strings.Contains(out, "VM vm202:202 : start at boot is off") {
		t.Errorf("skip message missing:\n%s", out)
	}

	// Without all, nothing is even listed.
	f.calls = nil
	if _, code := run(t, f, srv, "start", "201", "--atboot"); code != 2 || len(f.calls) != 0 {
		t.Errorf("--atboot without all: exit %d, calls %v", code, f.calls)
	}

	// An unreadable config fails its guest only.
	f.calls, f.badConfig = nil, "201"
	out, code = run(t, f, srv, "start", "all", "--atboot")
	if code != 1 || started(201) || !started(204) || !strings.Contains(out, "read start at boot") {
		t.Errorf("unreadable config: exit %d, calls %v:\n%s", code, f.calls, out)
	}

	// Without --atboot, all still starts everything.
	f.calls, f.badConfig = nil, ""
	if _, code := run(t, f, srv, "start", "all"); code != 0 || !started(202) || !started(203) {
		t.Errorf("start all: exit %d, calls %v", code, f.calls)
	}
}

func TestCloneBackupDestroy(t *testing.T) {
	f, srv := newFake(t)

	if out, code := run(t, f, srv, "clone", "100", "--name", "web02", "--full"); code != 0 {
		t.Fatalf("clone exit %d: %s", code, out)
	}
	form := f.forms["POST /nodes/pve1/qemu/100/clone"]
	for _, want := range []string{"newid=102", "name=web02", "full=1"} {
		if !strings.Contains(form, want) {
			t.Errorf("clone form %q misses %s", form, want)
		}
	}
	if _, code := run(t, f, srv, "clone", "100", "101"); code != 2 {
		t.Error("clone to a used VMID should exit 2")
	}

	if out, code := run(t, f, srv, "backup", "100", "--storage", "pbs", "--mode", "snapshot"); code != 0 {
		t.Fatalf("backup exit %d: %s", code, out)
	}
	form = f.forms["POST /nodes/pve1/vzdump"]
	if !strings.Contains(form, "vmid=100") || !strings.Contains(form, "storage=pbs") {
		t.Errorf("vzdump form %q", form)
	}

	if _, code := run(t, f, srv, "destroy", "100", "--yes"); code != 2 {
		t.Error("destroying a running guest should exit 2")
	}
	if _, code := run(t, f, srv, "rm", "all", "--yes"); code != 2 {
		t.Error("destroy all should be refused")
	}
	if out, code := run(t, f, srv, "delete", "101", "--yes", "--purge"); code != 0 {
		t.Fatalf("destroy exit %d: %s", code, out)
	}
	if form := f.forms["DELETE /nodes/pve1/lxc/101"]; form != "purge=1" {
		t.Errorf("destroy query %q", form)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestNaturalLess(t *testing.T) {
	if !naturalLess("net2", "net10") || naturalLess("net10", "net2") {
		t.Error("natural order")
	}
}

func TestReorder(t *testing.T) {
	app := NewApp()
	got := strings.Join(Reorder(app, []string{"vm", "--host", "h", "stop", "100", "--timeout", "30s", "101", "-f"}), " ")
	want := "vm --host h stop --timeout 30s -f 100 101"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestAlloc(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "alloc")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	// 100 (2 vCPU, 2 GiB) + 101 (1 vCPU, 512 MiB); the template counts for disk only.
	// Every guest gets the fake config: one 32G disk on local-lvm, so 3 x 32 GiB.
	for _, want := range []string{"3 / 8", "2.5 GiB / 16.0 GiB", "96.0 GiB / 200 GiB", "local-lvm", "lvmthin"} {
		if !strings.Contains(out, want) {
			t.Errorf("alloc output misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "iso,backup") || strings.Contains(out, "\n  local ") {
		t.Errorf("a storage without guest disks is listed:\n%s", out)
	}

	out, code = run(t, f, srv, "alloc", "--running", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var rep AllocReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Total.CPU.Allocated != 2 || rep.Total.Guests != 1 {
		t.Errorf("running only: %+v", rep.Total)
	}

	out, _ = run(t, f, srv, "alloc", "--pool", "prod", "--json")
	_ = json.Unmarshal([]byte(out), &rep)
	if rep.Total.Guests != 2 {
		t.Errorf("pool prod: %+v", rep.Total)
	}

	if _, code := run(t, f, srv, "alloc", "--node", "nope"); code != 2 {
		t.Errorf("unknown node should exit 2, got %d", code)
	}
}

func TestAllocGuests(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "alloc", "--guests")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	// 100 has 2 of 8 threads and 2 of 16 GiB; 3 x 32 GiB of disk in total.
	for _, want := range []string{"web", "2  25%", "2.0 GiB  12%", "32.0 GiB", "local-lvm", "template", "3 guests", "96.0 GiB", "3 (1 running)", "3 / 8  38%"} {
		if !strings.Contains(out, want) {
			t.Errorf("alloc --guests output misses %q:\n%s", want, out)
		}
	}

	// A VMID alone shows only the guests; with -g the nodes are kept.
	if out, _ = run(t, f, srv, "alloc", "web"); strings.Contains(out, "running)") {
		t.Errorf("alloc web should not show the nodes:\n%s", out)
	}
	if out, _ = run(t, f, srv, "alloc", "web", "-g"); !strings.Contains(out, "1 (1 running)") {
		t.Errorf("alloc web -g should show the nodes:\n%s", out)
	}

	// A VMID or a name fills the guest details; flags may follow it.
	out, code = run(t, f, srv, "alloc", "web", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var rep AllocReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Guests) != 1 {
		t.Fatalf("one guest expected: %+v", rep.Guests)
	}
	g := rep.Guests[0]
	if g.VMID != 100 || g.CPU != 2 || g.Mem != 2<<30 || g.Disk != 32<<30 || len(g.Disks) != 1 || g.Disks[0].Key != "scsi0" {
		t.Errorf("guest 100: %+v", g)
	}

	if out, _ = run(t, f, srv, "alloc", "all", "--running"); strings.Contains(out, "db") || !strings.Contains(out, "web") {
		t.Errorf("--running should keep only web:\n%s", out)
	}
	if out, _ = run(t, f, srv, "alloc", "--json"); strings.Contains(out, `"guests": [`) {
		t.Errorf("guest details without --guests:\n%s", out)
	}
	if _, code = run(t, f, srv, "alloc", "999"); code != 2 {
		t.Errorf("unknown vmid should exit 2, got %d", code)
	}
}

// The warnings used to be dropped from the report.
func TestAllocUnreadableConfig(t *testing.T) {
	f, srv := newFake(t)
	f.badConfig = "101"
	for _, args := range [][]string{{"alloc"}, {"alloc", "--guests"}} {
		out, code := run(t, f, srv, args...)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		if !strings.Contains(out, "CT db:101: disks not counted") {
			t.Errorf("%v: warning missing:\n%s", args, out)
		}
		if len(args) > 1 && !strings.Contains(out, "?") {
			t.Errorf("unknown disk size should show ?:\n%s", out)
		}
	}
}

func TestStorageSummary(t *testing.T) {
	got := storageSummary([]DiskAlloc{{"scsi0", "lvm", 32 << 30}, {"scsi1", "nas", 8 << 30}, {"scsi2", "lvm", 32 << 30}})
	if want := "lvm 64.0 GiB, nas 8.0 GiB"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
