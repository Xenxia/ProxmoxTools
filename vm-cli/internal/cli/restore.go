package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/selector"
	"vm-cli/internal/ui"
)

var cmdRestore = &cli.Command{
	Name:  "restore",
	Usage: "restore a VM or container from a backup (qmrestore, pct restore)",
	UsageText: "vm restore ls [vmid...]                     list the backups and their storage\n" +
		"vm restore <vmid> [backup] [options] [<key>=<value>...]\n" +
		"vm restore 100                              latest backup of 100, over 100 (asks first)\n" +
		"vm restore 100 local:backup/vzdump-qemu-100-2026_01_31-02_00_00.vma.zst\n" +
		"vm restore 120 --from 100 --unique name=web-test memory=2048\n" +
		"zstdcat x.vma.zst | vm restore 120 - --type vm",
	Description: "[backup] is a volume shown by 'vm restore ls', its file name, a path on the node, or - for stdin.\n" +
		"Without it, the latest backup that the node can read is used.\n" +
		"<key>=<value> replaces a parameter of the saved configuration (list: vm config set --help).\n" +
		"The disks of a VM cannot be replaced. For a container, rootfs=STORAGE:GIB and mpN=... can,\n" +
		"and the mount points that are not given are then not restored.",
	Subcommands: []*cli.Command{newArchiveList("restore")},
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "from", Usage: "use the latest backup of this `vmid` instead"},
		&cli.StringFlag{Name: "storage", Aliases: []string{"s"}, Usage: "storage for the restored disks (default: the original one; asks when it cannot be used)"},
		&cli.StringFlag{Name: "node", Aliases: []string{"n"}, Usage: "node for a new guest"},
		&cli.StringFlag{Name: "type", Usage: "vm or ct, when the name of the backup does not tell"},
		&cli.BoolFlag{Name: "force", Aliases: []string{"f", "yes", "y"}, Usage: "overwrite an existing guest without asking"},
		&cli.BoolFlag{Name: "unique", Aliases: []string{"u"}, Usage: "new random MAC addresses, for a copy that runs next to the original"},
		&cli.BoolFlag{Name: "start", Usage: "start the guest after the restore"},
		&cli.StringFlag{Name: "pool", Usage: "add the guest to this pool"},
		&cli.IntFlag{Name: "bwlimit", Usage: "I/O limit in KiB/s, 0 = none"},
		&cli.BoolFlag{Name: "ha-managed", Usage: "add the guest as a HA resource (recent Proxmox versions)"},
		&cli.BoolFlag{Name: "allow-identity-mismatch", Usage: "overwrite a guest whose uid is not the one of the backup (recent Proxmox versions)"},
		&cli.BoolFlag{Name: "live-restore", Usage: "VM only: start at once and restore in the background (Proxmox Backup Server)"},
		&cli.BoolFlag{Name: "ignore-unpack-errors", Usage: "CT only: ignore the errors when extracting the backup"},
		&cli.StringFlag{Name: "password", Usage: "CT only: new root password (visible in the process list)"},
		&cli.StringFlag{Name: "ssh-public-keys", Usage: "CT only: `file` of public SSH keys for root"},
		&cli.DurationFlag{Name: "timeout", Value: 6 * time.Hour, Usage: "how long to wait for the restore"},
	},
	Action: restore,
}

var overrideArg = regexp.MustCompile(`^[a-z][a-z0-9_.-]*=`)

