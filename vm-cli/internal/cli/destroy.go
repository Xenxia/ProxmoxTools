package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

var cmdDestroy = &cli.Command{
	Name:      "destroy",
	Aliases:   []string{"delete", "rm"},
	Usage:     "delete stopped VMs or containers and their disks (asks to type the VMID)",
	UsageText: "vm destroy <vmid>... [--purge] [--unreferenced-disks] [--yes]\n'all' is refused: list the VMIDs",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "purge", Usage: "also remove the guest from backup jobs, replication and HA"},
		&cli.BoolFlag{Name: "unreferenced-disks", Usage: "also delete disks with this VMID that are not in the config"},
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "do not ask for confirmation"},
		&cli.DurationFlag{Name: "timeout", Value: 10 * time.Minute, Usage: "how long to wait for each deletion"},
	},
	Action: func(ctx *cli.Context) error {
		if selector.IsAll(ctx.Args().Slice()) {
			return cli.Exit("destroy refuses 'all': list the VMIDs to delete", 2)
		}
		c, gs, err := selectGuests(ctx)
		if err != nil {
			return err
		}
		for _, g := range gs {
			if g.Running() {
				return cli.Exit(fmt.Sprintf("%s is %s: stop it first (vm stop %d)", g.Label(), g.Status, g.VMID), 2)
			}
		}
		if !ctx.Bool("yes") {
			if err := confirmDestroy(gs); err != nil {
				return err
			}
		}
		opts := pve.DestroyOptions{
			Purge:                    ctx.Bool("purge"),
			DestroyUnreferencedDisks: ctx.Bool("unreferenced-disks"),
		}
		// One at a time: deletions on the same storage contend for locks.
		failed := ui.Run(gs, 1, func(g pve.Guest) string { return "Destroy " + g.Label() }, func(g pve.Guest, _ func(string)) ui.Result {
			return runTask(c, ctx.Duration("timeout"), "deleted", func(cx context.Context) (string, error) {
				return c.Destroy(cx, g, opts)
			})
		})
		return failures(failed, len(gs))
	},
}

// confirmDestroy asks the user to type each VMID, like the web UI does.
func confirmDestroy(gs []pve.Guest) error {
	if !ui.IsTTY(os.Stdin) {
		return cli.Exit("no terminal to confirm: add --yes", 2)
	}
	fmt.Println()
	for _, g := range gs {
		fmt.Printf("  %s  %s  %s\n", ui.Paint(ui.Red, "will be deleted:"), g.Label(), ui.Paint(ui.Gray, "on "+g.Node))
	}
	fmt.Println()
	for _, g := range gs {
		id := strconv.Itoa(g.VMID)
		if a := ui.Ask(os.Stdin, fmt.Sprintf("Type %s to delete %s: ", ui.Paint(ui.Bold, id), g.Name)); a != id {
			return cli.Exit("cancelled, nothing was deleted", 1)
		}
	}
	fmt.Println()
	return nil
}
