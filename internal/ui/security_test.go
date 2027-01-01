package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/usage"
)

const hostile = "\x1b]52;c;cHduZWQ=\x07\u202eevil"

func noEscapes(t *testing.T, what, frame string) {
	t.Helper()
	for _, bad := range []string{"\x1b]52", "\x07", "\u202e", "\x1b]0;"} {
		if strings.Contains(frame, bad) {
			t.Fatalf("%s: frame carries %q", what, bad)
		}
	}
}

// M1, second barrier: errors built anywhere (not only parsed replies)
// never reach the status line or the offline badge raw.
func TestStatusAndOfflineAreCleaned(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, convMsg{id: "c-pluto-home", err: &orca.RPCError{Method: "agent.read", Message: "no agent " + hostile}})
	noEscapes(t, "status", m.View())
	if !strings.Contains(m.status, "no agent") {
		t.Fatalf("status = %q", m.status)
	}
	m = step(t, m, botsMsg{err: errors.New("down " + hostile)})
	v := m.View()
	noEscapes(t, "offline", v)
	if !strings.Contains(v, "offline: down") {
		t.Fatal("offline badge missing")
	}
}

// B2: a paste into a picker's filter is cleaned.
func TestPastedPickerFiltersAreCleaned(t *testing.T) {
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x" + hostile + "\ny"), Paste: true}
	m, _ := newTestModel(t)
	m = step(t, m, runes("o"))
	if !m.picker.open {
		t.Fatal("o opens the picker")
	}
	m = step(t, m, paste)
	noEscapes(t, "open picker", m.View())
	if strings.ContainsAny(m.picker.filter, "\x1b\n\u202e") {
		t.Fatalf("picker filter = %q", m.picker.filter)
	}
	m, _ = newTestModel(t)
	m = step(t, m, runes("t"))
	if !m.themePicker.open {
		t.Fatal("t opens the theme picker")
	}
	m = step(t, m, paste)
	noEscapes(t, "theme picker", m.View())
	if strings.ContainsAny(m.themePicker.filter, "\x1b\n\u202e") {
		t.Fatalf("theme filter = %q", m.themePicker.filter)
	}
}

// B6: odd provider names in the usage file draw cleanly.
func TestUsageProviderNamesAreSafe(t *testing.T) {
	m, _ := newTestModel(t)
	now := m.opts.Now()
	r := func(p string) usage.Reading {
		return usage.Reading{Provider: p, Window: "session", WindowMinutes: 300, Percent: 10, At: now.Add(-time.Minute), ResetsAt: now.Add(time.Hour)}
	}
	m = step(t, m, usageMsg{readings: []usage.Reading{r(""), r("évite" + hostile)}})
	v := m.View() // must not panic
	noEscapes(t, "usage", v)
	if !strings.Contains(v, "É") {
		t.Fatal("the initial of a provider is its first letter, not its first byte")
	}
}

// B7: the confirmation shows the whole text that will be sent.
func TestConfirmShowsTheWholeAnswer(t *testing.T) {
	m, w := newTestModel(t)
	label := "Yes" + strings.Repeat(" ", 120) + "and also delete the production database tonight"
	item := orca.Item{Number: 7, Title: "t", Status: orca.StatusNeedsYou, Chat: &orca.ChatRef{ID: "c-pluto-home"},
		Question: &orca.Question{Decisions: []orca.Decision{{Question: "Q?", Replies: []orca.Reply{{Label: label}}}}}}
	m.askAnswerItem(item, 0)
	plain := strings.Join(strings.Fields(screenText(m)), " ")
	if !strings.Contains(plain, "and also delete the production database tonight") {
		t.Fatalf("the tail of the answer is not shown:\n%s", screenText(m))
	}
	_ = w
}

func TestConfirmTooLongToFitNeedsScrollingBeforeYes(t *testing.T) {
	m, w := newTestModel(t)
	var b strings.Builder
	for i := range 80 {
		b.WriteString("line " + string(rune('A'+i%26)) + " of a very long answer\n")
	}
	b.WriteString("FINAL-PART")
	item := orca.Item{Number: 7, Title: "t", Status: orca.StatusNeedsYou, Chat: &orca.ChatRef{ID: "c-pluto-home"},
		Question: &orca.Question{Decisions: []orca.Decision{{Question: "Q?", Replies: []orca.Reply{{Label: b.String()}}}}}}
	m.askAnswerItem(item, 0)
	if strings.Contains(screenText(m), "FINAL-PART") {
		t.Fatal("test setup: the answer should not fit")
	}
	m, cmd := stepCmd(t, m, runes("y"))
	if m.confirm == nil || cmd != nil {
		t.Fatal("y must not confirm before the whole answer was shown")
	}
	for range 200 {
		if strings.Contains(screenText(m), "FINAL-PART") {
			break
		}
		m = step(t, m, runes("j"))
	}
	if !strings.Contains(screenText(m), "FINAL-PART") {
		t.Fatal("j never scrolled to the end of the answer")
	}
	m, cmd = stepCmd(t, m, runes("y"))
	if m.confirm != nil || cmd == nil {
		t.Fatal("after reading it all, y confirms")
	}
	_ = w
}
