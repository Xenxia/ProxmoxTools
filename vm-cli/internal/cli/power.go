package cli

import (
	"context"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

const selectorHelp = `<vmid> accepts: 100 | 100.101 | 100,101 | 100-105 | a name | all`

// powerCommand builds start, stop and reboot, which share everything but
// the action done on each guest.
func powerCommand(name, usage string, flags []cli.Flag, action func(*cli.Context, *pve.Client, pve.Guest) ui.Result) *cli.Command {
	return &cli.Command{
		Name:      name,
		Usage:     usage,
		UsageText: "vm " + name + " <vmid>...\n" + selectorHelp,
		Flags: append(flags,
			&cli.IntFlag{Name: "parallel", Aliases: []string{"p"}, Value: 0, Usage: "how many guests at a time (0 = all)"},
		),
		Action: func(ctx *cli.Context) error {
			if ctx.Bool("atboot") && !selector.IsAll(ctx.Args().Slice()) {
				return cli.Exit("--atboot only works with all: vm "+name+" all --atboot", 2)
			}
			c, gs, err := selectGuests(ctx)
			if err != nil {
				return err
			}
			failed := ui.Run(gs, ctx.Int("parallel"), pve.Guest.Label, func(g pve.Guest, _ func(string)) ui.Result {
				return action(ctx, c, g)
			})
			return failures(failed, len(gs))
		},
	}
}

var cmdStart = powerCommand("start", "start VMs or containers",
	[]cli.Flag{
		&cli.BoolFlag{Name: "atboot", Usage: "with all: only the guests whose \"Start at boot\" option (onboot) is on"},
	},
	func(ctx *cli.Context, c *pve.Client, g pve.Guest) ui.Result {
		if g.IsTemplate() {
			return ui.Skip("is a template")
		}
		if g.Running() {
			return ui.Skip("already running")
		}
		if ctx.Bool("atboot") {
			on, err := c.OnBoot(ctx.Context, g)
			if err != nil {
				return ui.Fail(err)
			}
			if !on {
				return ui.Skip("start at boot is off")
			}
		}
		return runTask(c, 2*time.Minute, "started", func(cx context.Context) (string, error) {
			return c.Start(cx, g)
		})
	})

var cmdStop = powerCommand("stop", "shut down VMs or containers (clean shutdown, --kill for a hard stop)",
	[]cli.Flag{
		&cli.BoolFlag{Name: "force", Aliases: []string{"f"}, Usage: "kill the guest if it is still running after --timeout"},
		&cli.BoolFlag{Name: "kill", Aliases: []string{"k"}, Usage: "hard stop right away, without asking the guest OS"},
		&cli.DurationFlag{Name: "timeout", Value: 3 * time.Minute, Usage: "how long to wait for the shutdown"},
	},
	func(ctx *cli.Context, c *pve.Client, g pve.Guest) ui.Result {
		if !g.Running() && g.Status != "paused" {
			return ui.Skip("already stopped")
		}
		if ctx.Bool("kill") {
			return runTask(c, 2*time.Minute, "killed", func(cx context.Context) (string, error) {
				return c.Stop(cx, g)
			})
		}
		timeout := ctx.Duration("timeout")
		return runTask(c, timeout+30*time.Second, "stopped", func(cx context.Context) (string, error) {
			return c.Shutdown(cx, g, timeout, ctx.Bool("force"))
		})
	})

var cmdReboot = powerCommand("reboot", "reboot running VMs or containers",
	[]cli.Flag{
		&cli.DurationFlag{Name: "timeout", Value: 3 * time.Minute, Usage: "how long to wait for the shutdown part"},
	},
	func(ctx *cli.Context, c *pve.Client, g pve.Guest) ui.Result {
		if !g.Running() {
			return ui.Skip("not running")
		}
		timeout := ctx.Duration("timeout")
		return runTask(c, timeout+2*time.Minute, "rebooted", func(cx context.Context) (string, error) {
			return c.Reboot(cx, g, timeout)
		})
	})