func restore(ctx *cli.Context) error {
	var pos, sets []string
	for _, a := range ctx.Args().Slice() {
		if overrideArg.MatchString(a) {
			sets = append(sets, a)
		} else {
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 {
		return cli.Exit("missing VMID (see: vm restore --help)", 2)
	}
	if len(pos) > 2 {
		return cli.Exit("usage: vm restore <vmid> [backup] [options] [<key>=<value>...]", 2)
	}
	backup := ""
	if len(pos) == 2 {
		backup = pos[1]
	}
	if backup != "" && ctx.IsSet("from") {
		return cli.Exit("use --from or a backup, not both", 2)
	}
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
	vmid, err := restoreID(pos[0], guests)
	if err != nil {
		return cli.Exit(err.Error(), 2)
	}
	// target is the guest to overwrite, nil when the VMID is free.
	var target *pve.Guest
	for i := range guests {
		if guests[i].VMID == vmid {
			target = &guests[i]
		}
	}
	node := ctx.String("node")
	if target != nil {
		if node != "" && node != target.Node {
			return cli.Exit(fmt.Sprintf("%s is on node %s: it is restored there", target.Label(), target.Node), 2)
		}
		if target.Running() {
			return cli.Exit(fmt.Sprintf("%s is running: stop it first (vm stop %d)", target.Label(), vmid), 2)
		}
		node = target.Node
		if typ == "" && backup == "" {
			typ = target.Type
		}
	}

	o := pve.RestoreOptions{
		VMID:                  vmid,
		Storage:               ctx.String("storage"),
		Force:                 target != nil,
		Unique:                ctx.Bool("unique"),
		AllowIdentityMismatch: ctx.Bool("allow-identity-mismatch"),
		Pool:                  ctx.String("pool"),
		Start:                 ctx.Bool("start"),
		HAManaged:             ctx.Bool("ha-managed"),
		LiveRestore:           ctx.Bool("live-restore"),
		IgnoreUnpackErrors:    ctx.Bool("ignore-unpack-errors"),
		Password:              ctx.String("password"),
	}
	if ctx.IsSet("bwlimit") {
		n := ctx.Int("bwlimit")
		o.BWLimit = &n
	}

	source := backup // shown to the user
	switch {
	case backup == "-":
		if !c.Local() {
			return cli.Exit("a restore from stdin needs to run on the Proxmox node, not through the API", 2)
		}
		host, _ := os.Hostname()
		if node != "" && node != host {
			return cli.Exit(fmt.Sprintf("a restore from stdin runs on this node (%s), not on %s", host, node), 2)
		}
		node, o.Archive, source = host, "-", "stdin"
	case strings.HasPrefix(backup, "/"):
		if typ == "" {
			typ = pve.ArchiveType(backup)
		}
		if node == "" {
			if node, err = defaultNode(ctx, c); err != nil {
				return err
			}
		}
		o.Archive = backup
	default:
		from := vmid
		if ctx.IsSet("from") {
			if from, err = restoreID(ctx.String("from"), guests); err != nil {
				return cli.Exit("--from: "+err.Error(), 2)
			}
		}
		a, err := findArchive(ctx, c, backup, from, typ, node)
		if err != nil {
			return err
		}
		if node == "" {
			node = a.Nodes[0]
			if host, _ := os.Hostname(); c.Local() && a.OnNode(host) {
				node = host
			}
		}
		if a.Type != "" {
			if typ != "" && typ != a.Type {
				return cli.Exit(fmt.Sprintf("%s is the backup of a %s, not a %s", a.VolID, a.Type.Short(), typ.Short()), 2)
			}
			typ = a.Type
		}
		o.Archive = a.VolID
		source = a.VolID + " of " + archiveDate(a)
	}
	if typ == "" {
		return cli.Exit("cannot tell if this is the backup of a VM or a container: add --type vm or --type ct", 2)
	}
	if target != nil && target.Type != typ {
		return cli.Exit(fmt.Sprintf("this is the backup of a %s, but %d is a %s: use another VMID", typ.Short(), vmid, target.Type.Short()), 2)
	}
	o.Type, o.Node = typ, node

	if o.Set, err = restoreOverrides(typ, sets); err != nil {
		return cli.Exit(err.Error(), 2)
	}
	if file := ctx.String("ssh-public-keys"); file != "" {
		keys, err := os.ReadFile(file)
		if err != nil {
			return cli.Exit("--ssh-public-keys: "+err.Error(), 2)
		}
		o.SSHKeys = string(keys)
		if o.Archive == "-" {
			o.SSHKeys = file // pct reads the file itself
		}
	}
	if o.Archive == "-" {
		if typ == pve.QEMU && len(o.Set) > 0 {
			return cli.Exit("qmrestore cannot change the configuration of a VM restored from stdin: use vm config set afterwards", 2)
		}
		if typ == pve.LXC && o.Set["rootfs"] == "" {
			return cli.Exit("a container restored from stdin needs its root disk, e.g. rootfs=local-lvm:8", 2)
		}
	}
	if _, err := pve.RestoreParams(o); err != nil {
		return cli.Exit(err.Error(), 2)
	}

	dest, err := restoreStorage(ctx, c, &o)
	if err != nil {
		return err
	}
	if target != nil && !ctx.Bool("force") {
		if err := confirmRestore(*target, source, dest); err != nil {
			return err
		}
	}
	if o.Archive == "-" {
		return restoreStdin(o)
	}
	label := fmt.Sprintf("Restore %s %d on %s, storage %s, from %s", typ.Short(), vmid, node, dest, source)
	failed := ui.Run([]pve.RestoreOptions{o}, 1, func(pve.RestoreOptions) string { return label }, func(o pve.RestoreOptions, _ func(string)) ui.Result {
		return runTask(c, ctx.Duration("timeout"), "done", func(cx context.Context) (string, error) {
			return c.Restore(cx, o)
		})
	})
	return failures(failed, 1)
}

// restoreID reads the VMID, used or not, or the name of an existing guest.
func restoreID(arg string, guests []pve.Guest) (int, error) {
	if id, err := strconv.Atoi(arg); err == nil {
		if id < 100 {
			return 0, fmt.Errorf("the VMID must be a number from 100 up")
		}
		return id, nil
	}
	gs, err := selector.Select([]string{arg}, guests)
	if err != nil {
		return 0, err
	}
	if len(gs) != 1 || selector.IsAll([]string{arg}) {
		return 0, fmt.Errorf("this command takes a single VMID")
	}
	return gs[0].VMID, nil
}

// findArchive finds the named backup, or the latest one of a VMID when name is
// empty. node limits the search to what this node can read.
func findArchive(ctx *cli.Context, c *pve.Client, name string, vmid int, typ pve.GuestType, node string) (pve.Archive, error) {
	f := pve.ArchiveFilter{}
	if name == "" {
		f.VMID = vmid
	} else if storage, _, ok := strings.Cut(name, ":"); ok {
		f.Storage = storage
	}
	list, warnings, err := loadArchives(ctx, c, f)
	if err != nil {
		return pve.Archive{}, err
	}
	printArchiveWarnings(warnings)

	var found, elsewhere []pve.Archive
	for _, a := range list {
		if name == "" {
			if a.VMID != vmid || (typ != "" && a.Type != typ) {
				continue
			}
		} else if a.VolID != name && !strings.HasSuffix(a.VolID, "/"+name) {
			continue
		}
		if node != "" && !a.OnNode(node) {
			elsewhere = append(elsewhere, a)
			continue
		}
		found = append(found, a)
	}
	switch {
	case len(found) == 0 && len(elsewhere) > 0:
		a := elsewhere[0]
		return a, cli.Exit(fmt.Sprintf("%s is only readable from node %s, not from %s", a.VolID, strings.Join(a.Nodes, ", "), node), 2)
	case len(found) == 0 && name != "":
		return pve.Archive{}, cli.Exit(fmt.Sprintf("backup %q not found (see: vm restore ls)", name), 2)
	case len(found) == 0:
		return pve.Archive{}, cli.Exit(fmt.Sprintf("no backup of %d (see: vm restore ls)", vmid), 2)
	case len(found) > 1 && name != "":
		var where []string
		for _, a := range found {
			where = append(where, a.VolID+" on "+a.Nodes[0])
		}
		return pve.Archive{}, cli.Exit(fmt.Sprintf("several backups match: %s: give the full volume, or --node", strings.Join(where, ", ")), 2)
	}
	// Archives sorts the newest first.
	if name == "" && len(elsewhere) > 0 && elsewhere[0].Created > found[0].Created {
		a := elsewhere[0]
		printArchiveWarnings([]string{fmt.Sprintf("a newer backup (%s) is only readable from node %s: %s", archiveDate(a), strings.Join(a.Nodes, ", "), a.VolID)})
	}
	return found[0], nil
}

// defaultNode is where a new guest goes when nothing tells it: this node, or
// the only node there is.
func defaultNode(ctx *cli.Context, c *pve.Client) (string, error) {
	if c.Local() {
		return os.Hostname()
	}
	nodes, err := c.Nodes(ctx.Context)
	if err != nil {
		return "", err
	}
	if len(nodes) != 1 {
		return "", cli.Exit("add --node: the node that has this file", 2)
	}
	return nodes[0].Node, nil
}

// restoreOverrides checks the <key>=<value> arguments.
func restoreOverrides(t pve.GuestType, args []string) (map[string]string, error) {
	set := map[string]string{}
	mounts := false
	for _, arg := range args {
		key, opt, value, err := splitAssign(arg)
		if err != nil {
			return nil, err
		}
		if opt != "" {
			return nil, fmt.Errorf("%s.%s: give the whole value of %s, or use vm config set after the restore", key, opt, key)
		}
		// Only settable when the container is created, so here.
		if t == pve.LXC && key == "unprivileged" {
			set[key] = value
			continue
		}
		p, i, err := lookup(t, key)
		if err != nil {
			return nil, err
		}
		if p.Count > 0 && i < 0 {
			return nil, fmt.Errorf("%s needs a number, e.g. %s0", key, key)
		}
		if t == pve.QEMU && p.isDisk() {
			return nil, fmt.Errorf("%s: the disks of a VM come from the backup, use --storage to move them", key)
		}
		mounts = mounts || p.Name == "mp"
		set[key] = encodeValue(key, value)
	}
	if mounts && set["rootfs"] == "" {
		return nil, fmt.Errorf("mount points need rootfs too, e.g. rootfs=local-lvm:8")
	}
	return set, nil
}

// confirmRestore asks to type the VMID before overwriting a guest.
func confirmRestore(g pve.Guest, source, dest string) error {
	if !ui.IsTTY(os.Stdin) {
		return cli.Exit(fmt.Sprintf("%s exists and would be overwritten: add --force", g.Label()), 2)
	}
	fmt.Println()
	fmt.Printf("  %s  %s  %s\n", ui.Paint(ui.Red, "will be overwritten:"), g.Label(), ui.Paint(ui.Gray, "on "+g.Node+", its current disks are lost"))
	fmt.Printf("  %s  %s\n", ui.Paint(ui.Cyan, "with the backup:    "), source)
	fmt.Printf("  %s  %s\n\n", ui.Paint(ui.Cyan, "restored on storage:"), dest)
	id := strconv.Itoa(g.VMID)
	if a := ui.Ask(os.Stdin, fmt.Sprintf("Type %s to overwrite %s: ", ui.Paint(ui.Bold, id), g.Name)); a != id {
		return cli.Exit("cancelled, nothing was changed", 1)
	}
	fmt.Println()
	return nil
}

// restoreStdin runs qmrestore or pct with our stdin and output.
func restoreStdin(o pve.RestoreOptions) error {
	args, err := pve.RestoreCommand(o)
	if err != nil {
		return err
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", args[0], err)
	}
	return nil
}
