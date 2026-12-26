package pve

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestArchivesCluster(t *testing.T) {
	f := &fake{answers: map[string]string{
		"GET /nodes/pve1/storage/local/content": `[{"volid":"local:backup/vzdump-qemu-100-a.vma","vmid":100,"ctime":10,"size":1}]`,
		"GET /nodes/pve2/storage/local/content": `ERR mount failed`,
		"GET /nodes/pve1/storage/pbs/content": `[{"volid":"pbs:backup/ct/100/2026-01-01T00:00:00Z","vmid":100,"ctime":20,"size":1,
			"encrypted":"aa:bb","protected":true,"verification":{"state":"ok","upid":"x"}}]`,
	}}
	b := &resources{fake: f}
	list, warnings, err := New(b).Archives(context.Background(), ArchiveFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("a shared storage must be read once: %+v", list)
	}
	pbs := list[0]
	if pbs.Type != LXC || !pbs.Shared || !pbs.Encrypted || !pbs.Protected || pbs.Verified != "ok" || !reflect.DeepEqual(pbs.Nodes, []string{"pve1", "pve2"}) {
		t.Errorf("pbs backup: %+v", pbs)
	}
	if list[1].Type != QEMU || list[1].OnNode("pve2") {
		t.Errorf("local backup: %+v", list[1])
	}
	if len(warnings) != 2 || !strings.Contains(strings.Join(warnings, "\n"), "mount failed") || !strings.Contains(strings.Join(warnings, "\n"), "pve3 is offline") {
		t.Errorf("warnings: %v", warnings)
	}

	if _, _, err := New(b).Archives(context.Background(), ArchiveFilter{Storage: "nope"}); err == nil {
		t.Error("unknown storage should fail")
	}
	if _, _, err := New(b).Archives(context.Background(), ArchiveFilter{Node: "nope"}); err == nil {
		t.Error("unknown node should fail")
	}
}

func TestRestoreCommand(t *testing.T) {
	limit := 100
	got, err := RestoreCommand(RestoreOptions{VMID: 120, Type: QEMU, Archive: "-", Force: true, BWLimit: &limit})
	if want := "qmrestore - 120 --bwlimit 100 --force 1"; err != nil || strings.Join(got, " ") != want {
		t.Errorf("got %v, %v want %s", got, err, want)
	}
	got, err = RestoreCommand(RestoreOptions{VMID: 121, Type: LXC, Archive: "-", Set: map[string]string{"rootfs": "local-lvm:8"}})
	if want := "pct restore 121 - --rootfs local-lvm:8"; err != nil || strings.Join(got, " ") != want {
		t.Errorf("got %v, %v want %s", got, err, want)
	}
}

// resources answers /cluster/resources by type, behind a lock since the
// storages are read in parallel.
type resources struct {
	mu sync.Mutex
	*fake
}

func (r *resources) Do(ctx context.Context, method, path string, p url.Values) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case path == "/cluster/resources" && p.Get("type") == "node":
		return json.RawMessage(`[{"node":"pve1","status":"online"},{"node":"pve2","status":"online"},{"node":"pve3","status":"offline"}]`), nil
	case path == "/cluster/resources":
		return json.RawMessage(`[
			{"storage":"local","node":"pve1","content":"backup,iso"},{"storage":"local","node":"pve2","content":"backup,iso"},{"storage":"local","node":"pve3","content":"backup,iso"},
			{"storage":"pbs","node":"pve1","content":"backup","shared":1},{"storage":"pbs","node":"pve2","content":"backup","shared":1},{"storage":"pbs","node":"pve3","content":"backup","shared":1},
			{"storage":"local-lvm","node":"pve1","content":"images"}]`), nil
	}
	return r.fake.Do(ctx, method, path, p)
}

func TestParseGuestConfig(t *testing.T) {
	got := Disks(parseGuestConfig("#note: x\nscsi0: lvm:vm-1-disk-0,size=8G\nscsi1: nas:vm-1-disk-1,backup=0,size=8G\n" +
		"ide2: local:iso/a.iso,media=cdrom,size=1G\n#qmdump#map:scsi0:drive-scsi0:lvm:raw:\n\n[snap]\nscsi0: old:vm-1-disk-0,size=8G\n"))
	if want := []Disk{{"scsi0", "lvm", 8 << 30}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
}
