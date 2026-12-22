package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var cmdAlloc = &cli.Command{
	Name:      "alloc",
	Usage:     "allocated vCPU, RAM and disk against what the nodes and storages have",
	UsageText: "vm alloc [--running] [--pool name] [--node pve1] [--json]",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "running", Usage: "count only running guests"},
		&cli.StringFlag{Name: "pool", Usage: "count only guests of this resource pool"},
		&cli.StringFlag{Name: "node", Aliases: []string{"n"}, Usage: "only this node"},
		&cli.BoolFlag{Name: "json", Usage: "print JSON"},
	},
	Action: func(ctx *cli.Context) error {
		c, err := client(ctx)
		if err != nil {
			return err
		}
		var r AllocReport
		err = ui.Spin("Reading nodes, storages and guest configurations", func() error {
			r, err = collectAlloc(ctx.Context, c, allocFilter{
				Running: ctx.Bool("running"),
				Pool:    ctx.String("pool"),
				Node:    ctx.String("node"),
			})
			return err
		})
		if err != nil {
			return err
		}
		if ctx.Bool("json") {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(r)
		}
		printAlloc(r)
		return nil
	},
}

type allocFilter struct {
	Running bool
	Pool    string
	Node    string
}

// Amount is an allocated quantity against a capacity.
type Amount struct {
	Allocated int64 `json:"allocated"`
	Total     int64 `json:"total"`
}

// NodeAlloc is the allocation on one node. Memory and disk are in bytes.
type NodeAlloc struct {
	Node    string `json:"node"`
	Status  string `json:"status"`
	Guests  int    `json:"guests"`
	Running int    `json:"running"`
	CPU     Amount `json:"vcpu"`
	Mem     Amount `json:"memory"`
	Disk    Amount `json:"disk"`
}

// StorageAlloc is the allocation on one storage (a shared one counted once).
type StorageAlloc struct {
	Storage   string `json:"storage"`
	Node      string `json:"node"` // empty when shared
	Type      string `json:"type"`
	Allocated int64  `json:"allocated"`
	Used      int64  `json:"used"`
	Total     int64  `json:"total"`
}

// AllocReport is what `vm alloc` shows.
type AllocReport struct {
	Nodes    []NodeAlloc    `json:"nodes"`
	Total    NodeAlloc      `json:"total"`
	Storages []StorageAlloc `json:"storages"`
	Warnings []string       `json:"warnings,omitempty"`
}

func collectAlloc(ctx context.Context, c *pve.Client, f allocFilter) (AllocReport, error) {
	var rep AllocReport
	nodes, err := c.Nodes(ctx)
	if err != nil {
		return rep, err
	}
	guests, err := c.Guests(ctx)
	if err != nil {
		return rep, err
	}
	storages, err := c.Storages(ctx)
	if err != nil {
		return rep, err
	}

	var gs []pve.Guest
	for _, g := range guests {
		if f.Running && !g.Running() {
			continue
		}
		if f.Pool != "" && !strings.EqualFold(g.Pool, f.Pool) {
			continue
		}
		if f.Node != "" && !strings.EqualFold(g.Node, f.Node) {
			continue
		}
		gs = append(gs, g)
	}
	if f.Node != "" {
		found := false
		for _, n := range nodes {
			found = found || strings.EqualFold(n.Node, f.Node)
		}
		if !found {
			return rep, cli.Exit("unknown node "+f.Node, 2)
		}
	}

	disks, warns := guestDisks(ctx, c, gs)
	rep.Warnings = warns
	return buildAlloc(nodes, gs, storages, disks, f.Node), nil
}

// guestDisks reads every configuration (8 at a time) and returns the disks
// per VMID. A config that cannot be read becomes a warning.
func guestDisks(ctx context.Context, c *pve.Client, gs []pve.Guest) (map[int][]pve.Disk, []string) {
	out := make(map[int][]pve.Disk, len(gs))
	var warns []string
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, g := range gs {
		wg.Add(1)
		sem <- struct{}{}
		go func(g pve.Guest) {
			defer wg.Done()
			defer func() { <-sem }()
			cfg, err := c.Config(ctx, g, pve.ConfigOptions{})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				warns = append(warns, fmt.Sprintf("%s: disks not counted (%v)", g.Label(), err))
				return
			}
			out[g.VMID] = pve.Disks(cfg)
		}(g)
	}
	wg.Wait()
	return out, warns
}

