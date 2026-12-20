package selector

import (
	"reflect"
	"testing"

	"vm-cli/internal/pve"
)

var guests = []pve.Guest{
	{VMID: 100, Name: "web"},
	{VMID: 101, Name: "db"},
	{VMID: 102, Name: "web-02"},
	{VMID: 110, Name: "dup"},
	{VMID: 111, Name: "dup"},
}

func ids(gs []pve.Guest) []int {
	out := []int{}
	for _, g := range gs {
		out = append(out, g.VMID)
	}
	return out
}

func TestSelect(t *testing.T) {
	cases := []struct {
		args []string
		want []int
	}{
		{[]string{"100"}, []int{100}},
		{[]string{"101.100"}, []int{101, 100}},
		{[]string{"100,101", "102"}, []int{100, 101, 102}},
		{[]string{"100-105"}, []int{100, 101, 102}},
		{[]string{"db", "web-02"}, []int{101, 102}},
		{[]string{"100", "100.100"}, []int{100}},
		{[]string{"all"}, []int{100, 101, 102, 110, 111}},
		{[]string{"ALL"}, []int{100, 101, 102, 110, 111}},
	}
	for _, c := range cases {
		got, err := Select(c.args, guests)
		if err != nil {
			t.Errorf("%v: %v", c.args, err)
			continue
		}
		if !reflect.DeepEqual(ids(got), c.want) {
			t.Errorf("%v: got %v want %v", c.args, ids(got), c.want)
		}
	}
}

func TestSelectErrors(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"999"},
		{"100.999"},
		{"nope"},
		{"dup"},
		{"105-101"},
		{"200-300"},
	} {
		if _, err := Select(args, guests); err == nil {
			t.Errorf("%v: expected an error", args)
		}
	}
}

func TestIsAll(t *testing.T) {
	if !IsAll([]string{"100", "all"}) || IsAll([]string{"100.101"}) {
		t.Error("IsAll")
	}
}
