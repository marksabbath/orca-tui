package main

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type idleModel struct{}

func (idleModel) Init() tea.Cmd                       { return nil }
func (idleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return idleModel{}, nil }
func (idleModel) View() string                        { return "idle" }

// A panic reported from a background goroutine (a local terminal's) ends
// the program with the host terminal restored, the shells stopped, and the
// panic still reported with its stack.
func TestBackgroundPanicRestoresTheTerminalAndIsReported(t *testing.T) {
	var out bytes.Buffer
	p := tea.NewProgram(idleModel{}, tea.WithInput(nil), tea.WithOutput(&out), tea.WithAltScreen(), tea.WithMouseAllMotion())
	crash := &crashGuard{stop: func() { stopProgram(p) }}
	var shutdowns atomic.Int32
	go func() {
		time.Sleep(100 * time.Millisecond)
		crash.report("terminal exploded", []byte("goroutine 7 [running]:\nlocalterm.(*Term).readLoop()"))
	}()
	done := make(chan error, 1)
	go func() { done <- runProgram(p, func() { shutdowns.Add(1) }, crash) }()
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the program kept running after the panic")
	}
	if shutdowns.Load() != 1 {
		t.Fatalf("Shutdown ran %d times, want 1", shutdowns.Load())
	}
	if err == nil || !strings.Contains(err.Error(), "terminal exploded") || !strings.Contains(err.Error(), "readLoop") {
		t.Fatalf("the panic and its stack must be reported, got %v", err)
	}
	s := out.String()
	for _, seq := range []string{"\x1b[?1049l", "\x1b[?1003l"} {
		if !strings.Contains(s, seq) {
			t.Fatalf("host terminal not restored: %q missing from %q", seq, s)
		}
	}
}

func TestOnlyTheFirstPanicIsKept(t *testing.T) {
	stops := 0
	c := &crashGuard{stop: func() { stops++ }}
	if c.err() != nil {
		t.Fatal("no panic yet")
	}
	c.report("first", nil)
	c.report("second", nil)
	if err := c.err(); err == nil || !strings.Contains(err.Error(), "first") || strings.Contains(err.Error(), "second") {
		t.Fatalf("err = %v", err)
	}
	if stops == 0 {
		t.Fatal("the program was not stopped")
	}
}

// Stopping after a background panic asks the program to quit, so Bubble
// Tea shuts down in order (its kill path closes the input while its read
// loop still uses it: a data race the race detector reports).
func TestStopQuitsInOrder(t *testing.T) {
	p := tea.NewProgram(idleModel{}, tea.WithInput(nil), tea.WithOutput(&bytes.Buffer{}))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	stopProgram(p)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("an orderly quit ends without error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the program did not quit")
	}
}
