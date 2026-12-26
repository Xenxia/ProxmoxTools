package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var cmdBackup = &cli.Command{
	Name:        "backup",
	Usage:       "back up VMs or containers with vzdump",
	UsageText:   "vm backup ls [vmid...]          list the backups and their storage\nvm backup <vmid>... [--storage local] [--mode snapshot] [--compress zstd] [--notes '{{guestname}}']\n" + selectorHelp + "\nunset options keep the node defaults (/etc/vzdump.conf)",
	Subcommands: []*cli.Command{newArchiveList("backup")},
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "storage", Aliases: []string{"s"}, Usage: "target storage (local, a PBS storage, ...)"},
		&cli.StringFlag{Name: "mode", Aliases: []string{"m"}, Usage: "snapshot (no downtime), suspend or stop"},
		&cli.StringFlag{Name: "compress", Aliases: []string{"c"}, Usage: "0, gzip, lzo or zstd"},
		&cli.StringFlag{Name: "notes", Usage: "notes template, e.g. '{{guestname}} before upgrade'"},
		&cli.BoolFlag{Name: "protected", Usage: "protect the backup from pruning"},
		&cli.IntFlag{Name: "bwlimit", Usage: "I/O limit in KiB/s"},
		&cli.StringFlag{Name: "dumpdir", Usage: "write to this directory instead of a storage"},
		&cli.IntFlag{Name: "parallel", Aliases: []string{"p"}, Value: 1, Usage: "how many backups at a time"},
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "do not ask before a stop-mode backup of running guests"},
		&cli.DurationFlag{Name: "timeout", Value: 6 * time.Hour, Usage: "how long to wait for each backup"},
	},
	Action: func(ctx *cli.Context) error {
		opts := pve.BackupOptions{
			Storage:   ctx.String("storage"),
			Mode:      ctx.String("mode"),
			Compress:  ctx.String("compress"),
			Notes:     ctx.String("notes"),
			Protected: ctx.Bool("protected"),
			BWLimit:   ctx.Int("bwlimit"),
			DumpDir:   ctx.String("dumpdir"),
		}
		if _, err := pve.BackupParams(pve.Guest{}, opts); err != nil {
			return cli.Exit(err.Error(), 2)
		}
		c, gs, err := selectGuests(ctx)
		if err != nil {
			return err
		}

		if opts.Mode == "stop" && !ctx.Bool("yes") {
			running := 0
			for _, g := range gs {
				if g.Running() {
					running++
				}
			}
			if running > 0 {
				if !ui.IsTTY(os.Stdin) {
					return cli.Exit("stop mode shuts down running guests: add --yes", 2)
				}
				a := ui.Ask(os.Stdin, fmt.Sprintf("%d running guest(s) will be stopped during the backup. Continue? [y/N] ", running))
				if a != "y" && a != "Y" {
					return cli.Exit("cancelled", 1)
				}
			}
		}

		var todo []pve.Guest
		for _, g := range gs {
			if !g.IsTemplate() || len(gs) == 1 {
				todo = append(todo, g)
			}
		}
		failed := ui.Run(todo, ctx.Int("parallel"), func(g pve.Guest) string { return "Backup " + g.Label() }, func(g pve.Guest, _ func(string)) ui.Result {
			return runTask(c, ctx.Duration("timeout"), "done", func(cx context.Context) (string, error) {
				return c.Backup(cx, g, opts)
			})
		})
		return failures(failed, len(todo))
	},
}
