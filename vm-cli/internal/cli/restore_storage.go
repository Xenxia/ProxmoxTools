package cli

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

// restoreStorage makes sure the restored disks go to a storage of the node
// that accepts them, and asks which one to use when nothing usable is known.
// It sets o.Storage when the Proxmox default does not fit, and returns the
// destination to show to the user.
func restoreStorage(ctx *cli.Context, c *pve.Client, o *pve.RestoreOptions) (string, error) {
	var all []pve.NodeStorage
	err := ui.Spin("Checking the storages of "+o.Node, func() (err error) {
		all, err = c.NodeStorages(ctx.Context, o.Node)
		return err
	})
	if err != nil {
		return "", err
	}
	check := func(names ...string) error {
		for _, name := range names {
			if err := storageProblem(all, name, o.Type, o.Node); err != nil {
				return cli.Exit(fmt.Sprintf("%v (%s)", err, usableNames(all, o.Type)), 2)
			}
		}
		return nil
	}

	// The volumes given for a container name their own storage.
	given, needDefault := volumeStorages(o.Type, o.Set)
	if err := check(given...); err != nil {
		return "", err
	}
	if o.Storage != "" {
		if err := check(o.Storage); err != nil {
			return "", err
		}
		if !needDefault {
			return strings.Join(given, ", "), nil
		}
		return strings.Join(addName(given, o.Storage), ", "), nil
	}
	if !needDefault {
		return strings.Join(given, ", "), nil
	}

	if o.Archive == "-" {
		if o.Type == pve.QEMU {
			return "the storage written in the backup", nil // unknown until it is read
		}
		return "", cli.Exit("add --storage: a size alone does not tell where to create the disk", 2)
	}

	original, reason := originalStorages(ctx, c, *o)
	if reason == "" {
		for _, name := range original {
			if err := storageProblem(all, name, o.Type, o.Node); err != nil {
				reason = "the original storage cannot be used: " + err.Error()
				break
			}
		}
	}
	if reason == "" {
		if len(original) == 0 {
			return "none, the backup has no disk", nil
		}
		// Proxmox puts the disks of a VM back on their storages by itself, but
		// sends a container to "local".
		if o.Type == pve.LXC {
			o.Storage = original[0]
		}
		return strings.Join(addName(given, original...), ", ") + " (original)", nil
	}

	if o.Storage, err = chooseStorage(all, o.Type, o.Node, reason); err != nil {
		return "", err
	}
	return strings.Join(addName(given, o.Storage), ", "), nil
}

// originalStorages reads in the backup where the disks were. For a container,
// it is the storage of the root disk: Proxmox restores all of them on one.
func originalStorages(ctx *cli.Context, c *pve.Client, o pve.RestoreOptions) (names []string, reason string) {
	var disks []pve.Disk
	err := ui.Spin("Reading the configuration of the backup", func() (err error) {
		disks, err = c.ArchiveDisks(ctx.Context, o.Node, o.Archive)
		return err
	})
	if err != nil {
		return nil, "the original storage cannot be read: " + err.Error()
	}
	for _, d := range disks {
		if o.Type == pve.QEMU || d.Key == "rootfs" {
			names = addName(names, d.Storage)
		}
	}
	if o.Type == pve.LXC && len(names) == 0 {
		return nil, "the backup does not tell the original storage"
	}
	return names, ""
}

var bareSize = regexp.MustCompile(`^\d+(\.\d+)?$`)

// volumeStorages lists the storages named by rootfs=... and mpN=... needDefault
// tells whether some disks still go to the default storage.
func volumeStorages(t pve.GuestType, set map[string]string) (names []string, needDefault bool) {
	if t != pve.LXC || set["rootfs"] == "" {
		return nil, true
	}
	for key, value := range set {
		p, _, err := findParam(t, key)
		if err != nil || !p.isDisk() {
			continue
		}
		volume, _ := getOption(p, value, p.Default)
		if storage, _, ok := strings.Cut(volume, ":"); ok && !strings.HasPrefix(volume, "/") {
			names = addName(names, storage)
		} else if bareSize.MatchString(volume) {
			needDefault = true
		}
	}
	sort.Strings(names)
	return names, needDefault
}

