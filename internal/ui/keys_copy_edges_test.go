package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// Behavior that mutation testing showed was unchecked: which keys an
// overlay takes from a local terminal, closing help, the theme filter,
// zoom and the sidebar cursor, copy mode's cursor and scroll, and the
// pane edges for a mouse press.

// While an overlay is open, keys go to it, never to the focused shell.
func TestOverlaysTakeKeysFromALocalTerminal(t *testing.T) {
	for name, open := range map[string]func(*Model){
		"theme picker": func(m *Model) { m.openThemePicker() },
		"model picker": func(m *Model) { m.modelPicker.open = true },
		"picker":       func(m *Model) { m.picker = pickerState{open: true} },
	} {
		t.Run(name, func(t *testing.T) {
			lm := newLocalModel(t, dump(1, "")...)
			lm.start()
			lm.waitText("READY")
			open(lm.m)
			lm.keys(runes("j"), keyEsc) // both for the overlay
			lm.keys(runes("z"))         // the first byte the shell gets
			if g := lm.got(); g != "7a" {
				t.Fatalf("the shell got %q; the overlay should have taken j", g)
			}
		})
	}
}

func TestHelpClosesOnlyWithItsKeys(t *testing.T) {
	for _, k := range []tea.KeyMsg{keyEsc, runes("?"), runes("q"), keyEnter} {
		m, _ := newTestModel(t)
		m = step(t, m, runes("?"))
		m = step(t, m, runes("x"))
		if !m.help {
			t.Fatal("x closed the help")
		}
		if m = step(t, m, k); m.help {
			t.Fatalf("%s did not close the help", k)
		}
	}
}

func typeInto(t *testing.T, m *Model, s string) *Model {
	t.Helper()
	for _, r := range s {
		k := runes(string(r))
		if r == ' ' {
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		m = step(t, m, k)
	}
	return m
}

func TestThemeFilterMatchesTheLabelOrTheID(t *testing.T) {
	m, _ := newTestModel(t)
	var name, label string
	for _, th := range m.themes() {
		l := strings.ToLower(th.Label())
		if !strings.Contains(th.Name, l) && !strings.Contains(l, th.Name) {
			name, label = th.Name, l
			break
		}
	}
	if name == "" {
		t.Fatal("test setup: every theme's label is its id")
	}
	for _, f := range []string{label, name} {
		m = step(t, m, runes("t"))
		m = typeInto(t, m, f)
		found := false
		for _, th := range m.pickerThemes() {
			found = found || th.Name == name
		}
		if !found {
			t.Errorf("filter %q does not list %s", f, name)
		}
		m = step(t, m, keyEsc)
	}
}

func TestThemeFilterBackspaceAndClear(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("t"))
	m = typeInto(t, m, "ab")
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.themePicker.filter != "a" {
		t.Fatalf("backspace: filter %q", m.themePicker.filter)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace}) // on an empty filter
	if m.themePicker.filter != "" {
		t.Fatalf("filter %q", m.themePicker.filter)
	}
	// Clearing keeps the previewed theme selected.
	m = typeInto(t, m, "nord")
	if m.theme.Name != "nord" {
		t.Fatalf("test setup: previewing %s", m.theme.Name)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.theme.Name != "nord" || m.pickerThemes()[m.themePicker.index].Name != "nord" {
		t.Fatalf("after ctrl+u: theme %s, selected %s", m.theme.Name, m.pickerThemes()[m.themePicker.index].Name)
	}
}

// Zoom shows one pane: focus cannot leave it for the side columns.
func TestZoomKeepsFocusInTheCenter(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("z"))
	if !m.flags.Zoom || m.focus != layout.PaneCenter {
		t.Fatal("test setup: z zooms the center")
	}
	m = prefixed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != layout.PaneCenter {
		t.Fatalf("ctrl+b ← left the zoomed pane for %v", m.focus)
	}
	for range 3 {
		m = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if m.focus != layout.PaneCenter {
			t.Fatalf("tab left the zoomed pane for %v", m.focus)
		}
	}
}

