package localterm

import (
	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// goroutinesIn counts the running goroutines whose stack shows fn.
func goroutinesIn(fn string) int {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	n := 0
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, fn) {
			n++
		}
	}
	return n
}

// Finding 2: Close interrupts the read loop at once, also while the
// session is still alive (here it ignores SIGHUP, so it lives until the
// SIGKILL at the end of KillGrace). Busy and Close ask for the foreground
// group with an ioctl on the master; that must not leave the master in
// blocking mode, where closing it no longer interrupts a pending read and
// the descriptor stays open until the read returns.
func TestCloseInterruptsTheReadLoopRightAway(t *testing.T) {
	old := KillGrace
	KillGrace = 3 * time.Second
	t.Cleanup(func() { KillGrace = old })

	before := goroutinesIn("localterm.(*Term).readLoop")
	term := start(t, Options{Argv: sh(`trap '' HUP; echo READY; sleep 1000`)})
	waitText(t, term, "READY")
	term.Busy()
	term.Close()
	stopped := false
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if goroutinesIn("localterm.(*Term).readLoop") <= before {
			stopped = true
			break
		}
	}
	// The session itself still goes, at the end of the grace period.
	if !term.Wait(10 * time.Second) {
		t.Fatal("the shell outlived Close")
	}
	if !stopped {
		t.Fatal("the read loop kept running for 1s after Close")
	}
}

// Busy after (or racing with) Close never touches a closed master.
func TestBusyRacingCloseIsSafe(t *testing.T) {
	term := start(t, Options{Argv: []string{"/bin/sh", "-i"}})
	waitText(t, term, "$")
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			term.Busy()
		}
	}()
	term.Close()
	wg.Wait()
	if _, busy := term.Busy(); busy {
		t.Fatal("a closed terminal is not busy")
	}
}

// Finding 3: a panic in one of the terminal's goroutines (here the Notify
// callback, which is the UI's Send) goes to OnPanic with its stack instead
// of killing the process, so the caller can restore the host terminal and
// stop the shells before reporting it.
func TestPanicInNotifyGoesToOnPanic(t *testing.T) {
	type report struct {
		v     any
		stack string
	}
	got := make(chan report, 4)
	start(t, Options{
		Argv:   sh(`echo hello; sleep 30`),
		Notify: func() { panic("notify exploded") },
		OnPanic: func(v any, stack []byte) {
			got <- report{v, string(stack)}
		},
	})
	select {
	case r := <-got:
		if r.v != "notify exploded" {
			t.Fatalf("panic value = %v", r.v)
		}
		if !strings.Contains(r.stack, "TestPanicInNotifyGoesToOnPanic") {
			t.Fatalf("the stack should show where it panicked:\n%s", r.stack)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnPanic never called")
	}
}

// A panic while parsing output (under the terminal's mutex) must not leave
// the mutex locked: Shutdown closes the terminal right after.
func TestPanicWhileParsingStillLetsCloseFinish(t *testing.T) {
	got := make(chan any, 4)
	term := start(t, Options{
		Argv:    sh(`read x; printf '\033[?1000h'; sleep 30`),
		OnPanic: func(v any, _ []byte) { got <- v },
	})
	term.mu.Lock()
	term.emu.SetCallbacks(cvt.Callbacks{EnableMode: func(ansi.Mode) { panic("parse exploded") }})
	term.mu.Unlock()
	term.SendText("\r")
	select {
	case v := <-got:
		if v != "parse exploded" {
			t.Fatalf("panic value = %v", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnPanic never called")
	}
	closed := make(chan struct{})
	go func() { term.Close(); term.Wait(5 * time.Second); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung after a panic in the read loop")
	}
}
