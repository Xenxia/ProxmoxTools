package cli

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/urfave/cli/v2"
)

// Version est injectée au build par la CI (-ldflags "-X vm-cli/cli.Version=...")
// à partir de tool.conf. "dev" pour un build local.
var Version = "dev"

func Init() {

    app := &cli.App{
        Name: "VM-cli",
        Version: Version,
        Usage: "Application to merge the 'qm', 'pct' and 'vz' commands from proxmox",
        HelpName: "vm",
        Compiled: time.Now(),
        Commands: []*cli.Command{
            &cliList,
            &cliConfig,
            &cliStart,
            &cliStop,
            &cliReboot,
            {
                Name: "delete",
            },
            {
                Name: "clone",
            },
            {
                Name: "backup",
            },
        },
    }
    cli.VersionPrinter = func(cCtx *cli.Context) {
        fmt.Fprintf(cCtx.App.Writer, "%s\n", cCtx.App.Version)
    }


    if err := app.Run(os.Args); err != nil {
        log.Fatal(err)
    }

    // return app
}