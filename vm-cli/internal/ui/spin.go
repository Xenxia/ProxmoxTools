package ui

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// Spin shows an animated "⣾ msg" line on stderr while fn runs, then erases
// it. It only draws on a terminal, so piped or --json output stays clean.
func Spin(msg string, fn func() error) error {
	if !IsTTY(os.Stderr) {
		return fn()
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		fmt.Fprint(os.Stderr, "\033[?25l") // hide cursor
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stderr, "\r\033[2K%s %s", Paint(Yellow, spinner[i%len(spinner)]), msg)
			select {
			case <-stop:
				fmt.Fprint(os.Stderr, "\r\033[2K\033[?25h") // erase line, show cursor
				return
			case <-t.C:
			}
		}
	}()
	err := fn()
	close(stop)
	wg.Wait()
	return err
}
