package ui

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/split"
)

var (
	keyLeft     = tea.KeyMsg{Type: tea.KeyLeft}
	keyRight    = tea.KeyMsg{Type: tea.KeyRight}
	keyTab      = tea.KeyMsg{Type: tea.KeyTab}
	keyShiftTab = tea.KeyMsg{Type: tea.KeyShiftTab}
)

// where names the focused pane: "side", "home" or the center leaf's name.
func where(m *Model, names map[int]string) string {
	switch m.focus {
	case layout.PaneSidebar:
		return "side"
	case layout.PaneHome:
		return "home"
	}
	return names[m.tree.Focused().ID]
}

// splitAndName splits the focused leaf (closing the picker it opens) and
// names the new leaf, so each test can follow focus by name.
func splitAndName(t *testing.T, m *Model, key string, names map[int]string, name string) *Model {
	t.Helper()
	m = prefixed(t, m, runes(key))
	m = step(t, m, keyEsc) // close the picker the split opens
	m.tree.Focused().Content = split.Content{Kind: split.KindTerminal, ID: "t-" + name, Title: name}
	names[m.tree.Focused().ID] = name
	return m
}

type focusStep struct {
	key  tea.KeyMsg
	want string
}

// walk presses each key (with or without the prefix) and checks focus.
func walk(t *testing.T, m *Model, names map[int]string, prefix bool, steps []focusStep) *Model {
	t.Helper()
	for i, s := range steps {
		if prefix {
			m = prefixed(t, m, s.key)
		} else {
			m = step(t, m, s.key)
		}
		if got := where(m, names); got != s.want {
			t.Fatalf("step %d (%s, prefix %v): focus %q, want %q", i, s.key, prefix, got, s.want)
		}
	}
	return m
}

func sideBySide(t *testing.T) (*Model, map[int]string) {
	m, _ := newTestModel(t)
	names := map[int]string{m.tree.Focused().ID: "A"}
	m = splitAndName(t, m, "%", names, "B")
	return m, names
}

func TestFocusMovesAcrossSideBySideSplits(t *testing.T) {
	path := []focusStep{
		{keyLeft, "A"}, {keyLeft, "side"}, {keyRight, "A"}, {keyRight, "B"},
		{keyRight, "home"}, {keyLeft, "B"}, {keyLeft, "A"},
	}
	for _, prefix := range []bool{false, true} {
		t.Run(fmt.Sprintf("prefix=%v", prefix), func(t *testing.T) {
			m, names := sideBySide(t)
			walk(t, m, names, prefix, path)
		})
	}
	// h / l do the same without the prefix.
	m, names := sideBySide(t)
	walk(t, m, names, false, []focusStep{{runes("h"), "A"}, {runes("h"), "side"}, {runes("l"), "A"}, {runes("l"), "B"}, {runes("l"), "home"}})
}

func TestFocusReturnsToTheLastFocusedLeaf(t *testing.T) {
	m, names := sideBySide(t)
	// Focus A, leave to home through B? No: jump to home with Tab-less moves.
	m = walk(t, m, names, false, []focusStep{{keyLeft, "A"}, {keyLeft, "side"}, {keyRight, "A"}})
	// From home, ← comes back to the last focused leaf.
	m = walk(t, m, names, false, []focusStep{{keyRight, "B"}, {keyRight, "home"}, {keyLeft, "B"}})
	_ = m
}

func TestFocusMovesBetweenStackedSplits(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		t.Run(fmt.Sprintf("prefix=%v", prefix), func(t *testing.T) {
			m, _ := newTestModel(t)
			names := map[int]string{m.tree.Focused().ID: "A"}
			m = splitAndName(t, m, "\"", names, "B")
			walk(t, m, names, prefix, []focusStep{
				{tea.KeyMsg{Type: tea.KeyUp}, "A"}, {tea.KeyMsg{Type: tea.KeyDown}, "B"},
				{keyLeft, "side"}, {keyRight, "B"}, {tea.KeyMsg{Type: tea.KeyUp}, "A"}, {keyRight, "home"},
			})
		})
	}
	// With the prefix, k / j move between stacked leaves too.
	m, _ := newTestModel(t)
	names := map[int]string{m.tree.Focused().ID: "A"}
	m = splitAndName(t, m, "\"", names, "B")
	walk(t, m, names, true, []focusStep{{runes("k"), "A"}, {runes("j"), "B"}})
}

// nested: A | (B over C)
func nested(t *testing.T) (*Model, map[int]string) {
	m, names := sideBySide(t)
	m = splitAndName(t, m, "\"", names, "C")
	return m, names
}

func TestFocusMovesAcrossNestedSplits(t *testing.T) {
	up, down := tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyDown}
	for _, prefix := range []bool{false, true} {
		t.Run(fmt.Sprintf("prefix=%v", prefix), func(t *testing.T) {
			m, names := nested(t)
			walk(t, m, names, prefix, []focusStep{
				{up, "B"}, {down, "C"}, {keyLeft, "A"}, {keyLeft, "side"}, {keyRight, "A"},
				{keyRight, "B"}, {keyRight, "home"}, {keyLeft, "B"}, {down, "C"}, {keyRight, "home"},
			})
		})
	}
}

func TestTabCyclesEveryPaneInOrder(t *testing.T) {
	m, names := nested(t)
	m = walk(t, m, names, false, []focusStep{
		{keyTab, "home"}, {keyTab, "side"}, {keyTab, "A"}, {keyTab, "B"}, {keyTab, "C"}, {keyTab, "home"},
	})
	walk(t, m, names, false, []focusStep{
		{keyShiftTab, "C"}, {keyShiftTab, "B"}, {keyShiftTab, "A"}, {keyShiftTab, "side"}, {keyShiftTab, "home"},
	})
}

func TestClickFocusesAnyLeaf(t *testing.T) {
	m, names := nested(t)
	m.View()
	rects := m.tree.Layout(m.centerRect())
	for id, name := range names {
		r := rects[id]
		m = step(t, m, press(r.X+r.W/2, r.Y+r.H/2))
		m = step(t, m, release(r.X+r.W/2, r.Y+r.H/2))
		if got := where(m, names); got != name {
			t.Fatalf("click on %s focused %s", name, got)
		}
	}
}

func TestClosingALeafFocusesANeighbour(t *testing.T) {
	m, names := nested(t)
	m = prefixed(t, m, runes("x")) // closes C
	if m.focus != layout.PaneCenter || names[m.tree.Focused().ID] != "B" {
		t.Fatalf("after closing C focus is %q", where(m, names))
	}
	m = walk(t, m, names, false, []focusStep{{keyLeft, "A"}})
	m = prefixed(t, m, runes("x")) // closes A
	if got := where(m, names); got != "B" {
		t.Fatalf("after closing A focus is %q", got)
	}
}
