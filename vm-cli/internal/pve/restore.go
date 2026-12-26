package pve

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
)

// RestoreOptions are the options of qmrestore and 'pct restore'. Empty fields
// are not sent.
type RestoreOptions struct {
	VMID    int
	Type    GuestType
	Node    string
	Archive string // volume id, path on the node, or "-" for stdin (RestoreCommand)

	Storage               string // Proxmox default: the original storage (VM), local (CT)
	Force                 bool   // overwrite the existing guest
	Unique                bool   // new MAC addresses and guest uid
	AllowIdentityMismatch bool   // overwrite a guest that has another uid
	Pool                  string
	BWLimit               *int // KiB/s, 0 = no limit
	Start                 bool
	HAManaged             bool

	LiveRestore bool // VM only

	IgnoreUnpackErrors bool   // CT only
	Password           string // CT only
	SSHKeys            string // CT only

	// Set overrides parameters of the saved configuration.
	Set map[string]string
}

// RestoreParams builds the request parameters (exported for tests).
func RestoreParams(o RestoreOptions) (url.Values, error) {
	if o.VMID <= 0 || o.Archive == "" {
		return nil, fmt.Errorf("restore: missing VMID or backup")
	}
	p := url.Values{}
	for k, v := range o.Set {
		p.Set(k, v)
	}
	p.Set("vmid", strconv.Itoa(o.VMID))
	str := func(k, v string) {
		if v != "" {
			p.Set(k, v)
		}
	}
	on := func(k string, v bool) {
		if v {
			p.Set(k, "1")
		}
	}
	switch o.Type {
	case QEMU:
		if o.IgnoreUnpackErrors || o.Password != "" || o.SSHKeys != "" {
			return nil, fmt.Errorf("restore: --ignore-unpack-errors, --password and --ssh-public-keys only apply to containers")
		}
		p.Set("archive", o.Archive)
		on("live-restore", o.LiveRestore)
	case LXC:
		if o.LiveRestore {
			return nil, fmt.Errorf("restore: --live-restore only applies to VMs")
		}
		p.Set("ostemplate", o.Archive)
		p.Set("restore", "1")
		on("ignore-unpack-errors", o.IgnoreUnpackErrors)
		str("password", o.Password)
		str("ssh-public-keys", o.SSHKeys)
	default:
		return nil, fmt.Errorf("restore: unknown guest type %q", o.Type)
	}
	str("storage", o.Storage)
	str("pool", o.Pool)
	on("force", o.Force)
	on("unique", o.Unique)
	on("allow-identity-mismatch", o.AllowIdentityMismatch)
	on("start", o.Start)
	on("ha-managed", o.HAManaged)
	if o.BWLimit != nil {
		if *o.BWLimit < 0 {
			return nil, fmt.Errorf("restore: --bwlimit cannot be negative")
		}
		p.Set("bwlimit", strconv.Itoa(*o.BWLimit))
	}
	return p, nil
}

// Restore creates or overwrites a guest from a backup, on o.Node.
func (c *Client) Restore(ctx context.Context, o RestoreOptions) (string, error) {
	p, err := RestoreParams(o)
	if err != nil {
		return "", err
	}
	return c.task(ctx, "POST", "/nodes/"+o.Node+"/"+string(o.Type), p)
}

// RestoreCommand is the qmrestore or pct command line that does the same
// restore. The API cannot read a backup from stdin, these commands can.
// o.SSHKeys is then the path of the key file.
func RestoreCommand(o RestoreOptions) ([]string, error) {
	p, err := RestoreParams(o)
	if err != nil {
		return nil, err
	}
	id := strconv.Itoa(o.VMID)
	args := []string{"qmrestore", o.Archive, id}
	if o.Type == LXC {
		args = []string{"pct", "restore", id, o.Archive}
	}
	keys := make([]string, 0, len(p))
	for k := range p {
		switch k {
		case "vmid", "archive", "ostemplate", "restore":
		default:
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--"+k, p.Get(k))
	}
	return args, nil
}
