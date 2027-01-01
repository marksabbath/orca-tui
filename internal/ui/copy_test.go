package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// fakeClip is an in-memory clipboard.
type fakeClip struct {
	copied []string
	paste  string
	err    error
}

func (c *fakeClip) Copy(s string) error {
	if c.err != nil {
		return c.err
	}
	c.copied = append(c.copied, s)
	return nil
}
func (c *fakeClip) Paste() (string, error) { return c.paste, c.err }

func withClip(t *testing.T) (*Model, *fakeWriter, *fakeClip) {
	t.Helper()
	m, w := newTestModel(t)
	c := &fakeClip{}
	m.opts.Clipboard = c
	m.View() // fills the pane cache, as a real frame would
	return m, w, c
}

// cellOf finds substr in the focused (or given) leaf's visible lines and
// returns the screen cell of its first character.
func cellOf(t *testing.T, m *Model, leafID int, substr string) (int, int) {
	t.Helper()
	m.View()
	pv := m.panes[leafID]
	if pv == nil {
		t.Fatalf("no pane cache for leaf %d", leafID)
	}
	for r := 0; r < pv.rows; r++ {
		li := pv.top + r
		if li < 0 || li >= len(pv.lines) {
			continue
		}
		if i := strings.Index(pv.lines[li].plain, substr); i >= 0 {
			return pv.x + ansi.StringWidth(pv.lines[li].plain[:i]), pv.y + r
		}
	}
	t.Fatalf("%q not visible in leaf %d", substr, leafID)
	return 0, 0
}

func press(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
}
func motion(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft}
}
func release(x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonNone}
}

// mouse runs a mouse message and any command it returns.
func mouse(t *testing.T, m *Model, e tea.MouseMsg) *Model {
	t.Helper()
	m, cmd := stepCmd(t, m, e)
	return runCmd(t, m, cmd)
}

func TestMouseDragSelectsInChatAndCopiesOnRelease(t *testing.T) {
	m, _, c := withClip(t)
	leaf := m.tree.Focused().ID
	x, y := cellOf(t, m, leaf, "you plan")
	ex, _ := cellOf(t, m, leaf, "trip?")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, motion(ex+4, y))
	if m.sel == nil || m.sel.leaf != leaf {
		t.Fatal("dragging selects in the pane")
	}
	m = mouse(t, m, release(ex+4, y))
	if len(c.copied) != 1 || c.copied[0] != "you plan a trip?" {
		t.Fatalf("copied = %q", c.copied)
	}
	if !strings.Contains(m.status, "copied 16 chars") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestPlainClickDoesNotCopyAndClearsSelection(t *testing.T) {
	m, _, c := withClip(t)
	x, y := cellOf(t, m, m.tree.Focused().ID, "plan")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if len(c.copied) != 0 || m.sel != nil {
		t.Fatalf("a click is not a copy: copied %q sel %+v", c.copied, m.sel)
	}
}

func TestDoubleClickSelectsWordTripleClickSelectsLine(t *testing.T) {
	m, _, c := withClip(t)
	x, y := cellOf(t, m, m.tree.Focused().ID, "plan")
	for i := 0; i < 2; i++ {
		m = mouse(t, m, press(x+1, y))
		m = mouse(t, m, release(x+1, y))
	}
	if len(c.copied) != 1 || c.copied[0] != "plan" {
		t.Fatalf("double click copied %q", c.copied)
	}
	m = mouse(t, m, press(x+1, y))
	mouse(t, m, release(x+1, y))
	if len(c.copied) != 2 || c.copied[1] != "Can you plan a trip?" {
		t.Fatalf("triple click copied %q", c.copied)
	}
}