// buildAlloc does the sums. Templates count for disk only: they never run.
func buildAlloc(nodes []pve.Node, gs []pve.Guest, storages []pve.Storage, disks map[int][]pve.Disk, onlyNode string) AllocReport {
	var rep AllocReport

	// Storages that can hold guest disks; a shared one is counted once.
	type key struct{ storage, node string }
	byKey := map[key]*StorageAlloc{}
	var order []key
	nodeStorages := map[string][]key{}
	for _, s := range storages {
		if !s.HoldsGuestDisks() || s.Status == "unknown" {
			continue
		}
		k := key{s.Storage, s.Node}
		if s.Shared == 1 {
			k.node = ""
		}
		if onlyNode != "" && !strings.EqualFold(s.Node, onlyNode) {
			continue
		}
		nodeStorages[s.Node] = append(nodeStorages[s.Node], k)
		if _, ok := byKey[k]; !ok {
			byKey[k] = &StorageAlloc{Storage: s.Storage, Node: k.node, Type: s.Type, Used: s.Disk, Total: s.MaxDisk}
			order = append(order, k)
		}
	}

	nodeIdx := map[string]int{}
	for _, n := range nodes {
		if onlyNode != "" && !strings.EqualFold(n.Node, onlyNode) {
			continue
		}
		nu := NodeAlloc{Node: n.Node, Status: n.Status, CPU: Amount{Total: int64(n.MaxCPU)}, Mem: Amount{Total: n.MaxMem}}
		for _, k := range nodeStorages[n.Node] {
			nu.Disk.Total += byKey[k].Total
		}
		nodeIdx[n.Node] = len(rep.Nodes)
		rep.Nodes = append(rep.Nodes, nu)
	}

	for _, g := range gs {
		i, ok := nodeIdx[g.Node]
		if !ok {
			continue
		}
		nu := &rep.Nodes[i]
		nu.Guests++
		if g.Running() {
			nu.Running++
		}
		if !g.IsTemplate() {
			nu.CPU.Allocated += int64(g.MaxCPU)
			nu.Mem.Allocated += g.MaxMem
		}
		for _, d := range disks[g.VMID] {
			nu.Disk.Allocated += d.Size
			if su, ok := byKey[key{d.Storage, ""}]; ok {
				su.Allocated += d.Size
			} else if su, ok := byKey[key{d.Storage, g.Node}]; ok {
				su.Allocated += d.Size
			}
		}
	}

	rep.Total.Node = "Total"
	for _, nu := range rep.Nodes {
		rep.Total.Guests += nu.Guests
		rep.Total.Running += nu.Running
		rep.Total.CPU.Allocated += nu.CPU.Allocated
		rep.Total.CPU.Total += nu.CPU.Total
		rep.Total.Mem.Allocated += nu.Mem.Allocated
		rep.Total.Mem.Total += nu.Mem.Total
		rep.Total.Disk.Allocated += nu.Disk.Allocated
	}
	for _, k := range order {
		rep.Storages = append(rep.Storages, *byKey[k])
		rep.Total.Disk.Total += byKey[k].Total // shared storages once
	}
	return rep
}

func printAlloc(r AllocReport) {
	fmt.Println()
	t := ui.NewTable(os.Stdout, "Node", "Guests", "vCPU", "RAM", "Disk")
	row := func(n NodeAlloc) []string {
		name := n.Node
		if n.Status != "" && n.Status != "online" {
			name += ui.Paint(ui.Red, " ("+n.Status+")")
		}
		return []string{
			name,
			fmt.Sprintf("%d (%d running)", n.Guests, n.Running),
			ratio(fmt.Sprint(n.CPU.Allocated), fmt.Sprint(n.CPU.Total), n.CPU),
			ratio(ui.Bytes(n.Mem.Allocated), ui.Bytes(n.Mem.Total), n.Mem),
			ratio(ui.Bytes(n.Disk.Allocated), ui.Bytes(n.Disk.Total), n.Disk),
		}
	}
	for _, n := range r.Nodes {
		t.Append(row(n))
	}
	if len(r.Nodes) > 1 {
		tot := row(r.Total)
		tot[0] = ui.Paint(ui.Bold, "Total")
		t.Append(tot)
	}
	t.Render()

	if len(r.Storages) > 0 {
		fmt.Println()
		st := ui.NewTable(os.Stdout, "Storage", "Node", "Type", "Allocated", "Used", "Total")
		for _, s := range r.Storages {
			node := s.Node
			if node == "" {
				node = ui.Paint(ui.Gray, "shared")
			}
			a := Amount{Allocated: s.Allocated, Total: s.Total}
			st.Append([]string{
				s.Storage, node, s.Type,
				ratio(ui.Bytes(s.Allocated), "", a),
				ratio(ui.Bytes(s.Used), "", Amount{Allocated: s.Used, Total: s.Total}),
				ui.Bytes(s.Total),
			})
		}
		st.Render()
	}
	fmt.Println()
	fmt.Println(ui.Paint(ui.Gray, "vCPU and RAM: what guests are given, against the node's threads and memory. Templates count for disk only."))
	for _, w := range r.Warnings {
		fmt.Println(ui.Paint(ui.Yellow, "! ") + w)
	}
	fmt.Println()
}

// ratio prints "a / b  75%", the percentage yellow above 80% and red above 100%.
func ratio(a, b string, am Amount) string {
	s := a
	if b != "" {
		s += " / " + b
	}
	if am.Total <= 0 {
		return s
	}
	pct := float64(am.Allocated) * 100 / float64(am.Total)
	p := fmt.Sprintf("%.0f%%", pct)
	switch {
	case pct > 100:
		p = ui.Paint(ui.Red, p)
	case pct > 80:
		p = ui.Paint(ui.Yellow, p)
	default:
		p = ui.Paint(ui.Gray, p)
	}
	return s + "  " + p
}
