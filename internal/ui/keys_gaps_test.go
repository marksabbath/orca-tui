package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

func longAnswerItem(lines int) orca.Item {
	var b strings.Builder
	for i := range lines {
		b.WriteString("line " + string(rune('A'+i%26)) + " of a long answer\n")
	}
	b.WriteString("FINAL-PART")
	return orca.Item{Number: 7, Title: "t", Status: orca.StatusNeedsYou, Chat: &orca.ChatRef{ID: "c-pluto-home"},
		Question: &orca.Question{Decisions: []orca.Decision{{Question: "Q?", Replies: []orca.Reply{{Label: b.String()}}}}}}
}

// Every scroll key of the confirmation moves within [0, last]: a line,
// a page, the end, and back.
func TestConfirmScrollKeys(t *testing.T) {
	m, _ := newTestModel(t)
	m.askAnswerItem(longAnswerItem(120), 0)
	lines, fit := m.confirmLayout()
	last := len(lines) - fit
	if last < 2*fit {
		t.Fatalf("test setup: %d lines, %d fit", len(lines), fit)
	}
	press := func(k tea.KeyMsg, want int) {
		t.Helper()
		m = step(t, m, k)
		if m.confirm == nil || m.confirm.scroll != want {
			t.Fatalf("%s: scroll %v, want %d", k, m.confirm, want)
		}
	}
	press(runes("k"), 0) // already at the top
	press(tea.KeyMsg{Type: tea.KeyPgUp}, 0)
	press(runes(" "), fit)
	press(tea.KeyMsg{Type: tea.KeyCtrlD}, 2*fit)
	press(tea.KeyMsg{Type: tea.KeyUp}, 2*fit-1)
	press(tea.KeyMsg{Type: tea.KeyCtrlU}, fit-1)
	press(runes("G"), last)
	press(tea.KeyMsg{Type: tea.KeyDown}, last) // stops at the end
	press(tea.KeyMsg{Type: tea.KeyPgDown}, last)
	press(runes("k"), last-1)
	if _, cmd := stepCmd(t, m, runes("y")); cmd != nil || m.confirm == nil {
		t.Fatal("y one line short of the end must not confirm")
	}
	press(tea.KeyMsg{Type: tea.KeyEnd}, last)
	m, cmd := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || m.confirm != nil {
		t.Fatal("at the end, enter confirms")
	}
}

// The picker (ctrl+b o): the selection wraps both ways, the filter edits
// and resets the selection, and enter on nothing does nothing.
func TestPickerKeys(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, terminalsMsg{terms: []orca.Terminal{{Handle: "term_1", Title: "api shell"}, {Handle: "term_2", Title: "web shell"}}})
	m = prefixed(t, m, runes("o"))
	n := len(m.pickerEntries())
	if n < 3 {
		t.Fatalf("test setup: %d entries", n)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if m.picker.index != n-1 {
		t.Fatalf("up from the first entry wraps to the last: %d", m.picker.index)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.picker.index != 0 {
		t.Fatalf("down from the last wraps to the first: %d", m.picker.index)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyShiftTab})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlN})
	if m.picker.index != 0 {
		t.Fatalf("shift+tab then ctrl+n comes back: %d", m.picker.index)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	for _, k := range []tea.KeyMsg{runes("w"), runes("e"), runes("b"), {Type: tea.KeySpace}} {
		m = step(t, m, k)
	}
	if m.picker.filter != "web " || m.picker.index != 0 {
		t.Fatalf("filter %q index %d: typing resets the selection", m.picker.filter, m.picker.index)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.picker.filter != "web" {
		t.Fatalf("backspace: %q", m.picker.filter)
	}
	m = step(t, m, runes("zzz"))
	if len(m.pickerEntries()) != 0 {
		t.Fatal("test setup: the filter should match nothing")
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown}) // nothing to move to
	before := m.tree.Focused().Content
	m, cmd := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || m.picker.open || m.tree.Focused().Content != before {
		t.Fatal("enter with no entry closes the picker and opens nothing")
	}
	m = prefixed(t, m, runes("o"))
	for range 4 {
		m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace}) // an empty filter stays empty
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker.open {
		t.Fatal("esc closes the picker")
	}
}

// INSERT editing: backspace on nothing, ctrl+u clears, space types, a
// multi-line paste is cleaned, and blank input sends nothing.
func TestInsertEditingKeys(t *testing.T) {
	m, w := newTestModel(t)
	m = step(t, m, runes("i"))
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = step(t, m, runes("ab"))
	m = step(t, m, tea.KeyMsg{Type: tea.KeySpace})
	m = step(t, m, runes("c"))
	if m.input != "ab c" {
		t.Fatalf("input %q", m.input)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.input != "" {
		t.Fatalf("ctrl+u clears: %q", m.input)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("one\x1b[31m\ntwo"), Paste: true})
	if strings.Contains(m.input, "\x1b") || !strings.Contains(m.input, "one") || !strings.Contains(m.input, "two") {
		t.Fatalf("pasted input %q", m.input)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlU})
	m = step(t, m, runes("   "))
	m, cmd := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	runCmd(t, m, cmd)
	if len(w.sent) != 0 {
		t.Fatalf("blank input sent %v", w.sent)
	}
}

