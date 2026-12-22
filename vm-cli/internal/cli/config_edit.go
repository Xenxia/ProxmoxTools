package cli

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

func timeoutFlag() cli.Flag {
	return &cli.DurationFlag{Name: "timeout", Value: 10 * time.Minute, Usage: "how long to wait for the change"}
}

var cmdConfigSet = &cli.Command{
	Name:  "set",
	Usage: "change parameters of a VM or container",
	UsageText: "vm config set <vmid> <key>=<value>...\n" +
		"vm config set 100 cores=4 memory=8192 onboot=1\n" +
		"vm config set 100 net0.tag=20            change one option, keep the others\n" +
		"vm config set 100 scsi0.size=+10G        grow a disk (it cannot shrink)",
	Description: "<key>=<value> replaces the whole value, <key>.<option>=<value> one option of it.\n" +
		"Quote the values that contain ';' or spaces: 'boot=order=scsi0;net0'.\n\n" +
		paramsHelp(func(Param) bool { return true }),
	Flags: []cli.Flag{timeoutFlag()},
	Action: func(ctx *cli.Context) error {
		return editConfig(ctx, planSet)
	},
}

var cmdConfigAdd = &cli.Command{
	Name:  "add",
	Usage: "add a disk, a network card or another device",
	UsageText: "vm config add <vmid> <device>=<value>...\n" +
		"vm config add 100 scsi=local-lvm:32            new 32 GiB disk\n" +
		"vm config add 100 net=virtio,bridge=vmbr0\n" +
		"vm config add 101 mp=local-lvm:8,mp=/data      new 8 GiB mount point",
	Description: "The first free number is used; net2=... asks for a given one and never replaces it.\n\n" +
		paramsHelp(addable),
	Flags: []cli.Flag{timeoutFlag()},
	Action: func(ctx *cli.Context) error {
		return editConfig(ctx, planAdd)
	},
}

var cmdConfigDelete = &cli.Command{
	Name:    "delete",
	Aliases: []string{"rm"},
	Usage:   "remove parameters or devices of a VM or container",
	UsageText: "vm config delete <vmid> <key>...\n" +
		"vm config delete 100 net1 description\n" +
		"vm config delete 100 net0.tag        remove one option, keep the others\n" +
		"vm config delete 100 unused0         erase a detached disk (asks first)",
	Description: "A removed parameter goes back to its Proxmox default.\n" +
		"A removed disk is detached: Proxmox keeps it as unusedN until that is deleted too.",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "do not ask before erasing a disk"},
		timeoutFlag(),
	},
	Action: func(ctx *cli.Context) error {
		return editConfig(ctx, planDelete)
	},
}

// addable reports whether 'config add' handles the parameter: the devices,
// numbered or unique (efidisk0).
func addable(p Param) bool {
	return p.ReadOnly == "" && (p.Count > 0 || strings.HasSuffix(p.Name, "0"))
}

// configPlan is what a command is about to change.
type configPlan struct {
	set    map[string]string
	del    []string
	resize [][2]string // disk, size
	erase  []string    // disks whose data is lost
	done   []string    // what to report
}

