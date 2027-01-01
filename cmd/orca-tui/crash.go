package main

import (
	"fmt"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
)

// crashGuard keeps the first panic raised in a background goroutine (a
// local terminal's) and stops the program. Such a panic would otherwise
// end the process on the spot: Bubble Tea only recovers panics on its own
// goroutines, so the host terminal would stay in the alternate screen with
// the mouse on and the shells would not be stopped.
type crashGuard struct {
	stop func() // ends the program and restores the terminal (stopProgram)

	mu    sync.Mutex
	v     any
	stack []byte
	seen  bool
}

func (c *crashGuard) report(v any, stack []byte) {
	c.mu.Lock()
	first := !c.seen
	if first {
		c.seen, c.v, c.stack = true, v, stack
	}
	c.mu.Unlock()
	if first {
		c.stop()
	}
}

// err is the panic as an error, with its stack (nil when there was none).
func (c *crashGuard) err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.seen {
		return nil
	}
	return fmt.Errorf("panic in a local terminal: %v\n\n%s", c.v, strings.TrimRight(string(c.stack), "\n"))
}

// runProgram runs p, then stops every local terminal (shutdown), whatever
// ended it: q, a signal, a panic Bubble Tea recovers or one reported to
// crash. A reported panic is the error returned.
func runProgram(p *tea.Program, shutdown func(), crash *crashGuard) (err error) {
	defer func() {
		shutdown()
		if cerr := crash.err(); cerr != nil {
			err = cerr
		}
	}()
	_, err = p.Run()
	return err
}

// stopProgram ends p after a background panic, the way q does. Bubble
// Tea's Kill would skip waiting for its input reader before closing it (a
// data race the race detector reports); and no stop, Kill included, can
// end an Update that never returns. It does not block: the panicking
// goroutine may be one the event loop is waiting on.
func stopProgram(p *tea.Program) { go p.Quit() }
