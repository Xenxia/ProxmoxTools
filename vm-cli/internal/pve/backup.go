package pve

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// BackupOptions are the vzdump options. Empty fields keep the node defaults
// (from /etc/vzdump.conf and the storage settings).
type BackupOptions struct {
	Storage   string // target storage, e.g. "local" or a PBS storage
	Mode      string // snapshot, suspend or stop
	Compress  string // 0, gzip, lzo, zstd
	Notes     string // notes template, e.g. "{{guestname}} before upgrade"
	Protected bool   // protect the backup from pruning
	BWLimit   int    // KiB/s
	DumpDir   string // write to a directory instead of a storage
}

// BackupParams builds the vzdump parameters (exported for tests).
func BackupParams(g Guest, o BackupOptions) (url.Values, error) {
	if o.Storage != "" && o.DumpDir != "" {
		return nil, fmt.Errorf("backup: use --storage or --dumpdir, not both")
	}
	switch o.Mode {
	case "", "snapshot", "suspend", "stop":
	default:
		return nil, fmt.Errorf("backup: --mode must be snapshot, suspend or stop")
	}
	p := url.Values{"vmid": {strconv.Itoa(g.VMID)}}
	set := func(k, v string) {
		if v != "" {
			p.Set(k, v)
		}
	}
	set("storage", o.Storage)
	set("mode", o.Mode)
	set("compress", o.Compress)
	set("notes-template", o.Notes)
	set("dumpdir", o.DumpDir)
	if o.Protected {
		p.Set("protected", "1")
	}
	if o.BWLimit > 0 {
		p.Set("bwlimit", strconv.Itoa(o.BWLimit))
	}
	return p, nil
}

// Backup starts vzdump for one guest on its node.
func (c *Client) Backup(ctx context.Context, g Guest, o BackupOptions) (string, error) {
	p, err := BackupParams(g, o)
	if err != nil {
		return "", err
	}
	return c.task(ctx, "POST", "/nodes/"+g.Node+"/vzdump", p)
}
