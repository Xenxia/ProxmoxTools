package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// ANSI colors.
const (
	Red     = "\033[31m"
	Green   = "\033[32m"
	Yellow  = "\033[33m"
	Magenta = "\033[35m"
	Cyan    = "\033[36m"
	Gray    = "\033[90m"
	Bold    = "\033[1m"
	reset   = "\033[0m"
)

var colorOn = IsTTY(os.Stdout) && os.Getenv("NO_COLOR") == ""

// SetColor forces colors on or off (--no-color).
func SetColor(on bool) { colorOn = on }

// Paint colors s when stdout is a terminal.
func Paint(color, s string) string {
	if !colorOn || s == "" {
		return s
	}
	return color + s + reset
}

// Duration formats seconds as "3d 4h 12m", "4h 12m", "12m 5s" or "-" for 0.
func Duration(sec int64) string {
	if sec <= 0 {
		return "-"
	}
	d, h, m, s := sec/86400, sec%86400/3600, sec%3600/60, sec%60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh %dm", d, h, m)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

// Bytes formats a size in binary units: 512 MiB, 4.0 GiB.
func Bytes(n int64) string {
	if n <= 0 {
		return "-"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	u := "KMGTPE"[exp : exp+1]
	if v >= 100 {
		return fmt.Sprintf("%.0f %siB", v, u)
	}
	return fmt.Sprintf("%.1f %siB", v, u)
}

// Ask prints question and returns the trimmed answer read from in.
func Ask(in io.Reader, question string) string {
	fmt.Print(question)
	s, _ := bufio.NewReader(in).ReadString('\n')
	return strings.TrimSpace(s)
}
