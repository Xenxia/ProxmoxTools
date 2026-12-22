package cli

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var cmdClone = &cli.Command{
	Name:      "clone",
	Usage:     "copy a VM or container to a new VMID",
	UsageText: "vm clone <vmid> [newid] [--name web02] [--full] [--storage local-lvm] [--target pve2]\nwithout newid, the next free VMID is used",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "name", Usage: "name (VM) or hostname (CT) of the clone"},
		&cli.StringFlag{Name: "description", Usage: "description of the clone"},
		&cli.BoolFlag{Name: "full", Usage: "full copy of the disks (default for a normal guest; templates get a linked clone)"},
		&cli.StringFlag{Name: "storage", Usage: "target storage for a full clone"},
		&cli.StringFlag{Name: "target", Usage: "target node (needs shared storage)"},
		&cli.StringFlag{Name: "pool", Usage: "add the clone to this pool"},
		&cli.StringFlag{Name: "snapshot", Usage: "clone from this snapshot"},
		&cli.StringFlag{Name: "format", Usage: "disk format for a full clone: raw, qcow2, vmdk (VM only)"},
		&cli.IntFlag{Name: "bwlimit", Usage: "I/O limit in KiB/s"},
		&cli.DurationFlag{Name: "timeout", Value: time.Hour, Usage: "how long to wait for the copy"},
	},
	Action: func(ctx *cli.Context) error {
		if ctx.NArg() > 2 {
			return cli.Exit("usage: vm clone <vmid> [newid]", 2)
		}
		c, g, err := oneGuest(ctx)
		if err != nil {
			return err
		}

		newID := 0
		if ctx.NArg() == 2 {
			newID, err = strconv.Atoi(ctx.Args().Get(1))
			if err != nil || newID < 100 {
				return cli.Exit("newid must be a number from 100 up", 2)
			}
			all, err := loadGuests(ctx, c)
			if err != nil {
				return err
			}
			for _, o := range all {
				if o.VMID == newID {
					return cli.Exit(fmt.Sprintf("VMID %d is already used by %s", newID, o.Name), 2)
				}
			}
		} else if err = ui.Spin("Finding a free VMID", func() error {
			newID, err = c.NextID(ctx.Context)
			return err
		}); err != nil {
			return err
		}

		opts := pve.CloneOptions{
			NewID:       newID,
			Name:        ctx.String("name"),
			Description: ctx.String("description"),
			Full:        ctx.Bool("full"),
			Storage:     ctx.String("storage"),
			Target:      ctx.String("target"),
			Pool:        ctx.String("pool"),
			Snapname:    ctx.String("snapshot"),
			Format:      ctx.String("format"),
			BWLimit:     ctx.Int("bwlimit"),
		}
		if _, err := pve.CloneParams(g, opts); err != nil {
			return cli.Exit(err.Error(), 2)
		}

		label := fmt.Sprintf("Clone %s -> %d", g.Label(), newID)
		failed := ui.Run([]pve.Guest{g}, 1, func(pve.Guest) string { return label }, func(g pve.Guest, _ func(string)) ui.Result {
			return runTask(c, ctx.Duration("timeout"), "done", func(cx context.Context) (string, error) {
				return c.Clone(cx, g, opts)
			})
		})
		return failures(failed, 1)
	},
}
