package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/urfave/cli/v2"

	"vm-cli/internal/pve"
	"vm-cli/internal/ui"
)

var cmdConfig = &cli.Command{
	Name:        "config",
	Usage:       "show or change the configuration of a VM or container",
	Subcommands: []*cli.Command{cmdConfigShow, cmdConfigSet, cmdConfigAdd, cmdConfigDelete},
	Action: func(ctx *cli.Context) error {
		if ctx.NArg() == 0 {
			return cli.ShowSubcommandHelp(ctx)
		}
		a := ctx.Args().First()
		return cli.Exit(fmt.Sprintf("unknown command %q: use show, set, add or delete, e.g. vm config show %s", a, a), 2)
	},
}

var cmdConfigShow = &cli.Command{
	Name:      "show",
	Usage:     "show the configuration of a VM or container, grouped by section",
	UsageText: "vm config show <vmid> [--current] [--snapshot name] [--json]",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "current", Usage: "running values instead of pending changes"},
		&cli.StringFlag{Name: "snapshot", Usage: "configuration saved in this snapshot"},
		&cli.BoolFlag{Name: "json", Usage: "print the raw configuration as JSON"},
	},
	Action: func(ctx *cli.Context) error {
		c, g, err := oneGuest(ctx)
		if err != nil {
			return err
		}
		var cfg map[string]any
		err = ui.Spin("Reading the configuration of "+g.Label(), func() error {
			cfg, err = c.Config(ctx.Context, g, pve.ConfigOptions{
				Current:  ctx.Bool("current"),
				Snapshot: ctx.String("snapshot"),
			})
			return err
		})
		if err != nil {
			return err
		}
		if ctx.Bool("json") {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(cfg)
		}

		fmt.Printf("\n%s  %s\n\n", ui.Paint(ui.Bold, g.Label()), ui.Paint(ui.Gray, "node "+g.Node+", "+g.Status))
		t := ui.NewTable(os.Stdout, "Section", "Key", "Value")
		last := ""
		for _, e := range ConfigEntries(cfg) {
			sec := ""
			if e.Section != last {
				sec, last = ui.Paint(ui.Cyan, e.Section), e.Section
			}
			t.Append([]string{sec, e.Key, e.Value})
		}
		t.Render()
		fmt.Println()
		return nil
	},
}

// ConfigEntry is one displayed line of a configuration.
type ConfigEntry struct {
	Section, Key, Value string
}

var sections = []struct {
	name string
	keys *regexp.Regexp
}{
	{"General", regexp.MustCompile(`^(name|hostname|description|ostype|arch|tags|template|protection|onboot|startup|lock|agent|unprivileged|features|hookscript)$`)},
	{"CPU / Memory", regexp.MustCompile(`^(cores|sockets|vcpus|cpu|cpulimit|cpuunits|numa|affinity|memory|balloon|shares|swap)$`)},
	{"Boot", regexp.MustCompile(`^(bios|boot|bootdisk|machine|cmode|console|tty)$`)},
	{"Disks", regexp.MustCompile(`^(rootfs|(scsi|virtio|sata|ide|mp|unused)\d+|efidisk0|tpmstate0|scsihw)$`)},
	{"Network", regexp.MustCompile(`^(net\d+|ipconfig\d+|nameserver|searchdomain|ciuser|cipassword|citype|sshkeys)$`)},
	{"Devices", regexp.MustCompile(`^(hostpci\d+|usb\d+|serial\d+|parallel\d+|audio0|vga|rng0|dev\d+|watchdog|tablet|keyboard)$`)},
}

// hidden keys add nothing for a reader.
var hidden = map[string]bool{"digest": true, "meta": true, "vmgenid": true, "smbios1": true}

// keyOrder is the order inside General and CPU / Memory.
var keyOrder = map[string]int{
	"name": 0, "hostname": 0, "ostype": 1, "arch": 2, "description": 3, "tags": 4,
	"cores": 0, "sockets": 1, "vcpus": 2, "cpu": 3, "memory": 4, "balloon": 5, "swap": 6,
}

// ConfigEntries orders a configuration into sections with readable values.
func ConfigEntries(cfg map[string]any) []ConfigEntry {
	var out []ConfigEntry
	for k, v := range cfg {
		if hidden[k] {
			continue
		}
		sec := "Other"
		for _, s := range sections {
			if s.keys.MatchString(k) {
				sec = s.name
				break
			}
		}
		out = append(out, ConfigEntry{sec, k, formatValue(k, v)})
	}
	secIdx := func(name string) int {
		for i, s := range sections {
			if s.name == name {
				return i
			}
		}
		return len(sections)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Section != b.Section {
			return secIdx(a.Section) < secIdx(b.Section)
		}
		oa, okA := keyOrder[a.Key]
		ob, okB := keyOrder[b.Key]
		if okA && okB && oa != ob {
			return oa < ob
		}
		if okA != okB {
			return okA
		}
		return naturalLess(a.Key, b.Key)
	})
	return out
}

func formatValue(key string, v any) string {
	switch x := v.(type) {
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		if x == math.Trunc(x) && (key == "memory" || key == "swap" || key == "balloon") && x > 0 {
			s += " MiB (" + ui.Bytes(int64(x)*1024*1024) + ")"
		}
		return s
	case string:
		if key == "description" {
			return strings.TrimSpace(x)
		}
		// Long option lists such as disks and NICs: one option per line.
		if strings.Count(x, ",") >= 3 && len(x) > 60 {
			return strings.ReplaceAll(x, ",", ",\n  ")
		}
		return x
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

var digits = regexp.MustCompile(`^(.*?)(\d+)$`)

// naturalLess sorts net2 before net10.
func naturalLess(a, b string) bool {
	ma, mb := digits.FindStringSubmatch(a), digits.FindStringSubmatch(b)
	if ma != nil && mb != nil && ma[1] == mb[1] {
		na, _ := strconv.Atoi(ma[2])
		nb, _ := strconv.Atoi(mb[2])
		return na < nb
	}
	return a < b
}
