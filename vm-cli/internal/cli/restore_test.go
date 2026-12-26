package cli

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"vm-cli/internal/pve"
)

const (
	oldVM = "local:backup/vzdump-qemu-100-2026_01_01-02_00_00.vma.zst"
	newVM = "local:backup/vzdump-qemu-100-2026_01_02-02_00_00.vma.zst"
	ctBak = "local:backup/vzdump-lxc-101-2026_01_01-03_00_00.tar.zst"
)

func TestArchiveList(t *testing.T) {
	f, srv := newFake(t)
	for _, args := range [][]string{{"restore", "ls"}, {"restore", "show"}, {"backup", "ls"}, {"backup", "show"}} {
		out, code := run(t, f, srv, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		for _, want := range []string{oldVM, newVM, ctBak, "Storage", "web", "(deleted)", "[protected] before upgrade", "4 backups, 3.0 GiB"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v misses %q:\n%s", args, want, out)
			}
		}
		if strings.Index(out, newVM) > strings.Index(out, oldVM) {
			t.Errorf("newest first expected:\n%s", out)
		}
	}

	cases := []struct {
		args []string
		want []int
	}{
		{[]string{"100"}, []int{100, 100}},
		{[]string{"web", "--storage", "local"}, []int{100, 100}},
		{[]string{"900"}, []int{900}}, // deleted guest
		{[]string{"101-950"}, []int{101, 900}},
		{[]string{"--type", "ct"}, []int{101}},
		{[]string{"555"}, []int{}},
		{[]string{"--storage", "local-lvm"}, []int{}},
	}
	for _, tc := range cases {
		out, code := run(t, f, srv, append([]string{"backup", "ls", "--json"}, tc.args...)...)
		var list []pve.Archive
		if err := json.Unmarshal([]byte(out), &list); code != 0 || err != nil {
			t.Fatalf("%v: exit %d, %v: %s", tc.args, code, err, out)
		}
		ids := []int{}
		for _, a := range list {
			ids = append(ids, a.VMID)
		}
		if !reflect.DeepEqual(ids, tc.want) {
			t.Errorf("%v: got %v want %v", tc.args, ids, tc.want)
		}
	}
	for _, args := range [][]string{{"nope"}, {"--storage", "nope"}, {"--node", "nope"}, {"--type", "nope"}} {
		if _, code := run(t, f, srv, append([]string{"backup", "ls"}, args...)...); code != 2 {
			t.Errorf("ls %v: exit %d, want 2", args, code)
		}
	}
}

func TestRestore(t *testing.T) {
	const qemu, lxc = "POST /nodes/pve1/qemu", "POST /nodes/pve1/lxc"
	keys := filepath.Join(t.TempDir(), "id.pub")
	if err := os.WriteFile(keys, []byte("ssh-ed25519 AAAA me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		call string
		want url.Values
	}{
		{"latest over the existing CT", []string{"101", "--force"}, lxc,
			url.Values{"vmid": {"101"}, "ostemplate": {ctBak}, "restore": {"1"}, "force": {"1"}, "storage": {"local-lvm"}}},
		{"latest of another guest, changed", []string{"120", "--from", "web", "name=web-test", "memory=2048", "--unique", "--start", "-s", "local-lvm", "--bwlimit", "0"}, qemu,
			url.Values{"vmid": {"120"}, "archive": {newVM}, "unique": {"1"}, "start": {"1"}, "storage": {"local-lvm"}, "bwlimit": {"0"}, "name": {"web-test"}, "memory": {"2048"}}},
		{"deleted guest", []string{"900", "--pool", "prod", "--ha-managed", "--live-restore"}, qemu,
			url.Values{"vmid": {"900"}, "archive": {"local:backup/vzdump-qemu-900-2026_01_01-04_00_00.vma.zst"}, "pool": {"prod"}, "ha-managed": {"1"}, "live-restore": {"1"}}},
		{"volume", []string{"120", oldVM}, qemu, url.Values{"vmid": {"120"}, "archive": {oldVM}}},
		{"file name", []string{"120", strings.TrimPrefix(oldVM, "local:backup/")}, qemu, url.Values{"vmid": {"120"}, "archive": {oldVM}}},
		{"path", []string{"120", "/mnt/usb/vzdump-qemu-7.vma"}, qemu, url.Values{"vmid": {"120"}, "archive": {"/mnt/usb/vzdump-qemu-7.vma"}}},
		{"container options", []string{"121", ctBak, "--ignore-unpack-errors", "--allow-identity-mismatch", "--password", "s3cret", "--ssh-public-keys", keys, "rootfs=local-lvm:8", "mp0=local-lvm:4,mp=/data", "unprivileged=1"}, lxc,
			url.Values{"vmid": {"121"}, "ostemplate": {ctBak}, "restore": {"1"}, "ignore-unpack-errors": {"1"}, "allow-identity-mismatch": {"1"}, "password": {"s3cret"}, "ssh-public-keys": {"ssh-ed25519 AAAA me\n"},
				"rootfs": {"local-lvm:8"}, "mp0": {"local-lvm:4,mp=/data"}, "unprivileged": {"1"}}},
	}
	for _, tc := range cases {
		f, srv := newFake(t)
		out, code := run(t, f, srv, append([]string{"restore"}, tc.args...)...)
		if code != 0 {
			t.Errorf("%s: exit %d: %s", tc.name, code, out)
			continue
		}
		if got := form(t, f, tc.call); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %v\nwant %v", tc.name, got, tc.want)
		}
	}
}