func addName(names []string, more ...string) []string {
next:
	for _, m := range more {
		for _, n := range names {
			if n == m {
				continue next
			}
		}
		names = append(names, m)
	}
	return names
}

// diskKind names what a storage must accept, as the web UI does.
func diskKind(t pve.GuestType) string {
	if t == pve.LXC {
		return "container disks (content type rootdir)"
	}
	return "VM disks (content type images)"
}

// storageProblem tells why a storage cannot receive the disks, nil if it can.
func storageProblem(all []pve.NodeStorage, name string, t pve.GuestType, node string) error {
	for _, s := range all {
		if s.Storage != name {
			continue
		}
		switch {
		case !s.Accepts(t):
			return fmt.Errorf("storage %s does not accept %s", name, diskKind(t))
		case !s.Usable():
			return fmt.Errorf("storage %s is not available on %s", name, node)
		}
		return nil
	}
	return fmt.Errorf("storage %s does not exist on %s", name, node)
}

// usableStorages keeps the storages that can receive the disks.
func usableStorages(all []pve.NodeStorage, t pve.GuestType) []pve.NodeStorage {
	var out []pve.NodeStorage
	for _, s := range all {
		if s.Accepts(t) && s.Usable() {
			out = append(out, s)
		}
	}
	return out
}

func usableNames(all []pve.NodeStorage, t pve.GuestType) string {
	var names []string
	for _, s := range usableStorages(all, t) {
		names = append(names, s.Storage)
	}
	if len(names) == 0 {
		return "no storage of the node accepts " + diskKind(t)
	}
	return "usable: " + strings.Join(names, ", ")
}

// chooseStorage asks which storage to use. The only possible one is taken
// without a question.
func chooseStorage(all []pve.NodeStorage, t pve.GuestType, node, reason string) (string, error) {
	usable := usableStorages(all, t)
	if len(usable) == 0 {
		return "", cli.Exit(fmt.Sprintf("%s; no storage of %s accepts %s", reason, node, diskKind(t)), 2)
	}
	if len(usable) == 1 {
		printArchiveWarnings([]string{fmt.Sprintf("%s; using %s, the only one that accepts %s", reason, usable[0].Storage, diskKind(t))})
		return usable[0].Storage, nil
	}
	if !ui.IsTTY(os.Stdin) {
		return "", cli.Exit(fmt.Sprintf("%s: add --storage (%s)", reason, usableNames(all, t)), 2)
	}

	fmt.Printf("\n%s%s\nStorages of %s for %s:\n\n", ui.Paint(ui.Yellow, "warning: "), reason, node, diskKind(t))
	table := ui.NewTable(os.Stdout, "#", "Storage", "Type", "Free", "Total")
	for i, s := range usable {
		table.Append([]string{strconv.Itoa(i + 1), ui.Paint(ui.Cyan, s.Storage), s.Type, ui.Bytes(s.Avail), ui.Bytes(s.Total)})
	}
	table.Render()
	fmt.Println()
	for {
		a := ui.Ask(os.Stdin, fmt.Sprintf("Restore on which storage? [1-%d, empty to cancel] ", len(usable)))
		if a == "" {
			return "", cli.Exit("cancelled, nothing was changed", 1)
		}
		if name := pickStorage(usable, a); name != "" {
			return name, nil
		}
		fmt.Printf("%q is not in the list\n", a)
	}
}

// pickStorage reads an answer: a name, or a number of the list.
func pickStorage(usable []pve.NodeStorage, answer string) string {
	for _, s := range usable {
		if s.Storage == answer {
			return s.Storage
		}
	}
	if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(usable) {
		return usable[n-1].Storage
	}
	return ""
}