func editConfig(ctx *cli.Context, plan func(pve.GuestType, map[string]any, []string) (*configPlan, error)) error {
	if ctx.NArg() < 2 {
		return cli.Exit(fmt.Sprintf("missing parameters (see: %s --help)", ctx.Command.HelpName), 2)
	}
	c, g, err := oneGuest(ctx)
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := ui.Spin("Reading the configuration of "+g.Label(), func() error {
		cfg, err = c.Config(ctx.Context, g, pve.ConfigOptions{})
		return err
	}); err != nil {
		return err
	}
	p, err := plan(g.Type, cfg, ctx.Args().Tail())
	if err != nil {
		return cli.Exit(err.Error(), 2)
	}
	if len(p.erase) > 0 && !ctx.Bool("yes") {
		if err := confirmErase(g, cfg, p.erase); err != nil {
			return err
		}
	}

	timeout := ctx.Duration("timeout")
	failed := ui.Run([]pve.Guest{g}, 1, func(g pve.Guest) string { return "Configure " + g.Label() }, func(g pve.Guest, _ func(string)) ui.Result {
		done := strings.Join(p.done, ", ")
		var warnings []string
		if len(p.set) > 0 || len(p.del) > 0 {
			digest, _ := cfg["digest"].(string)
			warn, err := waitChange(c, timeout, func(cx context.Context) (string, error) {
				return c.UpdateConfig(cx, g, pve.ConfigUpdate{Set: p.set, Delete: p.del, Digest: digest})
			})
			if err != nil {
				return ui.Fail(err)
			}
			if warn != "" {
				warnings = append(warnings, warn)
			}
		}
		for _, r := range p.resize {
			warn, err := waitChange(c, timeout, func(cx context.Context) (string, error) {
				return c.ResizeDisk(cx, g, r[0], r[1])
			})
			if err != nil {
				return ui.Fail(fmt.Errorf("resize %s: %w", r[0], err))
			}
			if warn != "" {
				warnings = append(warnings, warn)
			}
		}
		if g.Running() {
			pending, err := c.PendingKeys(context.Background(), g)
			if err != nil {
				warnings = append(warnings, "cannot tell if a restart is needed: "+err.Error())
			} else if keys := p.touched(pending); len(keys) > 0 {
				warnings = append(warnings, "after the next stop and start: "+strings.Join(keys, ", "))
			}
		}
		if len(warnings) > 0 {
			return ui.Warn("%s (%s)", done, strings.Join(warnings, "; "))
		}
		return ui.Done("%s", done)
	})
	return failures(failed, 1)
}