func TestRestoreRefused(t *testing.T) {
	f, srv := newFake(t)
	for _, args := range [][]string{
		{},
		{"100", "--force"},               // running
		{"101"},                          // exists, no terminal to confirm
		{"101", oldVM, "--force"},        // VM backup over a CT
		{"120"},                          // no backup
		{"120", "local:backup/nope.vma"}, // unknown volume
		{"120", "nas:backup/x.vma"},      // unknown storage
		{"120", oldVM, "--from", "100"},
		{"120", oldVM, "--type", "ct"},
		{"120", "/mnt/x.vma"}, // type unknown
		{"120", "-", "--type", "vm"},
		{"120", oldVM, "scsi0=local-lvm:8"},
		{"120", oldVM, "nope=1"},
		{"120", oldVM, "--password", "s3cret"},
		{"121", ctBak, "--live-restore"},
		{"121", ctBak, "mp0=local-lvm:4,mp=/data"},
		{"99", oldVM},
	} {
		if out, code := run(t, f, srv, append([]string{"restore"}, args...)...); code != 2 {
			t.Errorf("restore %v: exit %d, want 2: %s", args, code, out)
		}
	}
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("a refused restore must change nothing: %s", c)
		}
	}
}

func TestRestoreStorage(t *testing.T) {
	const vmDisk, ctDisk = "scsi0: %s:vm-100-disk-0,size=32G\n", "rootfs: %s:vm-101-disk-0,size=8G\n"
	on := func(line, storage string) string { return strings.Replace(line, "%s", storage, 1) }
	cases := []struct {
		name, config string
		args         []string
		code         int
		storage      string // sent to Proxmox
		shown        string
	}{
		{"VM on its original storage", on(vmDisk, "vms"), []string{"120", oldVM}, 0, "", "storage vms (original)"},
		{"CT on its original storage", on(ctDisk, "local-lvm"), []string{"121", ctBak}, 0, "local-lvm", "storage local-lvm (original)"},
		{"VM, storage gone, two possible", on(vmDisk, "old"), []string{"120", oldVM}, 2, "", ""},
		{"CT, storage without rootdir, one possible", on(ctDisk, "vms"), []string{"121", ctBak}, 0, "local-lvm", "storage local-lvm,"},
		{"storage not available", on(vmDisk, "down"), []string{"120", oldVM}, 2, "", ""},
		{"unreadable backup config", "", []string{"121", ctBak}, 0, "local-lvm", "storage local-lvm,"},
		{"VM without disk", "memory: 512\n", []string{"120", oldVM}, 0, "", "no disk"},
		{"given", on(vmDisk, "old"), []string{"120", oldVM, "-s", "vms"}, 0, "vms", "storage vms,"},
		{"given, wrong content", on(vmDisk, "vms"), []string{"120", oldVM, "-s", "local"}, 2, "", ""},
		{"given, VM only", on(ctDisk, "local-lvm"), []string{"121", ctBak, "-s", "vms"}, 2, "", ""},
		{"given, unknown", on(vmDisk, "vms"), []string{"120", oldVM, "-s", "nope"}, 2, "", ""},
		{"rootfs names the storage", on(ctDisk, "old"), []string{"121", ctBak, "rootfs=local-lvm:8", "mp0=/srv,mp=/data"}, 0, "", "storage local-lvm,"},
		{"rootfs on a wrong storage", on(ctDisk, "local-lvm"), []string{"121", ctBak, "rootfs=local:8"}, 2, "", ""},
		{"rootfs size alone", on(ctDisk, "local-lvm"), []string{"121", ctBak, "rootfs=8"}, 0, "local-lvm", "storage local-lvm (original)"},
	}
	for _, tc := range cases {
		f, srv := newFake(t)
		f.backupConfig = tc.config
		out, code := run(t, f, srv, append([]string{"restore"}, tc.args...)...)
		if code != tc.code {
			t.Errorf("%s: exit %d want %d: %s", tc.name, code, tc.code, out)
			continue
		}
		call := "POST /nodes/pve1/qemu"
		if tc.args[0] == "121" {
			call = "POST /nodes/pve1/lxc"
		}
		if code != 0 {
			if contains(f.calls, call) {
				t.Errorf("%s: must not restore", tc.name)
			}
			continue
		}
		if got := form(t, f, call).Get("storage"); got != tc.storage {
			t.Errorf("%s: storage %q want %q", tc.name, got, tc.storage)
		}
		if !strings.Contains(out, tc.shown) {
			t.Errorf("%s: output misses %q: %s", tc.name, tc.shown, out)
		}
	}
}

func TestPickStorage(t *testing.T) {
	list := []pve.NodeStorage{{Storage: "local-lvm"}, {Storage: "nas"}}
	for in, want := range map[string]string{"1": "local-lvm", "2": "nas", "nas": "nas", "0": "", "3": "", "x": ""} {
		if got := pickStorage(list, in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
