package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

// newArchiveList builds the 'ls' subcommand shared by backup and restore.
func newArchiveList(parent string) *cli.Command {
	return &cli.Command{
		Name:    "ls",
		Aliases: []string{"show", "list"},
		Usage:   "list the available backups and the storage they are on",
		UsageText: "vm " + parent + " ls [vmid...] [--storage local] [--node pve1] [--type vm|ct] [--json]\n" + selectorHelp +
			"\nthe VMID of a deleted guest works too; without one, every backup is listed",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "storage", Aliases: []string{"s"}, Usage: "only this storage"},
			&cli.StringFlag{Name: "node", Aliases: []string{"n"}, Usage: "only what this node can read"},
			&cli.StringFlag{Name: "type", Usage: "vm or ct"},
			&cli.BoolFlag{Name: "json", Usage: "print as JSON"},
		},
		Action: listArchives,
	}
}

func listArchives(ctx *cli.Context) error {
	typ, err := guestType(ctx.String("type"))
	if err != nil {
		return err
	}
	c, err := client(ctx)
	if err != nil {
		return err
	}
	guests, err := loadGuests(ctx, c)
	if err != nil {
		return err
	}
	match, single, err := selector.Matcher(ctx.Args().Slice(), guests)
	if err != nil {
		return cli.Exit(err.Error(), 2)
	}
	all, warnings, err := loadArchives(ctx, c, pve.ArchiveFilter{
		Storage: ctx.String("storage"), Node: ctx.String("node"), VMID: single,
	})
	if err != nil {
		return err
	}
	list := []pve.Archive{}
	for _, a := range all {
		if match(a.VMID) && (typ == "" || a.Type == typ) {
			list = append(list, a)
		}
	}
	printArchiveWarnings(warnings)
	if ctx.Bool("json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(list)
	}
	printArchives(list, guests)
	return nil
}

// loadArchives reads the backup list behind a spinner.
func loadArchives(ctx *cli.Context, c *pve.Client, f pve.ArchiveFilter) (list []pve.Archive, warnings []string, err error) {
	err = ui.Spin("Loading backups", func() error {
		list, warnings, err = c.Archives(ctx.Context, f)
		return err
	})
	if errors.Is(err, pve.ErrUnknown) {
		err = cli.Exit(err.Error(), 2)
	}
	return list, warnings, err
}

// printArchiveWarnings writes to stderr, to keep --json output clean.
func printArchiveWarnings(warnings []string) {
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, ui.Paint(ui.Yellow, "warning: ")+w)
	}
}

func printArchives(list []pve.Archive, guests []pve.Guest) {
	if len(list) == 0 {
		fmt.Println("no backup")
		return
	}
	names := make(map[int]string, len(guests))
	nodes := map[string]bool{}
	for _, g := range guests {
		names[g.VMID] = g.Name
		nodes[g.Node] = true
	}
	for _, a := range list {
		for _, n := range a.Nodes {
			nodes[n] = true
		}
	}
	header := []string{"VMID", "Type", "Name", "Date", "Size", "Storage"}
	if len(nodes) > 1 {
		header = append(header, "Node")
	}
	header = append(header, "Volume", "Notes")

	fmt.Println()
	t := ui.NewTable(os.Stdout, header...)
	var size int64
	for _, a := range list {
		size += a.Size
		id, typ, name := "?", "?", names[a.VMID]
		if a.VMID > 0 {
			id = strconv.Itoa(a.VMID)
		}
		if a.Type != "" {
			typ = a.Type.Short()
		}
		if name == "" {
			name = ui.Paint(ui.Gray, "(deleted)")
		}
		row := []string{id, typ, name, archiveDate(a), ui.Bytes(a.Size), ui.Paint(ui.Cyan, a.Storage)}
		if len(nodes) > 1 {
			node := a.Nodes[0]
			if a.Shared {
				node = "shared"
			}
			row = append(row, node)
		}
		t.Append(append(row, a.VolID, archiveNotes(a)))
	}
	t.Render()
	count := "1 backup"
	if len(list) > 1 {
		count = fmt.Sprintf("%d backups", len(list))
	}
	fmt.Printf("\n%s, %s\n\n", count, ui.Bytes(size))
}

func archiveDate(a pve.Archive) string {
	if a.Created <= 0 {
		return "?"
	}
	return time.Unix(a.Created, 0).Format("2006-01-02 15:04")
}

// archiveNotes puts the flags of a backup before its notes.
func archiveNotes(a pve.Archive) string {
	var out []string
	if a.Protected {
		out = append(out, ui.Paint(ui.Green, "[protected]"))
	}
	if a.Encrypted {
		out = append(out, "[encrypted]")
	}
	if a.Verified == "failed" {
		out = append(out, ui.Paint(ui.Red, "[verification failed]"))
	} else if a.Verified != "" {
		out = append(out, ui.Paint(ui.Green, "[verified]"))
	}
	if a.Notes != "" {
		out = append(out, a.Notes)
	}
	return strings.Join(out, " ")
}

// guestType reads a --type flag, "" when it is not set.
func guestType(s string) (pve.GuestType, error) {
	switch strings.ToLower(s) {
	case "":
		return "", nil
	case "vm", "qemu":
		return pve.QEMU, nil
	case "ct", "lxc":
		return pve.LXC, nil
	}
	return "", cli.Exit("--type must be vm or ct", 2)
}
