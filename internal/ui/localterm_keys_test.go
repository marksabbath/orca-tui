package ui

import (
	"testing"

	"charm.land/cvt"
	tea "github.com/charmbracelet/bubbletea"
)

// sent is what a program in a local terminal reads for k: the raw bytes,
// or the emulator's encoding of the key event (normal cursor mode).
func sent(t *testing.T, k tea.KeyMsg) string {
	t.Helper()
	raw, ev, ok := keyInput(k)
	if !ok {
		return ""
	}
	if raw != "" {
		return raw
	}
	e := cvt.NewEmulator(80, 24)
	defer e.Close()
	got := make(chan string, 1)
	go func() {
		b := make([]byte, 64)
		n, _ := e.Read(b)
		got <- string(b[:n])
	}()
	e.SendKeys(ev)
	return <-got
}

// Special keys reach the program as xterm sends them: cursor and editing
// keys, xterm's modifier parameter (2 shift, 3 alt, 5 ctrl, 6 ctrl+shift),
// F1–F12, and F13–F20 as Shift+F1–F8.
func TestSpecialKeysReachTheProgramAsXtermSends(t *testing.T) {
	cases := []struct {
		k    tea.KeyType
		alt  bool
		want string
	}{
		{tea.KeyUp, false, "\x1b[A"}, {tea.KeyDown, false, "\x1b[B"}, {tea.KeyRight, false, "\x1b[C"}, {tea.KeyLeft, false, "\x1b[D"},
		{tea.KeyShiftTab, false, "\x1b[Z"},
		{tea.KeyHome, false, "\x1b[H"}, {tea.KeyEnd, false, "\x1b[F"},
		{tea.KeyPgUp, false, "\x1b[5~"}, {tea.KeyPgDown, false, "\x1b[6~"},
		{tea.KeyCtrlPgUp, false, "\x1b[5;5~"}, {tea.KeyCtrlPgDown, false, "\x1b[6;5~"},
		{tea.KeyDelete, false, "\x1b[3~"}, {tea.KeyInsert, false, "\x1b[2~"},
		{tea.KeyCtrlUp, false, "\x1b[1;5A"}, {tea.KeyCtrlDown, false, "\x1b[1;5B"},
		{tea.KeyCtrlRight, false, "\x1b[1;5C"}, {tea.KeyCtrlLeft, false, "\x1b[1;5D"},
		{tea.KeyCtrlHome, false, "\x1b[1;5H"}, {tea.KeyCtrlEnd, false, "\x1b[1;5F"},
		{tea.KeyShiftUp, false, "\x1b[1;2A"}, {tea.KeyShiftDown, false, "\x1b[1;2B"},
		{tea.KeyShiftRight, false, "\x1b[1;2C"}, {tea.KeyShiftLeft, false, "\x1b[1;2D"},
		{tea.KeyShiftHome, false, "\x1b[1;2H"}, {tea.KeyShiftEnd, false, "\x1b[1;2F"},
		{tea.KeyCtrlShiftUp, false, "\x1b[1;6A"}, {tea.KeyCtrlShiftDown, false, "\x1b[1;6B"},
		{tea.KeyCtrlShiftLeft, false, "\x1b[1;6D"}, {tea.KeyCtrlShiftRight, false, "\x1b[1;6C"},
		{tea.KeyCtrlShiftHome, false, "\x1b[1;6H"}, {tea.KeyCtrlShiftEnd, false, "\x1b[1;6F"},
		{tea.KeyUp, true, "\x1b[1;3A"},
		{tea.KeyF1, false, "\x1bOP"}, {tea.KeyF2, false, "\x1bOQ"}, {tea.KeyF4, false, "\x1bOS"},
		{tea.KeyF5, false, "\x1b[15~"}, {tea.KeyF10, false, "\x1b[21~"}, {tea.KeyF11, false, "\x1b[23~"}, {tea.KeyF12, false, "\x1b[24~"},
		{tea.KeyF13, false, "\x1b[1;2P"}, {tea.KeyF16, false, "\x1b[1;2S"}, {tea.KeyF20, false, "\x1b[19;2~"},
	}
	for _, c := range cases {
		k := tea.KeyMsg{Type: c.k, Alt: c.alt}
		if got := sent(t, k); got != c.want {
			t.Errorf("%s: program reads %q, want %q", k, got, c.want)
		}
	}
	// Keys past F20 have no xterm encoding: nothing is sent.
	if got := sent(t, tea.KeyMsg{Type: tea.KeyF20 - 1}); got != "" {
		t.Errorf("F21 sends %q", got)
	}
}

// On the alternate screen of a program that did not ask for the mouse
// (less, man), the wheel scrolls it with three arrow keys per notch.
func TestWheelOnTheAlternateScreenSendsArrowKeys(t *testing.T) {
	for _, c := range []struct {
		button tea.MouseButton
		want   string
	}{
		{tea.MouseButtonWheelDown, "1b 5b 42 1b 5b 42 1b 5b 42"},
		{tea.MouseButtonWheelUp, "1b 5b 41 1b 5b 41 1b 5b 41"},
	} {
		lm := newLocalModel(t, dump(9, `printf '\033[?1049h';`)...)
		lm.start()
		lm.waitText("READY")
		leaf := lm.m.tree.Focused()
		pv := lm.m.panes[leaf.ID]
		lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 1, Action: tea.MouseActionPress, Button: c.button})
		if g := lm.got(); g != c.want {
			t.Errorf("%v: program reads %q, want %q", c.button, g, c.want)
		}
		if lm.m.scroll[leaf.ID] != 0 {
			t.Error("the wheel went to the program, not to the history")
		}
	}
}

// Once the shell has exited, the wheel scrolls its pane's history.
func TestWheelOverAnExitedTerminalScrollsItsHistory(t *testing.T) {
	lm := newLocalModel(t, sh(`i=1; while [ $i -le 80 ]; do echo "row $i"; i=$((i+1)); done; exit 3`)...)
	lm.start()
	lm.waitText("exited 3")
	leaf := lm.m.tree.Focused()
	pv := lm.m.panes[leaf.ID]
	lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if got := lm.m.scroll[leaf.ID]; got != 6 {
		t.Fatalf("scroll = %d, want 6 (three rows a notch)", got)
	}
	lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if got := lm.m.scroll[leaf.ID]; got != 3 {
		t.Fatalf("scroll = %d after a notch down, want 3", got)
	}
	for range 5 {
		lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	}
	if got := lm.m.scroll[leaf.ID]; got != 0 {
		t.Fatalf("scroll = %d, it stops at the bottom", got)
	}
}
