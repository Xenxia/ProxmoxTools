package pve

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Node is a cluster node as listed by /cluster/resources.
type Node struct {
	Node   string  `json:"node"`
	Status string  `json:"status"` // online, offline, unknown
	MaxCPU float64 `json:"maxcpu"` // logical CPUs (threads)
	MaxMem int64   `json:"maxmem"` // bytes
	Mem    int64   `json:"mem"`
}

// Storage is one storage seen from one node. A shared storage appears once
// per node.
type Storage struct {
	Storage string `json:"storage"`
	Node    string `json:"node"`
	Type    string `json:"plugintype"`
	Content string `json:"content"`
	Shared  int    `json:"shared"`
	Status  string `json:"status"`
	Disk    int64  `json:"disk"`    // used bytes
	MaxDisk int64  `json:"maxdisk"` // total bytes
}

// HoldsGuestDisks reports whether VM or CT disks can live on the storage.
func (s Storage) HoldsGuestDisks() bool {
	for _, c := range strings.Split(s.Content, ",") {
		if c == "images" || c == "rootdir" {
			return true
		}
	}
	return false
}

// Nodes lists the cluster nodes, sorted by name.
func (c *Client) Nodes(ctx context.Context) ([]Node, error) {
	var ns []Node
	if err := c.get(ctx, "/cluster/resources", url.Values{"type": {"node"}}, &ns); err != nil {
		return nil, err
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i].Node < ns[j].Node })
	return ns, nil
}

// Storages lists the storages of every node, sorted by name then node.
func (c *Client) Storages(ctx context.Context) ([]Storage, error) {
	var ss []Storage
	if err := c.get(ctx, "/cluster/resources", url.Values{"type": {"storage"}}, &ss); err != nil {
		return nil, err
	}
	sort.Slice(ss, func(i, j int) bool {
		if ss[i].Storage != ss[j].Storage {
			return ss[i].Storage < ss[j].Storage
		}
		return ss[i].Node < ss[j].Node
	})
	return ss, nil
}

// Disk is one virtual disk of a guest configuration.
type Disk struct {
	Key     string // scsi0, rootfs, mp1, ...
	Storage string // local-lvm
	Size    int64  // bytes
}

var diskKey = regexp.MustCompile(`^(rootfs|(scsi|virtio|sata|ide|mp)\d+|efidisk0|tpmstate0)$`)

// Disks extracts the sized disks of a configuration. CD-ROMs, bind mounts
// and unused volumes (no size in the config) are left out.
func Disks(cfg map[string]any) []Disk {
	var out []Disk
	for k, v := range cfg {
		s, ok := v.(string)
		if !ok || !diskKey.MatchString(k) {
			continue
		}
		parts := strings.Split(s, ",")
		vol := parts[0]
		storage, _, found := strings.Cut(vol, ":")
		if !found || strings.HasPrefix(vol, "/") {
			continue // "none", a host path, a bind mount
		}
		d := Disk{Key: k, Storage: storage}
		cdrom := false
		for _, p := range parts[1:] {
			name, val, _ := strings.Cut(p, "=")
			switch name {
			case "media":
				cdrom = val == "cdrom"
			case "size":
				d.Size = ParseSize(val)
			}
		}
		if cdrom || d.Size == 0 {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// ParseSize reads a Proxmox size such as 32G, 512M, 4M, 1T or 1024 (bytes).
func ParseSize(s string) int64 {
	if s == "" {
		return 0
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'K', 'k':
		mult = 1 << 10
	case 'M', 'm':
		mult = 1 << 20
	case 'G', 'g':
		mult = 1 << 30
	case 'T', 't':
		mult = 1 << 40
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(f * float64(mult))
}
