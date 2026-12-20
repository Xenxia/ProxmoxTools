package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var cmdConsole = &cli.Command{
	Name:      "console",
	Usage:     "open the console of a container (pct console) or the serial terminal of a VM (qm terminal)",
	UsageText: "vm console <vmid>\nonly on the node that runs the guest; leave with Ctrl+a q",
	Action: func(ctx *cli.Context) error {
		c, g, err := oneGuest(ctx)
		if err != nil {
			return err
		}
		if !c.Local() {
			return cli.Exit("console needs to run on the Proxmox node (it uses pct/qm), not through the API", 2)
		}
		if host, _ := os.Hostname(); host != g.Node {
			return cli.Exit(fmt.Sprintf("%s runs on node %s: open the console from there", g.Label(), g.Node), 2)
		}
		if !g.Running() {
			return cli.Exit(g.Label()+" is not running", 2)
		}
		id := strconv.Itoa(g.VMID)
		var cmd *exec.Cmd
		if g.Type == pve.LXC {
			cmd = exec.Command("pct", "console", id, "--escape", "^a")
		} else {
			fmt.Println(ui.Paint(ui.Gray, "needs a serial port on the VM (serial0: socket)"))
			cmd = exec.Command("qm", "terminal", id, "--escape", "^a")
		}
		fmt.Println(ui.Paint(ui.Yellow, "leave with Ctrl+a q"))
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	},
}
