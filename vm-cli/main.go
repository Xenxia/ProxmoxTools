// vm is a single CLI for Proxmox VMs (qm) and containers (pct).
package main

import (
	"os"

	"vm-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args))
}
