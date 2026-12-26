package pve

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// GuestType is "qemu" (VM) or "lxc" (container).
type GuestType string

const (
	QEMU GuestType = "qemu"
	LXC  GuestType = "lxc"
)

// Short is the label shown to users: VM or CT.
func (t GuestType) Short() string {
	if t == LXC {
		return "CT"
	}
	return "VM"
}

// Guest is a VM or container as listed by /cluster/resources.
type Guest struct {
	VMID     int       `json:"vmid"`
	Name     string    `json:"name"`
	Node     string    `json:"node"`
	Type     GuestType `json:"type"`
	Status   string    `json:"status"`
	Uptime   int64     `json:"uptime"`
	CPU      float64   `json:"cpu"`
	MaxCPU   float64   `json:"maxcpu"`
	Mem      int64     `json:"mem"`
	MaxMem   int64     `json:"maxmem"`
	Template flexInt   `json:"template"`
	Tags     string    `json:"tags"`
	Lock     string    `json:"lock"`
	Pool     string    `json:"pool"`
	MaxDisk  int64     `json:"maxdisk"`
}

// IsTemplate reports whether the guest is a template.
func (g Guest) IsTemplate() bool { return g.Template == 1 }

// Running reports whether the guest is running.
func (g Guest) Running() bool { return g.Status == "running" }

// Label is "name:vmid", used in progress lines.
func (g Guest) Label() string { return fmt.Sprintf("%s %s:%d", g.Type.Short(), g.Name, g.VMID) }

func (g Guest) path() string {
	return fmt.Sprintf("/nodes/%s/%s/%d", g.Node, g.Type, g.VMID)
}

// Guests lists every VM and container of the cluster (or the single node),
// sorted by VMID. One call instead of one per node and type.
func (c *Client) Guests(ctx context.Context) ([]Guest, error) {
	var all []Guest
	if err := c.get(ctx, "/cluster/resources", url.Values{"type": {"vm"}}, &all); err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].VMID < all[j].VMID })
	return all, nil
}

// Status reads the current status ("running", "stopped", ...) of a guest.
func (c *Client) Status(ctx context.Context, g Guest) (string, error) {
	var st struct {
		Status string `json:"status"`
	}
	err := c.get(ctx, g.path()+"/status/current", nil, &st)
	return st.Status, err
}

// OnBoot reports whether the "Start at boot" option of a guest is on.
// Proxmox leaves the key out of the configuration when it was never set.
func (c *Client) OnBoot(ctx context.Context, g Guest) (bool, error) {
	var cfg struct {
		OnBoot flexInt `json:"onboot"`
	}
	if err := c.get(ctx, g.path()+"/config", nil, &cfg); err != nil {
		return false, fmt.Errorf("read start at boot: %w", err)
	}
	return cfg.OnBoot == 1, nil
}

// Start starts a guest and returns the task id.
func (c *Client) Start(ctx context.Context, g Guest) (string, error) {
	return c.task(ctx, "POST", g.path()+"/status/start", nil)
}

// Shutdown asks the guest OS to shut down. With force, Proxmox kills the
// guest when the timeout expires.
func (c *Client) Shutdown(ctx context.Context, g Guest, timeout time.Duration, force bool) (string, error) {
	p := url.Values{"forceStop": {boolParam(force)}}
	if timeout > 0 {
		p.Set("timeout", strconv.Itoa(int(timeout.Seconds())))
	}
	return c.task(ctx, "POST", g.path()+"/status/shutdown", p)
}

// Stop kills the guest immediately (like pulling the power cord).
func (c *Client) Stop(ctx context.Context, g Guest) (string, error) {
	return c.task(ctx, "POST", g.path()+"/status/stop", nil)
}

// Reboot reboots a running guest.
func (c *Client) Reboot(ctx context.Context, g Guest, timeout time.Duration) (string, error) {
	var p url.Values
	if timeout > 0 {
		p = url.Values{"timeout": {strconv.Itoa(int(timeout.Seconds()))}}
	}
	return c.task(ctx, "POST", g.path()+"/status/reboot", p)
}

// DestroyOptions are the options of Destroy.
type DestroyOptions struct {
	// Purge also removes the guest from backup jobs, replication and HA.
	Purge bool
	// DestroyUnreferencedDisks also removes disks with this VMID that are not
	// referenced in the config.
	DestroyUnreferencedDisks bool
}

// Destroy deletes a stopped guest and its disks.
func (c *Client) Destroy(ctx context.Context, g Guest, o DestroyOptions) (string, error) {
	p := url.Values{}
	if o.Purge {
		p.Set("purge", "1")
	}
	if o.DestroyUnreferencedDisks {
		p.Set("destroy-unreferenced-disks", "1")
	}
	return c.task(ctx, "DELETE", g.path(), p)
}

// CloneOptions are the options of Clone. Empty fields are not sent.
type CloneOptions struct {
	NewID       int
	Name        string
	Description string
	Full        bool
	Storage     string
	Target      string
	Pool        string
	Snapname    string
	Format      string // qemu only: raw, qcow2, vmdk
	BWLimit     int    // KiB/s
}

// CloneParams builds the request parameters (exported for tests).
func CloneParams(g Guest, o CloneOptions) (url.Values, error) {
	if o.NewID <= 0 {
		return nil, fmt.Errorf("clone: missing new VMID")
	}
	p := url.Values{"newid": {strconv.Itoa(o.NewID)}}
	if o.Name != "" {
		if g.Type == LXC {
			p.Set("hostname", o.Name)
		} else {
			p.Set("name", o.Name)
		}
	}
	if o.Format != "" {
		if g.Type == LXC {
			return nil, fmt.Errorf("clone: --format only applies to VMs (qemu)")
		}
		p.Set("format", o.Format)
	}
	set := func(k, v string) {
		if v != "" {
			p.Set(k, v)
		}
	}
	set("description", o.Description)
	set("storage", o.Storage)
	set("target", o.Target)
	set("pool", o.Pool)
	set("snapname", o.Snapname)
	if o.Full {
		p.Set("full", "1")
	}
	if o.BWLimit > 0 {
		p.Set("bwlimit", strconv.Itoa(o.BWLimit))
	}
	return p, nil
}

// Clone copies a guest to a new VMID.
func (c *Client) Clone(ctx context.Context, g Guest, o CloneOptions) (string, error) {
	p, err := CloneParams(g, o)
	if err != nil {
		return "", err
	}
	return c.task(ctx, "POST", g.path()+"/clone", p)
}

// NextID asks the cluster for the next free VMID.
func (c *Client) NextID(ctx context.Context) (int, error) {
	var id flexInt
	err := c.get(ctx, "/cluster/nextid", nil, &id)
	return int(id), err
}

// ConfigOptions select which configuration Config returns.
type ConfigOptions struct {
	// Current returns the running values instead of the pending ones.
	Current bool
	// Snapshot returns the configuration saved in a snapshot.
	Snapshot string
}

// Config returns the guest configuration as key/value pairs.
func (c *Client) Config(ctx context.Context, g Guest, o ConfigOptions) (map[string]any, error) {
	p := url.Values{}
	if o.Current {
		p.Set("current", "1")
	}
	if o.Snapshot != "" {
		p.Set("snapshot", o.Snapshot)
	}
	var cfg map[string]any
	err := c.get(ctx, g.path()+"/config", p, &cfg)
	return cfg, err
}
