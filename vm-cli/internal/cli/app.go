// Package cli defines the vm commands.
package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

// Version is set at build time from tool.conf (VERSION_VAR):
// -ldflags "-X vm-cli/internal/cli.Version=x.y.z". "dev" for a local build.
var Version = "dev"

// NewApp builds the vm application.
func NewApp() *cli.App {
	// pvetools reads the last word of `vm --version`: print the bare version.
	cli.VersionPrinter = func(ctx *cli.Context) { fmt.Fprintln(ctx.App.Writer, ctx.App.Version) }
	return &cli.App{
		Name:                 "vm",
		HelpName:             "vm",
		Usage:                "manage Proxmox VMs (qm) and containers (pct) with one command",
		Version:              Version,
		EnableBashCompletion: true,
		// Errors are printed and turned into exit codes by Run, not by urfave.
		ExitErrHandler: func(*cli.Context, error) {},
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "host", EnvVars: []string{"PVE_HOST"}, Usage: "use the REST API of this node (`host[:port]`) instead of the local pvesh"},
			&cli.StringFlag{Name: "token-id", EnvVars: []string{"PVE_TOKEN_ID"}, Usage: "API token id, `user@realm!name`"},
			&cli.StringFlag{Name: "token-secret", EnvVars: []string{"PVE_TOKEN_SECRET"}, Usage: "API token secret"},
			&cli.BoolFlag{Name: "insecure", EnvVars: []string{"PVE_INSECURE"}, Usage: "skip TLS verification (self-signed certificate)"},
			&cli.BoolFlag{Name: "no-color", EnvVars: []string{"NO_COLOR"}, Usage: "disable colors"},
		},
		Before: func(ctx *cli.Context) error {
			if ctx.Bool("no-color") {
				ui.SetColor(false)
			}
			return nil
		},
		Commands: []*cli.Command{
			cmdList,
			cmdAlloc,
			cmdConfig,
			cmdStart,
			cmdStop,
			cmdReboot,
			cmdClone,
			cmdBackup,
			cmdRestore,
			cmdDestroy,
			cmdConsole,
		},
	}
}

// Run runs the app and returns the process exit code.
func Run(args []string) int {
	app := NewApp()
	if err := app.Run(Reorder(app, args)); err != nil {
		if ec, ok := err.(cli.ExitCoder); ok {
			if msg := ec.Error(); msg != "" {
				fmt.Fprintln(os.Stderr, ui.Paint(ui.Red, "error: ")+msg)
			}
			return ec.ExitCode()
		}
		fmt.Fprintln(os.Stderr, ui.Paint(ui.Red, "error: ")+err.Error())
		return 1
	}
	return 0
}

// client picks the transport: the REST API when --host / PVE_HOST is set,
// the local pvesh otherwise.
func client(ctx *cli.Context) (*pve.Client, error) {
	if host := ctx.String("host"); host != "" {
		h, err := pve.NewHTTP(host, ctx.String("token-id"), ctx.String("token-secret"), ctx.Bool("insecure"))
		if err != nil {
			return nil, err
		}
		return pve.New(h), nil
	}
	return pve.New(pve.Pvesh{}), nil
}

// selectGuests loads the guest list and resolves the command arguments.
func selectGuests(ctx *cli.Context) (*pve.Client, []pve.Guest, error) {
	if ctx.NArg() == 0 {
		return nil, nil, cli.Exit("missing VMID (see: "+ctx.Command.HelpName+" --help)", 2)
	}
	c, err := client(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := loadGuests(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	gs, err := selector.Select(ctx.Args().Slice(), all)
	if err != nil {
		return nil, nil, cli.Exit(err.Error(), 2)
	}
	return c, gs, nil
}

// loadGuests reads the guest list behind a spinner.
func loadGuests(ctx *cli.Context, c *pve.Client) (all []pve.Guest, err error) {
	err = ui.Spin("Loading guests", func() error {
		all, err = c.Guests(ctx.Context)
		return err
	})
	return all, err
}

// oneGuest resolves exactly one guest from the first argument.
func oneGuest(ctx *cli.Context) (*pve.Client, pve.Guest, error) {
	if ctx.NArg() == 0 {
		return nil, pve.Guest{}, cli.Exit("missing VMID (see: "+ctx.Command.HelpName+" --help)", 2)
	}
	c, err := client(ctx)
	if err != nil {
		return nil, pve.Guest{}, err
	}
	all, err := loadGuests(ctx, c)
	if err != nil {
		return nil, pve.Guest{}, err
	}
	gs, err := selector.Select([]string{ctx.Args().First()}, all)
	if err != nil {
		return nil, pve.Guest{}, cli.Exit(err.Error(), 2)
	}
	if len(gs) != 1 {
		return nil, pve.Guest{}, cli.Exit("this command takes a single VMID", 2)
	}
	return c, gs[0], nil
}

// runTask starts a task with start, then waits for it and turns the outcome
// into a progress Result.
func runTask(c *pve.Client, timeout time.Duration, okMsg string, start func(context.Context) (string, error)) ui.Result {
	ctx := context.Background()
	upid, err := start(ctx)
	if err != nil {
		return ui.Fail(err)
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	warn, err := c.WaitTask(ctx, upid)
	if err != nil {
		return ui.Fail(err)
	}
	if warn != "" {
		return ui.Warn("%s (%s)", okMsg, warn)
	}
	return ui.Done("%s", okMsg)
}

// failures turns a failed-job count into the exit code.
func failures(n, total int) error {
	if n == 0 {
		return nil
	}
	return cli.Exit(fmt.Sprintf("%d of %d failed", n, total), 1)
}

// Reorder moves the flags written after the arguments of a command in front
// of them, so `vm destroy 101 --yes` works like `vm destroy --yes 101`
// (urfave/cli v2 stops reading flags at the first argument).
func Reorder(app *cli.App, args []string) []string {
	// Skip the program name and the global flags to find the command.
	i := 1
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		if takesValue(app.Flags, args[i]) {
			i++
		}
		i++
	}
	if i >= len(args) {
		return args
	}
	cmd := app.Command(args[i])
	if cmd == nil {
		return args
	}
	for i+1 < len(args) {
		sub := findCommand(cmd.Subcommands, args[i+1])
		if sub == nil {
			break
		}
		cmd = sub
		i++
	}
	out := append([]string{}, args[:i+1]...)
	var flags, rest []string
	rem := args[i+1:]
	for j := 0; j < len(rem); j++ {
		a := rem[j]
		if a == "--" {
			rest = append(rest, rem[j:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			if takesValue(cmd.Flags, a) && j+1 < len(rem) {
				j++
				flags = append(flags, rem[j])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(append(out, flags...), rest...)
}

func findCommand(cmds []*cli.Command, name string) *cli.Command {
	for _, c := range cmds {
		if c.HasName(name) {
			return c
		}
	}
	return nil
}

// takesValue reports whether arg is a known non-boolean flag without "=value".
func takesValue(flags []cli.Flag, arg string) bool {
	if strings.Contains(arg, "=") {
		return false
	}
	name := strings.TrimLeft(arg, "-")
	for _, f := range flags {
		for _, n := range f.Names() {
			if n == name {
				_, isBool := f.(*cli.BoolFlag)
				return !isBool
			}
		}
	}
	return false
}