// waitChange starts a change and waits for its task, if it has one.
func waitChange(c *pve.Client, timeout time.Duration, start func(context.Context) (string, error)) (string, error) {
	ctx := context.Background()
	upid, err := start(ctx)
	if err != nil || upid == "" {
		return "", err
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return c.WaitTask(ctx, upid)
}

// touched keeps the keys changed by the plan.
func (p *configPlan) touched(keys []string) []string {
	var out []string
	for _, k := range keys {
		_, changed := p.set[k]
		for _, d := range p.del {
			changed = changed || d == k
		}
		if changed {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// confirmErase asks before deleting the data of detached disks.
func confirmErase(g pve.Guest, cfg map[string]any, keys []string) error {
	if !ui.IsTTY(os.Stdin) {
		return cli.Exit("no terminal to confirm: add --yes", 2)
	}
	fmt.Println()
	for _, k := range keys {
		fmt.Printf("  %s  %s  %v\n", ui.Paint(ui.Red, "will be erased:"), k, cfg[k])
	}
	fmt.Println()
	if a := ui.Ask(os.Stdin, fmt.Sprintf("Type %s to erase these disks of %s: ", ui.Paint(ui.Bold, "yes"), g.Label())); a != "yes" {
		return cli.Exit("cancelled, nothing was changed", 1)
	}
	return nil
}

// splitAssign reads "key=value" or "key.option=value".
func splitAssign(arg string) (key, opt, value string, err error) {
	key, value, ok := strings.Cut(arg, "=")
	if !ok || key == "" {
		return "", "", "", fmt.Errorf("%q: expected <key>=<value>", arg)
	}
	if value == "" {
		return "", "", "", fmt.Errorf("%s: empty value (to remove it: vm config delete <vmid> %s)", key, key)
	}
	key, opt, dotted := strings.Cut(key, ".")
	if dotted && opt == "" {
		return "", "", "", fmt.Errorf("%q: missing option name after the dot", arg)
	}
	return key, opt, value, nil
}

// lookup finds a parameter that can be written, with its number when needed.
func lookup(t pve.GuestType, key string) (Param, int, error) {
	p, i, err := findParam(t, key)
	if err != nil {
		return p, i, err
	}
	if p.ReadOnly != "" {
		return p, i, fmt.Errorf("%s cannot be set: %s", key, p.ReadOnly)
	}
	return p, i, nil
}

func planSet(t pve.GuestType, cfg map[string]any, args []string) (*configPlan, error) {
	p := &configPlan{set: map[string]string{}}
	for _, arg := range args {
		key, opt, value, err := splitAssign(arg)
		if err != nil {
			return nil, err
		}
		par, i, err := lookup(t, key)
		if err != nil {
			return nil, err
		}
		if par.Count > 0 && i < 0 {
			return nil, fmt.Errorf("%s needs a number, e.g. %s0 (to add one: vm config add)", key, key)
		}
		if opt == "" {
			p.set[key] = encodeValue(key, value)
			p.done = append(p.done, key+" set")
			continue
		}
		cur, ok := p.current(cfg, key)
		if !ok && par.Count > 0 {
			return nil, fmt.Errorf("%s does not exist (to add it: vm config add)", key)
		}
		if opt == "size" && par.isDisk() {
			if !ok {
				return nil, fmt.Errorf("%s does not exist", key)
			}
			p.resize = append(p.resize, [2]string{key, value})
			p.done = append(p.done, key+" resized")
			continue
		}
		p.set[key] = setOption(par, cur, opt, value)
		p.done = append(p.done, key+"."+opt+" set")
	}
	return p, nil
}

func planAdd(t pve.GuestType, cfg map[string]any, args []string) (*configPlan, error) {
	p := &configPlan{set: map[string]string{}}
	for _, arg := range args {
		key, opt, value, err := splitAssign(arg)
		if err != nil {
			return nil, err
		}
		par, i, err := lookup(t, key)
		if err != nil {
			return nil, err
		}
		// numa is a switch, but also the name of the numa0..numa7 nodes.
		if !addable(par) {
			if dev, _, err := lookup(t, key+"0"); err == nil && dev.Count > 0 {
				par, i = dev, -1
			}
		}
		if opt != "" || !addable(par) {
			return nil, fmt.Errorf("%s is not a device: use vm config set", strings.SplitN(arg, "=", 2)[0])
		}
		if par.Count > 0 && i < 0 {
			for i = 0; i < par.Count; i++ {
				if _, used := p.current(cfg, fmt.Sprintf("%s%d", par.Name, i)); !used {
					break
				}
			}
			if i == par.Count {
				return nil, fmt.Errorf("no free %s: all %d are used", par.Name, par.Count)
			}
			key = fmt.Sprintf("%s%d", par.Name, i)
		} else if _, used := p.current(cfg, key); used {
			return nil, fmt.Errorf("%s already exists (to change it: vm config set)", key)
		}
		// A container card needs the interface name.
		if t == pve.LXC && par.Name == "net" {
			if _, ok := getOption(par, value, "name"); !ok {
				value = fmt.Sprintf("name=eth%d,%s", i, value)
			}
		}
		p.set[key] = value
		p.done = append(p.done, key+" added")
	}
	return p, nil
}

func planDelete(t pve.GuestType, cfg map[string]any, args []string) (*configPlan, error) {
	p := &configPlan{set: map[string]string{}}
	deleted := map[string]bool{}
	for _, arg := range args {
		key, opt, dotted := strings.Cut(arg, ".")
		if strings.Contains(arg, "=") || (dotted && opt == "") {
			return nil, fmt.Errorf("%q: expected a parameter name", arg)
		}
		par, i, err := findParam(t, key)
		if err != nil {
			return nil, err
		}
		if par.ReadOnly != "" && par.Name != "unused" {
			return nil, fmt.Errorf("%s cannot be deleted: %s", key, par.ReadOnly)
		}
		if par.Count > 0 && i < 0 {
			return nil, fmt.Errorf("%s needs a number, e.g. %s0", key, key)
		}
		// Proxmox only knows this alias when setting it.
		if key == "cdrom" {
			key = "ide2"
		}
		cur, ok := p.current(cfg, key)
		if !ok {
			return nil, fmt.Errorf("%s is not set", key)
		}
		if deleted[key] {
			continue
		}
		if dotted {
			rest, ok := deleteOption(par, cur, opt)
			if !ok {
				return nil, fmt.Errorf("%s has no option %s", key, opt)
			}
			if rest == "" {
				return nil, fmt.Errorf("%s is the only option of %s: delete %s", opt, key, key)
			}
			p.set[key] = rest
			p.done = append(p.done, key+"."+opt+" deleted")
			continue
		}
		if _, changed := p.set[key]; changed {
			return nil, fmt.Errorf("%s: delete it or one of its options, not both", key)
		}
		deleted[key] = true
		p.del = append(p.del, key)
		if par.Name == "unused" {
			p.erase = append(p.erase, key)
			p.done = append(p.done, key+" erased")
		} else {
			p.done = append(p.done, key+" deleted")
		}
	}
	return p, nil
}

// current is the value of a key once the changes already planned are made.
func (p *configPlan) current(cfg map[string]any, key string) (string, bool) {
	if v, ok := p.set[key]; ok {
		return v, true
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return "", false
	}
	if s, ok := v.(string); ok {
		return s, true
	}
	return formatValue("", v), true
}

// encodeValue turns SSH keys into the URL-encoded form the API stores.
func encodeValue(key, value string) string {
	if key == "sshkeys" && strings.Contains(value, " ") {
		return strings.ReplaceAll(url.QueryEscape(strings.TrimSpace(value)), "+", "%20")
	}
	return value
}

// A value such as "virtio=AA:BB,bridge=vmbr0,tag=5" is a list of options. The
// default option may be written without its name ("local-lvm:disk,ssd=1").

// optionIndex finds an option in the split value, -1 when it is missing.
func optionIndex(p Param, items []string, opt string) int {
	for i, it := range items {
		name, _, named := strings.Cut(it, "=")
		if !named {
			name = p.Default
		}
		if name == opt {
			return i
		}
	}
	return -1
}

func splitOptions(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}

func getOption(p Param, value, opt string) (string, bool) {
	items := splitOptions(value)
	i := optionIndex(p, items, opt)
	if i < 0 {
		return "", false
	}
	_, v, named := strings.Cut(items[i], "=")
	if !named {
		v = items[i]
	}
	return v, true
}

// setOption replaces or appends one option.
func setOption(p Param, value, opt, v string) string {
	items := splitOptions(value)
	if i := cardIndex(p, items); i >= 0 && (opt == "model" || opt == "macaddr") {
		model, mac, _ := strings.Cut(items[i], "=")
		if opt == "model" {
			model = v
		} else {
			mac = v
		}
		items[i] = model
		if mac != "" {
			items[i] += "=" + mac
		}
		return strings.Join(items, ",")
	}
	item := opt + "=" + v
	if i := optionIndex(p, items, opt); i >= 0 {
		items[i] = item
	} else {
		items = append(items, item)
	}
	return strings.Join(items, ",")
}

// deleteOption removes one option.
func deleteOption(p Param, value, opt string) (string, bool) {
	items := splitOptions(value)
	i := optionIndex(p, items, opt)
	if i < 0 {
		return value, false
	}
	return strings.Join(append(items[:i:i], items[i+1:]...), ","), true
}

// cardIndex finds the "virtio=AA:BB" item of a VM network card, where Proxmox
// joins the model and the MAC address. -1 for any other parameter.
func cardIndex(p Param, items []string) int {
	if p.Name != "net" || p.Default != "model" {
		return -1
	}
	for i, it := range items {
		name, v, named := strings.Cut(it, "=")
		if !named || strings.Count(v, ":") == 5 && name != "macaddr" {
			return i
		}
	}
	return -1
}
