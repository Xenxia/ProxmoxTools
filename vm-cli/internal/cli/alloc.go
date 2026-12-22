package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

var cmdAlloc = &cli.Command{
	Name:      "alloc",
	Usage:     "allocated vCPU, RAM and disk against what the nodes and storages have",
	ArgsUsage: "[vmid...]",
	UsageText: "vm alloc [--guests | <vmid>...] [--running] [--pool name] [--node pve1] [--json]",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "guests", Aliases: []string{"g"}, Usage: "show the nodes, then what each guest is given (a VMID or name shows only those guests)"},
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
		detail := ctx.Bool("guests") || ctx.NArg() > 0
		err = ui.Spin("Reading nodes, storages and guest configurations", func() error {
			r, err = collectAlloc(ctx.Context, c, allocFilter{
				Select:  ctx.Args().Slice(),
				Guests:  detail,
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
		if detail {
			if ctx.Bool("guests") {
				fmt.Println()
				printNodes(r)
			}
			printGuestAlloc(r)
		} else {
			printAlloc(r)
		}
		return nil
	},
}

type allocFilter struct {
	Select  []string // VMIDs or names, empty for every guest
	Guests  bool     // fill AllocReport.Guests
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

// GuestAlloc is what one guest is given. Memory and disk are in bytes; a
// template has no vCPU nor memory since it never runs.
type GuestAlloc struct {
	VMID     int           `json:"vmid"`
	Name     string        `json:"name"`
	Type     pve.GuestType `json:"type"`
	Node     string        `json:"node"`
	Status   string        `json:"status"`
	Template bool          `json:"template"`
	CPU      int64         `json:"vcpu"`
	Mem      int64         `json:"memory"`
	Disk     int64         `json:"disk"`
	Disks    []DiskAlloc   `json:"disks"` // null when the config could not be read
}

// DiskAlloc is one disk of a guest.
type DiskAlloc struct {
	Key     string `json:"key"`
	Storage string `json:"storage"`
	Size    int64  `json:"size"`
}

// AllocReport is what `vm alloc` shows.
type AllocReport struct {
	Nodes    []NodeAlloc    `json:"nodes"`
	Total    NodeAlloc      `json:"total"`
	Storages []StorageAlloc `json:"storages"`
	Guests   []GuestAlloc   `json:"guests,omitempty"` // only with --guests or a VMID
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

	if len(f.Select) > 0 {
		if guests, err = selector.Select(f.Select, guests); err != nil {
			return rep, cli.Exit(err.Error(), 2)
		}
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
	rep = buildAlloc(nodes, gs, storages, disks, f.Node)
	rep.Warnings = warns
	if f.Guests {
		rep.Guests = guestAllocs(gs, disks)
	}
	return rep, nil
}

// guestAllocs lists what each guest is given, in the order of gs.
func guestAllocs(gs []pve.Guest, disks map[int][]pve.Disk) []GuestAlloc {
	out := make([]GuestAlloc, 0, len(gs))
	for _, g := range gs {
		a := GuestAlloc{VMID: g.VMID, Name: g.Name, Type: g.Type, Node: g.Node, Status: g.Status, Template: g.IsTemplate()}
		if !a.Template {
			a.CPU, a.Mem = int64(g.MaxCPU), g.MaxMem
		}
		if ds, ok := disks[g.VMID]; ok {
			a.Disks = make([]DiskAlloc, 0, len(ds))
			for _, d := range ds {
				a.Disk += d.Size
				a.Disks = append(a.Disks, DiskAlloc{Key: d.Key, Storage: d.Storage, Size: d.Size})
			}
		}
		out = append(out, a)
	}
	return out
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

// printNodes prints the table of the nodes.
func printNodes(r AllocReport) {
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
}

func printAlloc(r AllocReport) {
	fmt.Println()
	printNodes(r)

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
	printWarnings(r)
	fmt.Println()
}

func printWarnings(r AllocReport) {
	for _, w := range r.Warnings {
		fmt.Println(ui.Paint(ui.Yellow, "! ") + w)
	}
}

// printGuestAlloc prints one line per guest, with its share of its node.
func printGuestAlloc(r AllocReport) {
	if len(r.Guests) == 0 {
		fmt.Println("no guest")
		return
	}
	nodes := make(map[string]NodeAlloc, len(r.Nodes))
	for _, n := range r.Nodes {
		nodes[n.Node] = n
	}
	multiNode := len(r.Nodes) > 1
	header := []string{"VMID", "Status", "Type", "Name"}
	if multiNode {
		header = append(header, "Node")
	}
	header = append(header, "vCPU", "RAM", "Disk", "Storage")

	fmt.Println()
	t := ui.NewTable(os.Stdout, header...)
	for _, g := range r.Guests {
		row := []string{strconv.Itoa(g.VMID), paintStatus(g.Status, g.Template), g.Type.Short(), g.Name}
		if multiNode {
			row = append(row, g.Node)
		}
		cpu, mem := "-", "-"
		if !g.Template {
			n := nodes[g.Node]
			cpu = ratio(fmt.Sprint(g.CPU), "", Amount{Allocated: g.CPU, Total: n.CPU.Total})
			mem = ratio(ui.Bytes(g.Mem), "", Amount{Allocated: g.Mem, Total: n.Mem.Total})
		}
		disk := ui.Bytes(g.Disk)
		if g.Disks == nil {
			disk = ui.Paint(ui.Yellow, "?")
		}
		t.Append(append(row, cpu, mem, disk, storageSummary(g.Disks)))
	}
	if len(r.Guests) > 1 {
		row := []string{ui.Paint(ui.Bold, "Total"), "", "", fmt.Sprintf("%d guests", len(r.Guests))}
		if multiNode {
			row = append(row, "")
		}
		t.Append(append(row,
			ratio(fmt.Sprint(r.Total.CPU.Allocated), "", r.Total.CPU),
			ratio(ui.Bytes(r.Total.Mem.Allocated), "", r.Total.Mem),
			ui.Bytes(r.Total.Disk.Allocated), ""))
	}
	t.Render()
	fmt.Println()
	fmt.Println(ui.Paint(ui.Gray, "Percentages: share of the threads and memory of the guest's node. Templates count for disk only."))
	printWarnings(r)
	fmt.Println()
}

// storageSummary names the storages of the disks, with the size on each when
// there are several: "local-lvm" or "local-lvm 32.0 GiB, nas 500 GiB".
func storageSummary(ds []DiskAlloc) string {
	size := map[string]int64{}
	var names []string
	for _, d := range ds {
		if _, ok := size[d.Storage]; !ok {
			names = append(names, d.Storage)
		}
		size[d.Storage] += d.Size
	}
	if len(names) == 0 {
		return "-"
	}
	if len(names) == 1 {
		return names[0]
	}
	for i, n := range names {
		names[i] = n + " " + ui.Bytes(size[n])
	}
	return strings.Join(names, ", ")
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
