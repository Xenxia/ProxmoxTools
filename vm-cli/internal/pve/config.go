package pve

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// ConfigUpdate is a change to a guest configuration.
type ConfigUpdate struct {
	Set    map[string]string
	Delete []string
	// Digest is the digest of the configuration the change was computed from.
	// Proxmox refuses the update when the configuration changed since.
	Digest string
}

// UpdateConfig changes the configuration of a guest. It returns a task id for
// a VM, and "" for a container, whose update is synchronous.
func (c *Client) UpdateConfig(ctx context.Context, g Guest, u ConfigUpdate) (string, error) {
	p := url.Values{}
	for k, v := range u.Set {
		p.Set(k, v)
	}
	if len(u.Delete) > 0 {
		p.Set("delete", strings.Join(u.Delete, ","))
	}
	if u.Digest != "" {
		p.Set("digest", u.Digest)
	}
	// For VMs, PUT is only meant for changes without hotplug or allocation.
	method := "POST"
	if g.Type == LXC {
		method = "PUT"
	}
	return c.optionalTask(ctx, method, g.path()+"/config", p)
}

// ResizeDisk grows a disk. size is absolute ("50G") or relative ("+10G").
func (c *Client) ResizeDisk(ctx context.Context, g Guest, disk, size string) (string, error) {
	return c.optionalTask(ctx, "PUT", g.path()+"/resize", url.Values{"disk": {disk}, "size": {size}})
}

// optionalTask calls an endpoint that returns a task id or nothing.
func (c *Client) optionalTask(ctx context.Context, method, path string, params url.Values) (string, error) {
	var upid *string
	if err := c.call(ctx, method, path, params, &upid); err != nil {
		return "", err
	}
	if upid == nil || *upid == "" {
		return "", nil
	}
	if !strings.HasPrefix(*upid, "UPID:") {
		return "", fmt.Errorf("%s %s: expected a task id, got %q", method, path, *upid)
	}
	return *upid, nil
}

// PendingKeys lists the parameters whose change waits for the next restart.
func (c *Client) PendingKeys(ctx context.Context, g Guest) ([]string, error) {
	var items []struct {
		Key     string  `json:"key"`
		Pending any     `json:"pending"`
		Delete  flexInt `json:"delete"`
	}
	if err := c.get(ctx, g.path()+"/pending", nil, &items); err != nil {
		return nil, err
	}
	var keys []string
	for _, it := range items {
		if it.Pending != nil || it.Delete != 0 {
			keys = append(keys, it.Key)
		}
	}
	return keys, nil
}