func TestDragStaysInsideTheStartingPane(t *testing.T) {
	m, _ := withNewTerminal(t)
	c := &fakeClip{}
	m.opts.Clipboard = c
	m = step(t, m, keyEsc)
	m = step(t, m, screenMsg{handle: "term_new", screen: orca.Screen{Lines: []string{"$ make", "built ok"}}})
	term := m.tree.Focused().ID
	x, y := cellOf(t, m, term, "$ make")
	// Drag far left over the chat pane and the sidebar, and below the pane.
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, motion(0, m.columnsHeight()-1))
	m = mouse(t, m, release(0, m.columnsHeight()-1))
	if m.sel != nil && m.sel.leaf != term {
		t.Fatal("selection must stay in the terminal pane")
	}
	if len(c.copied) != 1 {
		t.Fatalf("copied = %q", c.copied)
	}
	got := c.copied[0]
	if strings.Contains(got, "Can you plan") || strings.Contains(got, "│") || strings.Contains(got, "Pluto") {
		t.Fatalf("copied text leaked from another pane or a border: %q", got)
	}
	// Clamped to the pane: the last row, column 0 ("b" of "built ok").
	if got != "$ make\nb" {
		t.Fatalf("copied = %q", got)
	}
}

func TestSelectionIsHighlightedWithSelColor(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	m, _, _ := withClip(t)
	leaf := m.tree.Focused().ID
	x, y := cellOf(t, m, leaf, "plan")
	sel := "48;2;26;32;48" // amber sel #1a2130 as a background (as lipgloss rounds it)
	row := func() string { return strings.Split(m.View(), "\n")[y] }
	if strings.Contains(row(), sel) {
		t.Fatal("no highlight before selecting")
	}
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, motion(x+3, y))
	if !strings.Contains(row(), sel) {
		t.Fatal("the selected cells use the theme's sel background")
	}
}

func TestCopyModeKeys(t *testing.T) {
	m, _, c := withClip(t)
	m = prefixed(t, m, runes("["))
	if !m.copyMode.on || m.copyMode.leaf != m.tree.Focused().ID {
		t.Fatal("ctrl+b [ enters copy mode in the focused pane")
	}
	if !strings.Contains(ansi.Strip(m.View()), "COPY") {
		t.Fatal("copy mode shows in the status line")
	}
	// g: top line ("you" header); j: the message; l l: past the gutter.
	for _, k := range []string{"g", "j", "0", "l", "l", "v", "l", "l"} {
		m = step(t, m, runes(k))
	}
	m, cmd := stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	if len(c.copied) != 1 || c.copied[0] != "Can" {
		t.Fatalf("copied = %q", c.copied)
	}
	if m.copyMode.on || m.sel != nil {
		t.Fatal("y leaves copy mode")
	}

	// V selects whole lines; a whole message comes out as written.
	m = step(t, m, runes("v")) // v in NORMAL also enters copy mode
	if !m.copyMode.on {
		t.Fatal("v in NORMAL enters copy mode")
	}
	for _, k := range []string{"g", "j", "V"} {
		m = step(t, m, runes(k))
	}
	m, cmd = stepCmd(t, m, runes("y"))
	runCmd(t, m, cmd)
	if len(c.copied) != 2 || c.copied[1] != "Can you plan a trip?" {
		t.Fatalf("copied = %q", c.copied)
	}

	// Esc cancels without copying.
	m = step(t, m, runes("v"))
	m = step(t, m, runes("v"))
	m = step(t, m, runes("k"))
	m = step(t, m, keyEsc)
	if m.copyMode.on || m.sel != nil || len(c.copied) != 2 {
		t.Fatal("esc cancels")
	}
}

func TestCopyModeScrollsToKeepTheCursorVisible(t *testing.T) {
	m, _, _ := withClip(t)
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 12})
	m.View()
	leaf := m.tree.Focused().ID
	m = prefixed(t, m, runes("["))
	m = step(t, m, runes("g"))
	if m.scroll[leaf] == 0 {
		t.Fatal("g scrolls the pane up to the first line")
	}
	m = step(t, m, runes("G"))
	if m.scroll[leaf] != 0 {
		t.Fatalf("G scrolls back to the bottom, scroll = %d", m.scroll[leaf])
	}
}

