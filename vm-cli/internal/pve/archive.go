package pve

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Archive is one vzdump or Proxmox Backup Server backup on a storage.
type Archive struct {
	VolID   string    `json:"volid"` // local:backup/vzdump-qemu-100-....vma.zst
	VMID    int       `json:"vmid"`
	Type    GuestType `json:"type"` // "" when it cannot be told
	Storage string    `json:"storage"`
	// Nodes are the nodes that can read the backup: one for a local storage.
	Nodes     []string `json:"nodes"`
	Shared    bool     `json:"shared"`
	Format    string   `json:"format"`
	Size      int64    `json:"size"`
	Created   int64    `json:"ctime"` // Unix time
	Notes     string   `json:"notes,omitempty"`
	Protected bool     `json:"protected"`
	Encrypted bool     `json:"encrypted"`
	// Verified is the last verification on a PBS storage: ok, failed or "".
	Verified string `json:"verified,omitempty"`
}

// OnNode reports whether the node can read the backup.
func (a Archive) OnNode(node string) bool {
	for _, n := range a.Nodes {
		if n == node {
			return true
		}
	}
	return false
}

// HoldsBackups reports whether the storage accepts backups.
func (s Storage) HoldsBackups() bool {
	for _, c := range strings.Split(s.Content, ",") {
		if c == "backup" {
			return true
		}
	}
	return false
}

// ErrUnknown is returned for a storage or node that does not exist.
var ErrUnknown = errors.New("unknown")

// ArchiveFilter limits Archives. Empty fields match everything.
type ArchiveFilter struct {
	Storage string
	Node    string
	VMID    int
}

// archiveSource is a storage to list, and the nodes that see it.
type archiveSource struct {
	storage string
	shared  bool
	nodes   []string
}

// Archives lists the backups of every storage that accepts them, by VMID then
// newest first. A shared storage is read once. A storage that cannot be read
// is reported in warnings and does not hide the others.
func (c *Client) Archives(ctx context.Context, f ArchiveFilter) (list []Archive, warnings []string, err error) {
	nodes, err := c.Nodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	online, known := map[string]bool{}, false
	for _, n := range nodes {
		online[n.Node] = n.Status == "online"
		known = known || n.Node == f.Node
	}
	if f.Node != "" && !known {
		return nil, nil, fmt.Errorf("%w node %q", ErrUnknown, f.Node)
	}
	storages, err := c.Storages(ctx)
	if err != nil {
		return nil, nil, err
	}

	var sources []*archiveSource
	shared := map[string]*archiveSource{}
	found := false
	for _, s := range storages {
		if f.Storage != "" && s.Storage != f.Storage {
			continue
		}
		found = true
		if !s.HoldsBackups() || (f.Node != "" && s.Node != f.Node) {
			continue
		}
		if !online[s.Node] {
			if s.Shared == 0 {
				warnings = append(warnings, fmt.Sprintf("storage %s: node %s is offline", s.Storage, s.Node))
			}
			continue
		}
		if src := shared[s.Storage]; src != nil {
			src.nodes = append(src.nodes, s.Node)
			continue
		}
		src := &archiveSource{storage: s.Storage, shared: s.Shared != 0, nodes: []string{s.Node}}
		if src.shared {
			shared[s.Storage] = src
		}
		sources = append(sources, src)
	}
	if f.Storage != "" && !found {
		return nil, nil, fmt.Errorf("%w storage %q", ErrUnknown, f.Storage)
	}

	lists := make([][]Archive, len(sources))
	errs := make([]error, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(i int, src *archiveSource) {
			defer wg.Done()
			lists[i], errs[i] = c.storageArchives(ctx, src, f.VMID)
		}(i, src)
	}
	wg.Wait()
	for i, src := range sources {
		if errs[i] != nil {
			warnings = append(warnings, fmt.Sprintf("storage %s on %s: %v", src.storage, src.nodes[0], errs[i]))
		}
		list = append(list, lists[i]...)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].VMID != list[j].VMID {
			return list[i].VMID < list[j].VMID
		}
		return list[i].Created > list[j].Created
	})
	return list, warnings, nil
}

func (c *Client) storageArchives(ctx context.Context, src *archiveSource, vmid int) ([]Archive, error) {
	p := url.Values{"content": {"backup"}}
	if vmid > 0 {
		p.Set("vmid", strconv.Itoa(vmid))
	}
	var items []struct {
		VolID        string  `json:"volid"`
		VMID         flexInt `json:"vmid"`
		Subtype      string  `json:"subtype"`
		Format       string  `json:"format"`
		Size         int64   `json:"size"`
		CTime        flexInt `json:"ctime"`
		Notes        string  `json:"notes"`
		Protected    flexInt `json:"protected"`
		Encrypted    any     `json:"encrypted"` // "1" or a fingerprint
		Verification struct {
			State string `json:"state"`
		} `json:"verification"`
	}
	path := "/nodes/" + src.nodes[0] + "/storage/" + src.storage + "/content"
	if err := c.get(ctx, path, p, &items); err != nil {
		return nil, err
	}
	out := make([]Archive, 0, len(items))
	for _, it := range items {
		t := GuestType(it.Subtype)
		if t != QEMU && t != LXC {
			t = ArchiveType(it.VolID)
		}
		out = append(out, Archive{
			VolID: it.VolID, VMID: int(it.VMID), Type: t,
			Storage: src.storage, Nodes: src.nodes, Shared: src.shared,
			Format: it.Format, Size: it.Size, Created: int64(it.CTime), Notes: it.Notes,
			Protected: it.Protected != 0, Encrypted: it.Encrypted != nil, Verified: it.Verification.State,
		})
	}
	return out, nil
}

var (
	archiveVM = regexp.MustCompile(`(^|/)vzdump-qemu-|:backup/vm/`)
	archiveCT = regexp.MustCompile(`(^|/)vzdump-(lxc|openvz)-|:backup/ct/`)
)

// ArchiveType tells the guest type from a volume id or a file name, "" when
// the name does not say.
func ArchiveType(name string) GuestType {
	switch {
	case archiveVM.MatchString(name):
		return QEMU
	case archiveCT.MatchString(name):
		return LXC
	}
	return ""
}
