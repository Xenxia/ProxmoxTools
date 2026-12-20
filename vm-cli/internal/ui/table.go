package ui

import (
	"io"

	"github.com/olekukonko/tablewriter"
)

// NewTable returns a borderless table in the vm-cli style.
func NewTable(w io.Writer, header ...string) *tablewriter.Table {
	t := tablewriter.NewWriter(w)
	t.SetHeader(header)
	t.SetAutoFormatHeaders(false)
	t.SetBorders(tablewriter.Border{})
	t.SetCenterSeparator("┿")
	t.SetColumnSeparator("│")
	t.SetRowSeparator("━")
	t.SetHeaderAlignment(tablewriter.ALIGN_LEFT)
	t.SetAlignment(tablewriter.ALIGN_LEFT)
	t.SetAutoWrapText(false)
	return t
}