func TestCopyModeNeedsAChatOrTerminal(t *testing.T) {
	m, _, _ := withClip(t)
	m.tree.Focused().Content = split.Content{}
	m = prefixed(t, m, runes("["))
	if m.copyMode.on {
		t.Fatal("an empty pane has nothing to copy")
	}
}

func pasteKey(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

func TestChatPasteKeepsNewlines(t *testing.T) {
	m, w, _ := withClip(t)
	m = step(t, m, runes("i"))
	m = step(t, m, pasteKey("line one\r\nline two"))
	if m.input != "line one\nline two" {
		t.Fatalf("input = %q", m.input)
	}
	if got := strings.Count(m.View(), "\n"); got != m.height-1 {
		t.Fatalf("a multi-line input must not break the frame: %d newlines", got)
	}
	m, cmd := stepCmd(t, m, keyEnter)
	runCmd(t, m, cmd)
	if len(w.sent) != 1 || w.sent[0] != "c-pluto-home|line one\nline two" {
		t.Fatalf("sent = %q", w.sent)
	}
}

func TestTerminalSingleLinePasteAppendsToTheLine(t *testing.T) {
	m, w := withNewTerminal(t)
	m = typeText(t, m, "echo ")
	m = step(t, m, pasteKey("hi there\n"))
	if m.termLine["term_new"] != "echo hi there" || len(w.termSent) != 0 || m.confirm != nil {
		t.Fatalf("line %q sent %q", m.termLine["term_new"], w.termSent)
	}
}

func TestTerminalMultiLinePasteAsksBeforeSending(t *testing.T) {
	m, w := withNewTerminal(t)
	m = step(t, m, pasteKey("ls\npwd\n"))
	if m.confirm == nil || len(w.termSent) != 0 {
		t.Fatal("multiple lines need a y/n first")
	}
	if !strings.Contains(m.confirm.text, "2 lines") {
		t.Fatalf("confirm = %q", m.confirm.text)
	}
	m = step(t, m, runes("n"))
	if len(w.termSent) != 0 || m.termLine["term_new"] != "" {
		t.Fatal("n sends nothing")
	}
	m = step(t, m, pasteKey("ls\npwd"))
	m, cmd := stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	// One verbatim write: each line ended by a carriage return (Enter).
	want := []string{"term_new|ls\rpwd\r|false"}
	if strings.Join(w.termSent, ",") != strings.Join(want, ",") {
		t.Fatalf("termSent = %q", w.termSent)
	}
	if m.termLine["term_new"] != "" {
		t.Fatal("line clears after sending")
	}
	// A cancelled paste must not leave the fast tick stuck "on".
	m.fastTicking = false
	m = step(t, m, pasteKey("a\nb"))
	m = step(t, m, runes("n"))
	if m.fastTicking {
		t.Fatal("cancel must not arm the fast tick")
	}
}

func TestCtrlBBracketPastesClipboardIntoFocusedInput(t *testing.T) {
	m, _, c := withClip(t)
	c.paste = "from clipboard"
	m = step(t, m, ctrlB)
	m, cmd := stepCmd(t, m, runes("]"))
	m = runCmd(t, m, cmd)
	if m.mode != modeInsert || m.input != "from clipboard" {
		t.Fatalf("mode %v input %q", m.mode, m.input)
	}

	m2, _ := withNewTerminal(t)
	m2.opts.Clipboard = &fakeClip{paste: "uptime"}
	m2 = step(t, m2, keyEsc)
	m2 = step(t, m2, ctrlB)
	m2, cmd = stepCmd(t, m2, runes("]"))
	m2 = runCmd(t, m2, cmd)
	if m2.termLine["term_new"] != "uptime" || m2.mode != modeInsert {
		t.Fatalf("terminal line %q", m2.termLine["term_new"])
	}

	c.err = errors.New("pbpaste: failed")
	m = step(t, m, keyEsc)
	m = step(t, m, ctrlB)
	m, cmd = stepCmd(t, m, runes("]"))
	m = runCmd(t, m, cmd)
	if !m.statusBad {
		t.Fatalf("a clipboard error shows: %q", m.status)
	}
}
