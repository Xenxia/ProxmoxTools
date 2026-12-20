// Package ui holds the terminal output helpers: progress lines, colors,
// tables and prompts.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// State of one progress line.
type State int

const (
	Pending State = iota
	Running
	OK
	Skipped // nothing to do, e.g. already started
	Warning
	Failed
)

var spinner = []string{"⣷", "⣯", "⣟", "⡿", "⢿", "⣻", "⣽", "⣾"}

// Result is what a job returns for its line.
type Result struct {
	State State
	Msg   string
}

// Done, Skip, Warn and Fail are shortcuts to build a Result.
func Done(format string, a ...any) Result { return Result{OK, fmt.Sprintf(format, a...)} }
func Skip(format string, a ...any) Result { return Result{Skipped, fmt.Sprintf(format, a...)} }
func Warn(format string, a ...any) Result { return Result{Warning, fmt.Sprintf(format, a...)} }
func Fail(err error) Result               { return Result{Failed, err.Error()} }

type line struct {
	label string
	msg   string
	state State
	start time.Time
	end   time.Time
}

// Progress draws one line per job. On a terminal the lines are redrawn in
// place with a spinner; otherwise each line is printed once, when it ends.
type Progress struct {
	mu    sync.Mutex
	out   io.Writer
	tty   bool
	lines []*line
	drawn int
	frame int
	stop  chan struct{}
	wg    sync.WaitGroup
}

// NewProgress writes to stdout.
func NewProgress() *Progress {
	return &Progress{out: os.Stdout, tty: IsTTY(os.Stdout)}
}

// IsTTY reports whether f is a terminal.
func IsTTY(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func (p *Progress) add(label string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lines = append(p.lines, &line{label: label, state: Pending})
	return len(p.lines) - 1
}

func (p *Progress) set(i int, st State, msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.lines[i]
	if st == Running && l.start.IsZero() {
		l.start = time.Now()
	}
	l.state, l.msg = st, msg
	if st >= OK {
		l.end = time.Now()
		if !p.tty {
			fmt.Fprintln(p.out, p.render(l, false))
		}
	}
}

func (p *Progress) begin() {
	if !p.tty {
		return
	}
	fmt.Fprint(p.out, "\033[?25l") // hide cursor
	p.stop = make(chan struct{})
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-t.C:
				p.mu.Lock()
				p.draw()
				p.mu.Unlock()
			}
		}
	}()
}

func (p *Progress) end() {
	if !p.tty {
		return
	}
	close(p.stop)
	p.wg.Wait()
	p.mu.Lock()
	p.draw()
	p.mu.Unlock()
	fmt.Fprint(p.out, "\033[?25h") // show cursor
}

// draw redraws every line in place. Caller holds p.mu.
func (p *Progress) draw() {
	var b strings.Builder
	if p.drawn > 0 {
		fmt.Fprintf(&b, "\033[%dA", p.drawn)
	}
	for _, l := range p.lines {
		b.WriteString("\r\033[2K")
		b.WriteString(p.render(l, true))
		b.WriteByte('\n')
	}
	p.drawn = len(p.lines)
	p.frame++
	fmt.Fprint(p.out, b.String())
}

func (p *Progress) render(l *line, color bool) string {
	var icon, c string
	switch l.state {
	case Pending:
		icon, c = "·", Gray
	case Running:
		icon, c = spinner[p.frame%len(spinner)], Yellow
	case OK:
		icon, c = "✔", Green
	case Skipped:
		icon, c = "!", Magenta
	case Warning:
		icon, c = "!", Yellow
	case Failed:
		icon, c = "✖", Red
	}
	if color {
		icon = Paint(c, icon)
	}
	s := icon + " " + l.label
	if l.msg != "" {
		s += " : " + l.msg
	}
	if !l.start.IsZero() && l.state != Pending && l.state != Skipped {
		end := l.end
		if end.IsZero() {
			end = time.Now()
		}
		d := end.Sub(l.start).Round(time.Second)
		if d >= time.Second {
			s += " " + Paint(Gray, "("+d.String()+")")
		}
	}
	return s
}

// Job is run for each item. update changes the message of its line while it runs.
type Job[T any] func(item T, update func(msg string)) Result

// Run runs job for every item, at most parallel at a time (0 = all at once),
// showing one progress line per item. It returns the number of failed jobs.
func Run[T any](items []T, parallel int, label func(T) string, job Job[T]) int {
	p := NewProgress()
	ids := make([]int, len(items))
	for i, it := range items {
		ids[i] = p.add(label(it))
	}
	if parallel <= 0 || parallel > len(items) {
		parallel = len(items)
	}

	p.begin()
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	var failedMu sync.Mutex
	failed := 0
	for i, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, it T) {
			defer wg.Done()
			defer func() { <-sem }()
			id := ids[i]
			p.set(id, Running, "")
			r := job(it, func(msg string) { p.set(id, Running, msg) })
			p.set(id, r.State, r.Msg)
			if r.State == Failed {
				failedMu.Lock()
				failed++
				failedMu.Unlock()
			}
		}(i, it)
	}
	wg.Wait()
	p.end()
	return failed
}