func TestSidebarUpMovesUpAndChatsKeepTheirPlace(t *testing.T) {
	m, _ := newTestModel(t)
	m.focus = layout.PaneSidebar
	m.sideCursor = 2
	m = step(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if m.sideCursor != 1 {
		t.Fatalf("up: cursor %d, want 1", m.sideCursor)
	}
	// With a chat in the center, moving in the sidebar fetches nothing.
	if m.tree.Focused().Content.Kind != split.KindChat {
		t.Fatal("test setup: a chat is focused")
	}
	if _, cmd := stepCmd(t, m, runes("j")); cmd != nil {
		t.Fatal("moving the sidebar cursor refreshed Home while a chat was focused")
	}
}

// Folding and unfolding every bot keeps the cursor on the bot it was on
// (folding used to read the bot after the rows had changed, and moved the
// cursor to another bot).
func TestFoldingEveryBotKeepsTheCursorOnItsBot(t *testing.T) {
	for _, start := range []func(*Model) int{
		func(m *Model) int { return headRow(t, m, "mercury") },
		func(m *Model) int { return headRow(t, m, "mercury") + 2 }, // a mercury chat
	} {
		m, _ := newTestModel(t)
		m.focus = layout.PaneSidebar
		m.sideCursor = start(m)
		m = step(t, m, runes("-"))
		if r := m.currentSidebarRow(); r == nil || !r.head || r.botID != "mercury" {
			t.Fatalf("after -: cursor on %+v, want the mercury row", r)
		}
		m = step(t, m, runes("+"))
		if r := m.currentSidebarRow(); r == nil || !r.head || r.botID != "mercury" {
			t.Fatalf("after - and +: cursor on %+v, want the mercury row", r)
		}
	}
}

func TestCopyModeCursorAndScroll(t *testing.T) {
	m, _, _ := withClip(t)
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 12})
	m.View()
	leaf := m.tree.Focused().ID
	m = prefixed(t, m, runes("["))
	pv := m.panes[leaf]
	if want := min(pv.top+pv.rows, len(pv.lines)) - 1; m.copyMode.cur.line != want {
		t.Fatalf("copy mode starts on line %d, want the last one shown (%d)", m.copyMode.cur.line, want)
	}
	n := len(pv.lines)
	if n <= pv.rows+2 {
		t.Fatalf("test setup: %d lines in %d rows", n, pv.rows)
	}
	m = step(t, m, runes("g"))
	if m.scroll[leaf] != n-pv.rows {
		t.Fatalf("g: scroll %d, want %d (first line at the top)", m.scroll[leaf], n-pv.rows)
	}
	for range 2 {
		m = step(t, m, runes("j"))
	}
	m = step(t, m, runes("k"))
	if m.copyMode.cur.line != 1 || m.scroll[leaf] != n-pv.rows {
		t.Fatalf("g j j k: line %d scroll %d; want line 1, scroll unchanged", m.copyMode.cur.line, m.scroll[leaf])
	}
}

func TestCopyModeBeforeTheFirstFrame(t *testing.T) {
	m, _ := newTestModel(t)
	m.panes = map[int]*paneView{}
	m = prefixed(t, m, runes("["))
	if !m.copyMode.on {
		t.Fatalf("copy mode needs no frame drawn first; status %q", m.status)
	}
}

// A press just outside the text rows and columns starts no selection.
func TestPressOnThePaneEdgeSelectsNothing(t *testing.T) {
	m, _, _ := withClip(t)
	leaf := m.tree.Focused().ID
	pv := m.panes[leaf]
	for _, p := range [][2]int{{pv.x - 1, pv.y}, {pv.x + pv.w, pv.y}, {pv.x, pv.y - 1}, {pv.x, pv.y + pv.rows}} {
		m.sel = nil
		m.selectionPress(m.tree.Focused(), p[0], p[1])
		if m.sel != nil {
			t.Errorf("press at %v (pane %d,%d %dx%d) started a selection", p, pv.x, pv.y, pv.w, pv.rows)
		}
	}
	m.selectionPress(m.tree.Focused(), pv.x, pv.y)
	if m.sel == nil {
		t.Fatal("a press on the first cell selects")
	}
}

// Two clicks count as a double click only within multiClick.
func TestDoubleClickNeedsTwoClicksInTime(t *testing.T) {
	m, _, c := withClip(t)
	now := testNow
	m.opts.Now = func() time.Time { return now }
	x, y := cellOf(t, m, m.tree.Focused().ID, "plan")
	m = mouse(t, m, press(x+1, y))
	m = mouse(t, m, release(x+1, y))
	now = now.Add(multiClick)
	m = mouse(t, m, press(x+1, y))
	mouse(t, m, release(x+1, y))
	if len(c.copied) != 0 {
		t.Fatalf("clicks %v apart copied %q", multiClick, c.copied)
	}
}

