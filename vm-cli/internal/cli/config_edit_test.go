package cli

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"vm-cli/internal/pve"
)

func form(t *testing.T, f *fakePVE, call string) url.Values {
	t.Helper()
	v, err := url.ParseQuery(f.forms[call])
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigSet(t *testing.T) {
	const post = "POST /nodes/pve1/qemu/100/config"
	f, srv := newFake(t)
	out, code := run(t, f, srv, "config", "set", "100", "cores=4", "net0.tag=20", "scsi0.size=+10G", "--timeout", "30s")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	want := url.Values{"cores": {"4"}, "net0": {"virtio=AA:BB,bridge=vmbr0,tag=20"}, "digest": {"abc"}}
	if got := form(t, f, post); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if got := form(t, f, "PUT /nodes/pve1/qemu/100/resize"); got.Get("disk") != "scsi0" || got.Get("size") != "+10G" {
		t.Errorf("resize %v", got)
	}
	// 100 is running: cores is pending, name is not.
	if !strings.Contains(out, "after the next stop and start: cores, net0") {
		t.Errorf("pending changes missing:\n%s", out)
	}

	// A container is updated with PUT, without a task.
	if out, code = run(t, f, srv, "config", "set", "101", "swap=512"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got := form(t, f, "PUT /nodes/pve1/lxc/101/config"); got.Get("swap") != "512" {
		t.Errorf("container form %v", got)
	}

	f.calls = nil
	for _, args := range [][]string{
		{"100"}, {"100", "cores"}, {"100", "cores="}, {"100", "nope=1"}, {"100", "swap=512"}, {"101", "sockets=2"},
		{"100", "net=virtio"}, {"100", "net32=virtio"}, {"100", "net5.tag=1"}, {"100", "lock=backup"}, {"100", "unused0=x"},
		{"100", "cores=4", "nope=1"},
	} {
		if _, code := run(t, f, srv, append([]string{"config", "set"}, args...)...); code != 2 {
			t.Errorf("set %v: exit %d, want 2", args, code)
		}
	}
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("a refused command must change nothing: %s", c)
		}
	}
}

func TestConfigAdd(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "config", "add", "100", "scsi=local-lvm:32", "scsi=local-lvm:8,ssd=1", "net3=e1000,bridge=vmbr1", "numa=cpus=0-1")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	want := url.Values{"scsi1": {"local-lvm:32"}, "scsi2": {"local-lvm:8,ssd=1"}, "net3": {"e1000,bridge=vmbr1"}, "numa0": {"cpus=0-1"}, "digest": {"abc"}}
	if got := form(t, f, "POST /nodes/pve1/qemu/100/config"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}

	if out, code = run(t, f, srv, "config", "add", "101", "net=bridge=vmbr0,ip=dhcp", "mp=local-lvm:8,mp=/data"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	got := form(t, f, "PUT /nodes/pve1/lxc/101/config")
	if got.Get("net1") != "name=eth1,bridge=vmbr0,ip=dhcp" || got.Get("mp0") != "local-lvm:8,mp=/data" {
		t.Errorf("container form %v", got)
	}

	for _, args := range [][]string{{"100", "net0=virtio"}, {"100", "cores=4"}, {"100", "mp=x"}, {"101", "scsi=x"}} {
		if _, code := run(t, f, srv, append([]string{"config", "add"}, args...)...); code != 2 {
			t.Errorf("add %v: exit %d, want 2", args, code)
		}
	}
}

func TestConfigDelete(t *testing.T) {
	f, srv := newFake(t)
	out, code := run(t, f, srv, "config", "delete", "100", "cores", "scsi0", "net0.bridge")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	want := url.Values{"delete": {"cores,scsi0"}, "net0": {"virtio=AA:BB"}, "digest": {"abc"}}
	if got := form(t, f, "POST /nodes/pve1/qemu/100/config"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	for _, args := range [][]string{{"net1"}, {"net0.tag"}, {"net0", "net0.bridge", "nope"}, {"net0.bridge", "net0"}, {"digest"}} {
		if _, code := run(t, f, srv, append([]string{"config", "delete", "100"}, args...)...); code != 2 {
			t.Errorf("delete %v: exit %d, want 2", args, code)
		}
	}
}

// Deleting an unused disk loses its data.
func TestPlanDeleteUnused(t *testing.T) {
	p, err := planDelete(pve.QEMU, map[string]any{"unused0": "lvm:disk", "scsi0": "lvm:disk2"}, []string{"scsi0", "unused0"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.erase, []string{"unused0"}) || !reflect.DeepEqual(p.del, []string{"scsi0", "unused0"}) {
		t.Errorf("%+v", p)
	}
}

func TestSetOption(t *testing.T) {
	const nic = "virtio=AA:BB:CC:DD:EE:FF,bridge=vmbr0"
	cases := []struct{ key, value, opt, v, want string }{
		{"net0", nic, "tag", "5", nic + ",tag=5"},
		{"net0", nic + ",tag=5", "tag", "6", nic + ",tag=6"},
		{"net0", nic, "model", "e1000", "e1000=AA:BB:CC:DD:EE:FF,bridge=vmbr0"},
		{"net0", nic, "macaddr", "11:22:33:44:55:66", "virtio=11:22:33:44:55:66,bridge=vmbr0"},
		{"net0", "virtio,bridge=vmbr0", "model", "e1000", "e1000,bridge=vmbr0"},
		{"cpu", "host,flags=+aes", "cputype", "kvm64", "cputype=kvm64,flags=+aes"},
		{"agent", "1", "fstrim_cloned_disks", "1", "1,fstrim_cloned_disks=1"},
		{"startup", "", "order", "1", "order=1"},
	}
	for _, c := range cases {
		p, _, err := findParam(pve.QEMU, c.key)
		if err != nil {
			t.Fatal(err)
		}
		if got := setOption(p, c.value, c.opt, c.v); got != c.want {
			t.Errorf("%s.%s: got %q want %q", c.key, c.opt, got, c.want)
		}
	}
}

func TestEncodeSSHKeys(t *testing.T) {
	if got := encodeValue("sshkeys", "ssh-ed25519 AA+/ me@pc\n"); got != "ssh-ed25519%20AA%2B%2F%20me%40pc" {
		t.Errorf("got %q", got)
	}
	if got := encodeValue("description", "a b"); got != "a b" {
		t.Errorf("got %q", got)
	}
}

func TestReorderSubcommand(t *testing.T) {
	got := strings.Join(Reorder(NewApp(), []string{"vm", "config", "show", "100", "--snapshot", "s1", "--json"}), " ")
	if want := "vm config show --snapshot s1 --json 100"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