// j/k and the page keys move the cursor of the focused pane, clamped to
// its rows; in the center they scroll the chat three lines a step.
func TestMoveCursorInEachPane(t *testing.T) {
	m, _ := newTestModel(t)
	m.focus = layout.PaneSidebar
	rows := len(m.sidebarRows())
	m = step(t, m, runes("G"))
	if m.sideCursor != rows-1 {
		t.Fatalf("G: sidebar cursor %d of %d", m.sideCursor, rows)
	}
	m = step(t, m, runes("j"))
	if m.sideCursor != rows-1 {
		t.Fatal("j stops at the last row")
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	m = step(t, m, runes("k"))
	if m.sideCursor != 0 {
		t.Fatalf("page up then k: cursor %d", m.sideCursor)
	}

	m.focus = layout.PaneHome
	sel := len(m.homeSelectable())
	m = step(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.homeCursor != sel-1 {
		t.Fatalf("page down in Home: cursor %d of %d", m.homeCursor, sel)
	}
	m = step(t, m, runes("g"))
	if m.homeCursor != 0 {
		t.Fatalf("g: %d", m.homeCursor)
	}

	m.focus = layout.PaneCenter
	id := m.tree.Focused().ID
	m = step(t, m, runes("k"))
	if m.scroll[id] != 3 {
		t.Fatalf("k scrolls three lines up: %d", m.scroll[id])
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.scroll[id] != 33 {
		t.Fatalf("ctrl+u scrolls ten steps: %d", m.scroll[id])
	}
	m = step(t, m, runes("G"))
	if m.scroll[id] != 0 {
		t.Fatalf("G goes back to the newest line: %d", m.scroll[id])
	}
}

// A number key answers only a selected Needs you item, and only with an
// option it has.
func TestAnswerKeysNeedANeedsYouItemAndAnOption(t *testing.T) {
	m, w := newTestModel(t)
	m.focus = layout.PaneHome
	sel := m.homeSelectable()
	q, other := -1, -1
	for i, l := range sel {
		switch {
		case l.item != nil && l.item.Question != nil && q < 0:
			q = i
		case l.item != nil && l.item.Question == nil && other < 0:
			other = i
		}
	}
	if q < 0 || other < 0 {
		t.Fatalf("test setup: question at %d, other item at %d", q, other)
	}
	m.homeCursor = other
	m = step(t, m, runes("1"))
	if m.confirm != nil || !strings.Contains(m.status, "select a Needs you item first") {
		t.Fatalf("on an item without a question: confirm %v, status %q", m.confirm, m.status)
	}
	m.homeCursor = q
	m = step(t, m, runes("3"))
	if m.confirm != nil || !strings.Contains(m.status, "has 2 options") {
		t.Fatalf("option 3 of 2: confirm %v, status %q", m.confirm, m.status)
	}
	m.focus = layout.PaneSidebar
	m = step(t, m, runes("1"))
	if m.confirm != nil {
		t.Fatal("a number outside Home answers nothing")
	}
	if len(w.answers) != 0 {
		t.Fatal("nothing may be written")
	}
}

func headRow(t *testing.T, m *Model, botID string) int {
	t.Helper()
	for i, r := range m.sidebarRows() {
		if r.head && r.botID == botID {
			return i
		}
	}
	t.Fatalf("no sidebar row for %s", botID)
	return -1
}

// Enter on a bot opens its Home: the chat marked Home, else the bot's
// session id (bots.list), else nothing. In CLI fallback the session id is
// missing (the CLI's bot list does not have it), so the Home mark is what
// keeps this working.
func TestEnterOnABotOpensItsHome(t *testing.T) {
	m, _ := newTestModel(t)
	m.focus = layout.PaneSidebar

	// Mercury's chats carry the Home mark.
	m.sideCursor = headRow(t, m, "mercury")
	m, open := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = runCmd(t, m, open)
	if c := m.tree.Focused().Content; c.Kind != split.KindChat || c.ID != "c-mercury-home" {
		t.Fatalf("mercury: %+v", c)
	}

	// No Home mark in the chats: the session id from bots.list.
	m.focus = layout.PaneSidebar
	m = step(t, m, chatsMsg{botID: "andro", chats: []orca.Chat{{ID: "c-side", Title: "Side"}}})
	m.sideCursor = headRow(t, m, "andro")
	m, _ = stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if c := m.tree.Focused().Content; c.ID != "c-andro-home" {
		t.Fatalf("andro: %+v", c)
	}

	// Neither (CLI fallback with no Home chat): nothing opens.
	res := testBots()
	res.Bots[2].ChatSessionID = ""
	m.focus = layout.PaneSidebar
	m = step(t, m, botsMsg{res: res})
	m.sideCursor = headRow(t, m, "andro")
	before := m.tree.Focused().Content
	m, cmd := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || m.tree.Focused().Content != before {
		t.Fatalf("with no Home to open, enter does nothing: %+v", m.tree.Focused().Content)
	}
}
