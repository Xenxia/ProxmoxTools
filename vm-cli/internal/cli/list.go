package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var sortKeys = []string{"id", "status", "type", "name", "node", "uptime", "cpu", "mem"}

var cmdList = &cli.Command{
	Name:      "list",
	Aliases:   []string{"ls"},
	Usage:     "list VMs and containers",
	UsageText: "vm list [--sort uptime -r] [--status running] [--type ct] [--node pve1] [--json]",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "sort", Aliases: []string{"s"}, Value: "id", Usage: "sort by " + strings.Join(sortKeys, ", ")},
		&cli.BoolFlag{Name: "reverse", Aliases: []string{"r"}, Usage: "reverse the sort"},
		&cli.StringFlag{Name: "status", Usage: "only guests with this status (running, stopped, ...)"},
		&cli.StringFlag{Name: "type", Aliases: []string{"t"}, Usage: "only vm or ct"},
		&cli.StringFlag{Name: "node", Aliases: []string{"n"}, Usage: "only guests on this node"},
		&cli.BoolFlag{Name: "json", Usage: "print JSON"},
	},
	Action: func(ctx *cli.Context) error {
		less, err := sortFunc(ctx.String("sort"))
		if err != nil {
			return cli.Exit(err.Error(), 2)
		}
		c, err := client(ctx)
		if err != nil {
			return err
		}
		all, err := loadGuests(ctx, c)
		if err != nil {
			return err
		}
		gs, err := filterGuests(all, ctx.String("status"), ctx.String("type"), ctx.String("node"))
		if err != nil {
			return cli.Exit(err.Error(), 2)
		}
		SortGuests(gs, less, ctx.Bool("reverse"))

		if ctx.Bool("json") {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(gs)
		}
		printGuests(gs)
		return nil
	},
}

func filterGuests(all []pve.Guest, status, typ, node string) ([]pve.Guest, error) {
	var want pve.GuestType
	switch strings.ToLower(typ) {
	case "":
	case "vm", "qm", "qemu":
		want = pve.QEMU
	case "ct", "lxc":
		want = pve.LXC
	default:
		return nil, fmt.Errorf("--type must be vm or ct")
	}
	out := make([]pve.Guest, 0, len(all))
	for _, g := range all {
		if status != "" && !strings.EqualFold(g.Status, status) {
			continue
		}
		if want != "" && g.Type != want {
			continue
		}
		if node != "" && !strings.EqualFold(g.Node, node) {
			continue
		}
		out = append(out, g)
	}
	return out, nil
}

type lessFunc func(a, b pve.Guest) bool

// sortFunc compares with the right type for each column (numbers as
// numbers), then by VMID to keep the order stable.
func sortFunc(key string) (lessFunc, error) {
	switch key {
	case "id", "":
		return func(a, b pve.Guest) bool { return a.VMID < b.VMID }, nil
	case "status":
		return func(a, b pve.Guest) bool { return a.Status < b.Status }, nil
	case "type":
		return func(a, b pve.Guest) bool { return a.Type < b.Type }, nil
	case "name":
		return func(a, b pve.Guest) bool { return strings.ToLower(a.Name) < strings.ToLower(b.Name) }, nil
	case "node":
		return func(a, b pve.Guest) bool { return a.Node < b.Node }, nil
	case "uptime":
		return func(a, b pve.Guest) bool { return a.Uptime < b.Uptime }, nil
	case "cpu":
		return func(a, b pve.Guest) bool { return a.CPU < b.CPU }, nil
	case "mem":
		return func(a, b pve.Guest) bool { return a.Mem < b.Mem }, nil
	}
	return nil, fmt.Errorf("--sort must be one of: %s", strings.Join(sortKeys, ", "))
}

// SortGuests sorts by less, ties broken by VMID ascending.
func SortGuests(gs []pve.Guest, less lessFunc, reverse bool) {
	sort.SliceStable(gs, func(i, j int) bool {
		a, b := gs[i], gs[j]
		if reverse {
			a, b = b, a
		}
		if less(a, b) {
			return true
		}
		if less(b, a) {
			return false
		}
		return gs[i].VMID < gs[j].VMID
	})
}

// paintStatus colors a guest status; a template shows as "template".
func paintStatus(status string, template bool) string {
	switch {
	case template:
		return ui.Paint(ui.Cyan, "template")
	case status == "running":
		return ui.Paint(ui.Green, status)
	case status == "stopped":
		return ui.Paint(ui.Red, status)
	default:
		return ui.Paint(ui.Yellow, status)
	}
}

func printGuests(gs []pve.Guest) {
	if len(gs) == 0 {
		fmt.Println("no guest")
		return
	}
	multiNode := false
	for _, g := range gs {
		if g.Node != gs[0].Node {
			multiNode = true
			break
		}
	}
	header := []string{"VMID", "Status", "Type", "Name"}
	if multiNode {
		header = append(header, "Node")
	}
	header = append(header, "Uptime", "CPU", "Memory")

	fmt.Println()
	t := ui.NewTable(os.Stdout, header...)
	for _, g := range gs {
		status := paintStatus(g.Status, g.IsTemplate())
		if g.Lock != "" {
			status += ui.Paint(ui.Yellow, " ("+g.Lock+")")
		}
		row := []string{strconv.Itoa(g.VMID), status, g.Type.Short(), g.Name}
		if multiNode {
			row = append(row, g.Node)
		}
		cpu, mem := "-", "-"
		if g.Running() {
			cpu = fmt.Sprintf("%.0f%% of %g", g.CPU*100, g.MaxCPU)
			mem = ui.Bytes(g.Mem) + " / " + ui.Bytes(g.MaxMem)
		}
		row = append(row, ui.Duration(g.Uptime), cpu, mem)
		t.Append(row)
	}
	t.Render()
	fmt.Println()
}
