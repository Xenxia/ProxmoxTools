// Package selector turns command arguments into a list of guests.
//
// Accepted forms, mixable:
//
//	100            one VMID
//	100.101        several VMIDs (historic syntax, kept)
//	100,101 102    commas and spaces work too
//	100-105        a range (only the VMIDs that exist)
//	web01          a guest name
//	all            every guest
package selector

import (
	"fmt"
	"strconv"
	"strings"

	"vm-cli/internal/pve"
)

// Select resolves args against guests. The order of args is kept and
// duplicates are removed. Unknown VMIDs or names are an error.
func Select(args []string, guests []pve.Guest) ([]pve.Guest, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("no VMID given")
	}
	byID := make(map[int]pve.Guest, len(guests))
	for _, g := range guests {
		byID[g.VMID] = g
	}

	var out []pve.Guest
	seen := map[int]bool{}
	add := func(g pve.Guest) {
		if !seen[g.VMID] {
			seen[g.VMID] = true
			out = append(out, g)
		}
	}
	var unknown []string

	for _, tok := range Tokens(args) {
		if strings.EqualFold(tok, "all") {
			for _, g := range guests {
				add(g)
			}
			continue
		}
		if lo, hi, ok, err := parseRange(tok); ok {
			if err != nil {
				return nil, err
			}
			found := false
			for _, g := range guests {
				if g.VMID >= lo && g.VMID <= hi {
					add(g)
					found = true
				}
			}
			if !found {
				unknown = append(unknown, tok)
			}
			continue
		}
		if id, err := strconv.Atoi(tok); err == nil {
			if g, ok := byID[id]; ok {
				add(g)
			} else {
				unknown = append(unknown, tok)
			}
			continue
		}
		var matches []pve.Guest
		for _, g := range guests {
			if strings.EqualFold(g.Name, tok) {
				matches = append(matches, g)
			}
		}
		switch len(matches) {
		case 0:
			unknown = append(unknown, tok)
		case 1:
			add(matches[0])
		default:
			ids := make([]string, len(matches))
			for i, m := range matches {
				ids[i] = strconv.Itoa(m.VMID)
			}
			return nil, fmt.Errorf("name %q matches several guests (%s): use the VMID", tok, strings.Join(ids, ", "))
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown VMID or name: %s", strings.Join(unknown, ", "))
	}
	return out, nil
}

// Matcher returns a filter on VMIDs for args. Unlike Select, a VMID does not
// have to exist: a deleted guest can still have backups. single is the VMID
// when args name only one, 0 otherwise.
func Matcher(args []string, guests []pve.Guest) (match func(vmid int) bool, single int, err error) {
	ids := map[int]bool{}
	var ranges [][2]int
	for _, tok := range Tokens(args) {
		if strings.EqualFold(tok, "all") {
			return func(int) bool { return true }, 0, nil
		}
		if lo, hi, ok, err := parseRange(tok); ok {
			if err != nil {
				return nil, 0, err
			}
			ranges = append(ranges, [2]int{lo, hi})
			continue
		}
		if id, err := strconv.Atoi(tok); err == nil {
			ids[id] = true
			continue
		}
		found := false
		for _, g := range guests {
			if strings.EqualFold(g.Name, tok) {
				ids[g.VMID] = true
				found = true
			}
		}
		if !found {
			return nil, 0, fmt.Errorf("unknown name: %s (use the VMID of a deleted guest)", tok)
		}
	}
	if len(ids) == 0 && len(ranges) == 0 {
		return func(int) bool { return true }, 0, nil
	}
	if len(ids) == 1 && len(ranges) == 0 {
		for id := range ids {
			single = id
		}
	}
	return func(vmid int) bool {
		if ids[vmid] {
			return true
		}
		for _, r := range ranges {
			if vmid >= r[0] && vmid <= r[1] {
				return true
			}
		}
		return false
	}, single, nil
}

// Tokens splits args on '.', ',' and spaces.
func Tokens(args []string) []string {
	var out []string
	for _, a := range args {
		for _, t := range strings.FieldsFunc(a, func(r rune) bool {
			return r == '.' || r == ',' || r == ' '
		}) {
			out = append(out, t)
		}
	}
	return out
}

// IsAll reports whether args select every guest.
func IsAll(args []string) bool {
	for _, t := range Tokens(args) {
		if strings.EqualFold(t, "all") {
			return true
		}
	}
	return false
}

func parseRange(tok string) (lo, hi int, ok bool, err error) {
	a, b, found := strings.Cut(tok, "-")
	if !found {
		return 0, 0, false, nil
	}
	lo, errA := strconv.Atoi(a)
	hi, errB := strconv.Atoi(b)
	if errA != nil || errB != nil {
		return 0, 0, false, nil // a name with a dash, e.g. "web-01"
	}
	if lo > hi {
		return 0, 0, true, fmt.Errorf("invalid range %q", tok)
	}
	return lo, hi, true, nil
}
