package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

var (
	keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
	keyEsc   = tea.KeyMsg{Type: tea.KeyEsc}
	keyUp    = tea.KeyMsg{Type: tea.KeyUp}
	keyDown  = tea.KeyMsg{Type: tea.KeyDown}
	keyCtrlC = tea.KeyMsg{Type: tea.KeyCtrlC}
)

// typeText feeds each rune as its own key, like a real keyboard.
func typeText(t *testing.T, m *Model, s string) *Model {
	t.Helper()
	for _, r := range s {
		if r == ' ' {
			m = step(t, m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			continue
		}
		m = step(t, m, runes(string(r)))
	}
	return m
}

// withNewTerminal opens the Orca terminal term_new (line mode) in a split
// beside the chat and enters INSERT, as picking it with ctrl+b o and
// pressing i would.
func withNewTerminal(t *testing.T) (*Model, *fakeWriter) {
	t.Helper()
	m, w := newTestModel(t)
	m.tree.Split(split.SideBySide)
	m = runCmd(t, m, m.open(split.Content{Kind: split.KindTerminal, ID: "term_new", Title: "Pluto · orca-tui"}))
	m = step(t, m, runes("i"))
	if m.mode != modeInsert || m.focusedTerminal() != "term_new" {
		t.Fatalf("setup: mode %v terminal %q", m.mode, m.focusedTerminal())
	}
	return m, w
}

func TestTerminalEnterSendsTheLineVerbatim(t *testing.T) {
	m, w := withNewTerminal(t)
	line := `echo "$HOME" 'it''s'`
	m = typeText(t, m, line)
	if !strings.Contains(ansi.Strip(m.View()), `echo "$HOME"`) {
		t.Fatal("the typed line shows at the bottom of the leaf")
	}
	m, cmd := stepCmd(t, m, keyEnter)
	m = runCmd(t, m, cmd)
	if len(w.termSent) != 1 || w.termSent[0] != "term_new|"+line+"|true" {
		t.Fatalf("termSent = %q", w.termSent)
	}
	if m.termLine["term_new"] != "" || m.mode != modeInsert {
		t.Fatalf("line clears and INSERT stays (line %q)", m.termLine["term_new"])
	}
	if len(w.sent) != 0 {
		t.Fatal("nothing goes to a chat")
	}
}

func TestTerminalEmptyEnterSendsCarriageReturn(t *testing.T) {
	m, w := withNewTerminal(t)
	m, cmd := stepCmd(t, m, keyEnter)
	runCmd(t, m, cmd)
	if len(w.termSent) != 1 || w.termSent[0] != "term_new|\r|false" {
		t.Fatalf("termSent = %q", w.termSent)
	}
}

func TestTerminalSendFailureRestoresLine(t *testing.T) {
	m, w := withNewTerminal(t)
	w.sendErr = errors.New("terminal gone")
	m = typeText(t, m, "ls")
	m, cmd := stepCmd(t, m, keyEnter)
	m = runCmd(t, m, cmd)
	if m.termLine["term_new"] != "ls" || !m.statusBad {
		t.Fatalf("line %q status %q", m.termLine["term_new"], m.status)
	}
}

func TestTerminalEscLeavesInsertAndCtrlCInterrupts(t *testing.T) {
	m, w := withNewTerminal(t)
	m, cmd := stepCmd(t, m, keyCtrlC)
	if cmd == nil {
		t.Fatal("ctrl+c should send an interrupt")
	}
	if _, quit := cmd().(tea.QuitMsg); quit {
		t.Fatal("ctrl+c in a terminal's INSERT interrupts, it does not quit")
	}
	m = runCmd(t, m, cmd)
	if len(w.termSent) != 1 || w.termSent[0] != "term_new|^C" {
		t.Fatalf("termSent = %q", w.termSent)
	}
	m = step(t, m, keyEsc)
	if m.mode != modeNormal {
		t.Fatal("esc leaves INSERT")
	}
	_, cmd = stepCmd(t, m, keyCtrlC)
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+c in NORMAL still quits")
	}
}

func TestTerminalHistoryIsPerPane(t *testing.T) {
	m, _ := withNewTerminal(t)
	for _, l := range []string{"one", "two"} {
		m = typeText(t, m, l)
		m, cmd := stepCmd(t, m, keyEnter)
		runCmd(t, m, cmd)
	}
	m = typeText(t, m, "dra")
	steps := []struct {
		key  tea.KeyMsg
		want string
	}{{keyUp, "two"}, {keyUp, "one"}, {keyUp, "one"}, {keyDown, "two"}, {keyDown, "dra"}}
	for i, s := range steps {
		m = step(t, m, s.key)
		if got := m.termLine["term_new"]; got != s.want {
			t.Fatalf("step %d: line = %q, want %q", i, got, s.want)
		}
	}
	// Another terminal pane has its own (empty) history.
	m.tree.Focused().Content = split.Content{Kind: split.KindTerminal, ID: "term_other"}
	m = step(t, m, keyUp)
	if m.termLine["term_other"] != "" {
		t.Fatalf("other pane recalled %q", m.termLine["term_other"])
	}
}

func TestTerminalPollsFasterForAFewSecondsAfterASend(t *testing.T) {
	m, _ := withNewTerminal(t)
	now := testNow
	m.opts.Now = func() time.Time { return now }
	m = typeText(t, m, "ls")
	m, cmd := stepCmd(t, m, keyEnter)
	runCmd(t, m, cmd)
	if m.interval(tickTermFast) != 250*time.Millisecond {
		t.Fatalf("fast interval = %v", m.interval(tickTermFast))
	}
	if !m.fastTicking {
		t.Fatal("a send starts the fast terminal tick")
	}
	delete(m.inflight, "screen:term_new")
	m, cmd = stepCmd(t, m, tickMsg{kind: tickTermFast})
	if cmd == nil || !m.inflight["screen:term_new"] || !m.fastTicking {
		t.Fatal("within the window the fast tick reads the screen and re-arms")
	}
	delete(m.inflight, "screen:term_new")
	now = now.Add(fastTermWindow + time.Second)
	m, _ = stepCmd(t, m, tickMsg{kind: tickTermFast})
	if m.inflight["screen:term_new"] || m.fastTicking {
		t.Fatal("after the window the fast tick stops; the normal one remains")
	}
}

func TestCtrlBXOnTerminalOnlyClosesTheSplit(t *testing.T) {
	m, w := withNewTerminal(t)
	m = step(t, m, keyEsc)
	m = prefixed(t, m, runes("x"))
	if len(m.tree.Leaves()) != 1 || m.tree.Focused().Content.Kind != split.KindChat {
		t.Fatal("the split closes")
	}
	if len(w.termSent) != 0 {
		t.Fatalf("nothing is sent to the terminal: %q", w.termSent)
	}
	if !strings.Contains(m.status, "still open in Orca") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestTerminalScreenArrivesForNewLeaf(t *testing.T) {
	m, _ := withNewTerminal(t)
	m = step(t, m, screenMsg{handle: "term_new", screen: orca.Screen{Lines: []string{"$ echo hi", "hi"}}})
	if !strings.Contains(ansi.Strip(m.View()), "$ echo hi") {
		t.Fatal("screen shows in the new leaf")
	}
}