func TestPastingOnlyNewlinesIntoAnEmptyTerminalLineAsksNothing(t *testing.T) {
	m, _ := withNewTerminal(t)
	if cmd := m.pasteIntoTerminal("term_new", "\n\n"); cmd != nil || m.confirm != nil {
		t.Fatalf("a paste of blank lines asked %v", m.confirm)
	}
	if m.termLine["term_new"] != "" {
		t.Fatalf("line %q", m.termLine["term_new"])
	}
}

func TestPasteNeedsAChatOrTerminal(t *testing.T) {
	m, _, c := withClip(t)
	c.paste = "text"
	m.tree.Focused().Content = split.Content{}
	m = step(t, m, ctrlB)
	m, cmd := stepCmd(t, m, runes("]"))
	runCmd(t, m, cmd)
	if !strings.Contains(m.status, "focus a chat or terminal") || m.input != "" {
		t.Fatalf("status %q input %q", m.status, m.input)
	}
}

// Bubble Tea draws at its frame rate, so a key can arrive after Home
// shrank and before the frame that clamps the cursor: Enter and the answer
// keys must not index past the list. On a line that is not a Needs you
// item, the answer keys only say so.
func TestHomeKeysPastTheListOrOffAnItem(t *testing.T) {
	m, w := newTestModel(t)
	m = step(t, m, itemsMsg{botID: "pluto", res: orca.ItemsResult{}})
	m.focus = layout.PaneHome
	m.homeCursor = len(m.homeSelectable()) // the list shrank under the cursor
	m = step(t, m, keyEnter)
	m = step(t, m, runes("1"))
	if m.confirm != nil || len(w.sent) != 0 {
		t.Fatal("a key past the end of Home asked or sent something")
	}

	m = step(t, m, workMsg{botID: "pluto", work: []orca.Work{{Title: "a worker", State: "working", DispatchID: "ctx_w1"}}})
	m.homeCursor = -1
	for i, l := range m.homeSelectable() {
		if l.item == nil && m.homeCursor < 0 {
			m.homeCursor = i
		}
	}
	if m.homeCursor < 0 {
		t.Fatal("test setup: no selectable line without an item")
	}
	m = step(t, m, runes("1"))
	if m.confirm != nil || !strings.Contains(m.status, "Needs you item") {
		t.Fatalf("answer off an item: confirm %v, status %q", m.confirm, m.status)
	}
}

// A failed paste chunk names exactly which lines were sent, which may be
// partly typed and how many were not sent.
func TestPasteFailureMessageIsExact(t *testing.T) {
	lines := make([]string, 10)
	for i := range lines {
		lines[i] = fmt.Sprintf("echo %d", i+1)
	}
	for _, c := range []struct {
		from, n int
		want    string
	}{
		{3, 1, "paste stopped at line 4: 3 of 10 lines sent, line 4 may be partly typed, 6 not sent: "},
		{3, 4, "paste stopped at line 4: 3 of 10 lines sent, lines 4–7 may be partly typed, 3 not sent: "},
		{8, 2, "paste stopped at line 9: 8 of 10 lines sent, lines 9–10 may be partly typed: "},
	} {
		m, _ := withNewTerminal(t)
		m.paste = &pasteState{id: 7, handle: "term_new", lines: lines, sent: c.from}
		m.onPasteChunk(pasteChunkMsg{id: 7, from: c.from, n: c.n, err: errors.New("boom")})
		if !strings.HasPrefix(m.status, c.want) || !m.statusBad || m.paste != nil {
			t.Errorf("from %d n %d: status %q\nwant prefix %q", c.from, c.n, m.status, c.want)
		}
	}
	// A reply for another paste changes nothing.
	m, _ := withNewTerminal(t)
	m.paste = &pasteState{id: 7, handle: "term_new", lines: lines}
	m.onPasteChunk(pasteChunkMsg{id: 6, n: 1, err: errors.New("old")})
	if m.paste == nil || m.statusBad {
		t.Fatal("a stale chunk reply stopped the current paste")
	}
}
