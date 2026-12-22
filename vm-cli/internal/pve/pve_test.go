package pve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fake records calls and answers from a table keyed by "METHOD path".
type fake struct {
	calls   []string
	params  []url.Values
	answers map[string]string
}

func (f *fake) Local() bool { return true }

func (f *fake) Do(_ context.Context, method, path string, p url.Values) (json.RawMessage, error) {
	key := method + " " + path
	f.calls = append(f.calls, key)
	f.params = append(f.params, p)
	if a, ok := f.answers[key]; ok {
		if strings.HasPrefix(a, "ERR ") {
			return nil, fmt.Errorf("%s", a[4:])
		}
		return json.RawMessage(a), nil
	}
	return nil, fmt.Errorf("unexpected call %s", key)
}

const upid = "UPID:pve1:0001:0002:0003:qmstart:100:root@pam:"

func TestParsePveshOutput(t *testing.T) {
	cases := map[string]string{
		`[{"vmid":100}]`: `[{"vmid":100}]`,
		"virtio0: successfully created disk 'x'\n\"" + upid + "\"\n": `"` + upid + `"`,
		"": "",
	}
	for in, want := range cases {
		got, err := ParsePveshOutput([]byte(in))
		if err != nil || string(got) != want {
			t.Errorf("ParsePveshOutput(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParsePveshOutput([]byte("not json")); err == nil {
		t.Error("expected an error for non-JSON output")
	}
}

func TestPveshArgs(t *testing.T) {
	got, err := Pvesh{}.Args("POST", "/nodes/pve1/qemu/100/status/shutdown", url.Values{"timeout": {"30"}, "forceStop": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "/nodes/pve1/qemu/100/status/shutdown", "--output-format", "json", "--forceStop", "1", "--timeout", "30"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if _, err := (Pvesh{}).Args("PATCH", "/", nil); err == nil {
		t.Error("expected an error for an unknown method")
	}
}

func TestGuestsSortedNumerically(t *testing.T) {
	f := &fake{answers: map[string]string{
		"GET /cluster/resources": `[
			{"vmid":1000,"name":"big","node":"pve1","type":"qemu","status":"stopped"},
			{"vmid":200,"name":"ct","node":"pve2","type":"lxc","status":"running","uptime":90,"template":0},
			{"vmid":99,"name":"tpl","node":"pve1","type":"qemu","status":"stopped","template":"1"}]`,
	}}
	gs, err := New(f).Guests(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, g := range gs {
		ids = append(ids, g.VMID)
	}
	if !reflect.DeepEqual(ids, []int{99, 200, 1000}) {
		t.Errorf("order %v", ids)
	}
	if !gs[0].IsTemplate() || gs[1].IsTemplate() {
		t.Error("template flag not decoded")
	}
	if f.params[0].Get("type") != "vm" {
		t.Error("missing type=vm filter")
	}
}

func TestShutdownUsesForceStop(t *testing.T) {
	g := Guest{VMID: 100, Node: "pve1", Type: QEMU}
	f := &fake{answers: map[string]string{"POST /nodes/pve1/qemu/100/status/shutdown": `"` + upid + `"`}}
	if _, err := New(f).Shutdown(context.Background(), g, 30*time.Second, true); err != nil {
		t.Fatal(err)
	}
	p := f.params[0]
	if p.Get("forceStop") != "1" || p.Get("timeout") != "30" {
		t.Errorf("params %v", p)
	}
}

func TestDestroy(t *testing.T) {
	g := Guest{VMID: 105, Node: "pve2", Type: LXC}
	f := &fake{answers: map[string]string{"DELETE /nodes/pve2/lxc/105": `"` + upid + `"`}}
	if _, err := New(f).Destroy(context.Background(), g, DestroyOptions{Purge: true}); err != nil {
		t.Fatal(err)
	}
	if f.params[0].Get("purge") != "1" || f.params[0].Has("destroy-unreferenced-disks") {
		t.Errorf("params %v", f.params[0])
	}
}

func TestCloneParams(t *testing.T) {
	vm := Guest{VMID: 100, Type: QEMU}
	ct := Guest{VMID: 101, Type: LXC}

	p, err := CloneParams(vm, CloneOptions{NewID: 120, Name: "web02", Full: true, Format: "qcow2"})
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"newid": {"120"}, "name": {"web02"}, "full": {"1"}, "format": {"qcow2"}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("vm params %v", p)
	}

	p, _ = CloneParams(ct, CloneOptions{NewID: 121, Name: "ct02"})
	if p.Get("hostname") != "ct02" || p.Has("name") {
		t.Errorf("ct params %v", p)
	}
	if _, err := CloneParams(ct, CloneOptions{NewID: 121, Format: "raw"}); err == nil {
		t.Error("format on a container should fail")
	}
	if _, err := CloneParams(vm, CloneOptions{}); err == nil {
		t.Error("missing newid should fail")
	}
}

func TestBackupParams(t *testing.T) {
	g := Guest{VMID: 100, Node: "pve1"}
	p, err := BackupParams(g, BackupOptions{Storage: "pbs", Mode: "snapshot", Notes: "{{guestname}}", Protected: true})
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"vmid": {"100"}, "storage": {"pbs"}, "mode": {"snapshot"}, "notes-template": {"{{guestname}}"}, "protected": {"1"}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("params %v", p)
	}
	if _, err := BackupParams(g, BackupOptions{Mode: "fast"}); err == nil {
		t.Error("bad mode should fail")
	}
	if _, err := BackupParams(g, BackupOptions{Storage: "a", DumpDir: "/b"}); err == nil {
		t.Error("storage + dumpdir should fail")
	}
}

func TestWaitTask(t *testing.T) {
	PollInterval = time.Millisecond
	status := "GET /nodes/pve1/tasks/" + upid + "/status"
	logPath := "GET /nodes/pve1/tasks/" + upid + "/log"

	f := &fake{answers: map[string]string{status: `{"status":"stopped","exitstatus":"OK"}`}}
	if w, err := New(f).WaitTask(context.Background(), upid); err != nil || w != "" {
		t.Errorf("OK task: %q %v", w, err)
	}

	f = &fake{answers: map[string]string{status: `{"status":"stopped","exitstatus":"WARNINGS: 2"}`}}
	if w, err := New(f).WaitTask(context.Background(), upid); err != nil || w != "WARNINGS: 2" {
		t.Errorf("warning task: %q %v", w, err)
	}

	f = &fake{answers: map[string]string{
		status:  `{"status":"stopped","exitstatus":"can't lock file"}`,
		logPath: `[{"n":1,"t":"starting"},{"n":2,"t":"trying to acquire lock..."},{"n":3,"t":"TASK ERROR: can't lock file"}]`,
	}}
	_, err := New(f).WaitTask(context.Background(), upid)
	if err == nil || !strings.Contains(err.Error(), "can't lock file") || !strings.Contains(err.Error(), "acquire lock") {
		t.Errorf("failed task error: %v", err)
	}

	f = &fake{answers: map[string]string{status: `{"status":"running"}`}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := New(f).WaitTask(ctx, upid); err == nil {
		t.Error("expected a timeout")
	}
}

func TestNodeOfUPID(t *testing.T) {
	if n := NodeOfUPID(upid); n != "pve1" {
		t.Errorf("got %q", n)
	}
	if n := NodeOfUPID("garbage"); n != "" {
		t.Errorf("got %q", n)
	}
}

func TestNewHTTP(t *testing.T) {
	h, err := NewHTTP("pve.lan", "root@pam!cli", "secret", false)
	if err != nil {
		t.Fatal(err)
	}
	if h.BaseURL != "https://pve.lan:8006" {
		t.Errorf("base %s", h.BaseURL)
	}
	if _, err := NewHTTP("pve.lan", "", "", false); err == nil {
		t.Error("missing token should fail")
	}
}

func TestDisks(t *testing.T) {
	cfg := map[string]any{
		"scsi0":    "local-lvm:vm-100-disk-0,iothread=1,size=32G",
		"scsi1":    "ceph:vm-100-disk-1,size=1T",
		"ide2":     "local:iso/debian.iso,media=cdrom,size=600M",
		"ide0":     "none,media=cdrom",
		"efidisk0": "local-lvm:vm-100-disk-2,efitype=4m,size=4M",
		"mp0":      "/mnt/host,mp=/data",
		"unused0":  "local-lvm:vm-100-disk-3",
		"net0":     "virtio=AA:BB,bridge=vmbr0",
		"memory":   2048.0,
	}
	got := Disks(cfg)
	want := []Disk{
		{"efidisk0", "local-lvm", 4 << 20},
		{"scsi0", "local-lvm", 32 << 30},
		{"scsi1", "ceph", 1 << 40},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"32G": 32 << 30, "512M": 512 << 20, "1.5T": 3 << 39, "1024": 1024, "": 0, "abc": 0}
	for in, want := range cases {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d want %d", in, got, want)
		}
	}
}

// A container update prints progress lines and no result.
func TestPveshPutWithoutResult(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "pvesh")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'Logical volume created.'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if raw, err := (Pvesh{Bin: bin}).Do(context.Background(), "PUT", "/x", nil); err != nil || raw != nil {
		t.Errorf("PUT: %q %v", raw, err)
	}
	if _, err := (Pvesh{Bin: bin}).Do(context.Background(), "GET", "/x", nil); err == nil {
		t.Error("GET without JSON should fail")
	}
}
