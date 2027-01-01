package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

func TestItemChatResolution(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, chatsMsg{botID: "pluto", chats: []orca.Chat{
		{ID: "c-pluto-home", Title: "Home", Home: true},
		{ID: "c-side", Title: "Side quest"},
	}})
	cases := []struct {
		name     string
		item     orca.Item
		want     string
		fallback bool
	}{
		{"with chat", orca.Item{Number: 1, Chat: &orca.ChatRef{ID: "c-side", Title: "Side quest"}}, "c-side", false},
		{"without chat", orca.Item{Number: 2}, "c-pluto-home", true},
		{"closed chat", orca.Item{Number: 3, Chat: &orca.ChatRef{ID: "c-gone", Title: "Old run"}}, "c-pluto-home", true},
	}
	for _, c := range cases {
		got, fellBack := m.itemChat("pluto", c.item)
		if got != c.want || fellBack != c.fallback {
			t.Errorf("%s: got %q (fallback %v), want %q (fallback %v)", c.name, got, fellBack, c.want, c.fallback)
		}
	}
}

func TestMatchQuestionEntry(t *testing.T) {
	conv := orca.Conversation{Entries: []orca.Entry{
		{Kind: "message", Role: "user", Text: "hello"},
		{Kind: "message", Role: "assistant", Text: "Do you want to Book the train? I recommend yes."},
		{Kind: "tool", Name: "Bash"},
		{Kind: "message", Role: "assistant", Text: "Unrelated later message."},
	}}
	item := orca.Item{Number: 7, Title: "Trip: continue?", Question: &orca.Question{Gist: "Book the train?"}}
	if got := matchItemEntry(conv, item); got != 1 {
		t.Fatalf("message ordinal = %d, want 1", got)
	}
	// The item number works too.
	conv.Entries[3].Text = "Opened #42 for the release."
	if got := matchItemEntry(conv, orca.Item{Number: 42, Title: "zzz"}); got != 2 {
		t.Fatalf("by number = %d, want 2", got)
	}
	if got := matchItemEntry(conv, orca.Item{Number: 99, Title: "nothing like it"}); got != -1 {
		t.Fatalf("no match = %d", got)
	}
}

// openHomeItem focuses Home, selects the n-th selectable row and presses Enter.
func openHomeItem(t *testing.T, m *Model, n int) *Model {
	t.Helper()
	m.focus = layout.PaneHome
	m.homeCursor = n
	m, cmd := stepCmd(t, m, keyEnter)
	return runCmd(t, m, cmd)
}

func TestEnterOnNeedsYouOpensChatWithCard(t *testing.T) {
	m, w := newTestModel(t)
	// Show Mercury's run chat first, so the item has to replace it.
	m = runCmd(t, m, m.open(m.chatContent("mercury", "c-run")))
	m = step(t, m, itemsMsg{botID: "mercury", res: testItems("mercury")})
	m.items["mercury"].Items[0].Chat = &orca.ChatRef{ID: "c-mercury-home", Title: "Home"}
	m = openHomeItem(t, m, 0)
	f := m.tree.Focused()
	if f.Content.Kind != split.KindChat || f.Content.ID != "c-mercury-home" || len(m.tree.Leaves()) != 1 {
		t.Fatalf("the item's chat replaces the pane: %+v", f.Content)
	}
	if rows := m.sidebarRows(); rows[m.sideCursor].chatID != "c-mercury-home" {
		t.Fatalf("sidebar selects the chat: %+v", rows[m.sideCursor])
	}
	if m.card == nil || m.card.item.Number != 7 {
		t.Fatal("the item card opens")
	}
	plain := ansi.Strip(m.View())
	for _, want := range []string{"#7 Trip: continue with the schedule?", "Book the train?", "1 Yes, now ★", "2 Not yet", "Latest: waiting on the owner."} {
		if !strings.Contains(plain, want) {
			t.Errorf("card missing %q\n%s", want, plain)
		}
	}
	// Option 2 asks first; nothing is written before y.
	m = step(t, m, runes("2"))
	if m.confirm == nil || len(w.answers) != 0 {
		t.Fatal("an option asks for confirmation first")
	}
	m, cmd := stepCmd(t, m, runes("y"))
	runCmd(t, m, cmd)
	if len(w.answers) != 1 || w.answers[0] != "Not yet" {
		t.Fatalf("answers = %q", w.answers)
	}
	m = step(t, m, keyEsc)
	if m.card != nil || m.tree.Focused().Content.ID != "c-mercury-home" {
		t.Fatal("esc closes the card and leaves the chat open")
	}
}

func TestClickOnCardOptionAnswersAfterConfirm(t *testing.T) {
	m, w := newTestModel(t)
	m = openHomeItem(t, m, 0)
	m.View()
	if m.card == nil || len(m.card.optionRows) == 0 {
		t.Fatal("card with options")
	}
	var y, opt int
	for row, o := range m.card.optionRows {
		if o == 0 {
			y, opt = row, o
		}
	}
	m = step(t, m, press(m.card.x+3, y))
	m = step(t, m, release(m.card.x+3, y))
	if m.confirm == nil || len(w.answers) != 0 {
		t.Fatalf("click on option %d asks first", opt)
	}
	m, cmd := stepCmd(t, m, runes("y"))
	runCmd(t, m, cmd)
	if len(w.answers) != 1 || w.answers[0] != "Yes, now" {
		t.Fatalf("answers = %q", w.answers)
	}
}

func TestItemOpenScrollsToTheQuestionAndFlashes(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 20})
	var entries []orca.Entry
	for i := 0; i < 30; i++ {
		entries = append(entries, orca.Entry{Kind: "message", Role: "assistant", Text: "filler message number " + string(rune('A'+i%26))})
		if i == 5 {
			entries = append(entries, orca.Entry{Kind: "message", Role: "assistant", Text: "Question: Book a refundable one? Pick below."})
		}
	}
	conv := orca.Conversation{Entries: entries}
	m.opts.Reader = convReader{conv: conv} // polls return this chat too
	m = step(t, m, convMsg{id: "c-pluto-home", conv: conv})
	m = openHomeItem(t, m, 0)
	m.View()
	pv := m.panes[m.tree.Focused().ID]
	first := -1
	for i, l := range pv.lines {
		if strings.Contains(l.plain, "Book a refundable one?") {
			first = i
			break
		}
	}
	if first < 0 || first < pv.top || first >= pv.top+pv.rows {
		t.Fatalf("question line %d not on screen (top %d rows %d)", first, pv.top, pv.rows)
	}
	if m.flash == nil || m.flash.entry != 6 {
		t.Fatalf("flash = %+v", m.flash)
	}
	m.opts.Now = func() time.Time { return time.Date(2027, 2, 9, 9, 12, 5, 0, time.Local) }
	m = step(t, m, flashEndMsg{})
	if m.flash != nil {
		t.Fatal("the flash ends")
	}
}

func TestNonNeedsYouItemOpensCardWithoutOptions(t *testing.T) {
	m, w := newTestModel(t)
	m = openHomeItem(t, m, 1) // #8 in progress
	if m.card == nil || m.card.item.Number != 8 {
		t.Fatalf("card = %+v", m.card)
	}
	plain := ansi.Strip(m.View())
	if len(m.card.optionRows) != 0 || !strings.Contains(plain, "#8 Packing list: Lisbon trip") {
		t.Fatalf("no options for an item that is not Needs you\n%s", plain)
	}
	m = step(t, m, runes("1"))
	if m.confirm != nil || len(w.answers) != 0 {
		t.Fatal("number keys do nothing without a question")
	}
}

func TestEnterOnWorkerOpensItsOutputInASplit(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, workMsg{botID: "pluto", work: []orca.Work{{Title: "budget-drafts", State: "working", DispatchID: "ctx_w1"}}})
	idx := -1
	for i, l := range m.homeSelectable() {
		if l.work != nil {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("worker rows are selectable")
	}
	m = openHomeItem(t, m, idx)
	f := m.tree.Focused()
	if len(m.tree.Leaves()) != 2 || f.Content.Kind != split.KindWorker || f.Content.ID != "ctx_w1" {
		t.Fatalf("worker split: %+v", f.Content)
	}
	plain := ansi.Strip(m.View())
	for _, want := range []string{"WORKER · BUDGET-DRAFTS", "read-only", "Rewriting the trip budget."} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q\n%s", want, plain)
		}
	}
	m = step(t, m, runes("i"))
	if m.mode != modeNormal {
		t.Fatal("worker output is read-only")
	}
}

// homeRow returns the screen cell of the Home line containing substr.
func homeRow(t *testing.T, m *Model, substr string) (int, int) {
	t.Helper()
	m.View()
	hv := m.homeView
	for r := 0; r < hv.rows && hv.scroll+r < len(hv.lines); r++ {
		if strings.Contains(ansi.Strip(hv.lines[hv.scroll+r].render(m.theme.Bg, false)), substr) {
			return hv.x + 2, hv.y + r
		}
	}
	t.Fatalf("%q not in Home", substr)
	return 0, 0
}

func TestClickOnHomeRowsHitsTheRightLine(t *testing.T) {
	m, _ := newTestModel(t)
	x, y := homeRow(t, m, "Packing list: Lisbon trip")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if m.card == nil || m.card.item.Number != 8 {
		t.Fatalf("click on #8 opens it: %+v", m.card)
	}
	m = step(t, m, keyEsc)
	x, y = homeRow(t, m, "IN PROGRESS")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if m.card != nil {
		t.Fatal("a header is not clickable")
	}
}

func TestHoverUnderlinesClickableHomeRows(t *testing.T) {
	m, _ := newTestModel(t)
	x, y := homeRow(t, m, "Packing list: Lisbon trip")
	m = step(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	row := strings.Split(m.View(), "\n")[y]
	if !strings.Contains(row, "\x1b[4m") {
		t.Fatal("the hovered row is underlined")
	}
	hx, hy := homeRow(t, m, "IN PROGRESS")
	m = step(t, m, tea.MouseMsg{X: hx, Y: hy, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	if strings.Contains(strings.Split(m.View(), "\n")[hy], "\x1b[4m") {
		t.Fatal("headers are not clickable, so not underlined")
	}
}

// convReader serves one conversation for every chat.
type convReader struct {
	fakeReader
	conv orca.Conversation
}

func (r convReader) AgentRead(context.Context, string, int) (orca.Conversation, error) {
	return r.conv, nil
}

func TestPointerShapeOnlyWhereSupported(t *testing.T) {
	env := func(k, v string) func(string) string {
		return func(x string) string {
			if x == k {
				return v
			}
			return ""
		}
	}
	if !PointerShapeSupported(env("TERM", "xterm-kitty")) || !PointerShapeSupported(env("TERM_PROGRAM", "ghostty")) {
		t.Fatal("kitty and Ghostty take OSC 22")
	}
	if PointerShapeSupported(env("TERM_PROGRAM", "Apple_Terminal")) || PointerShapeSupported(env("TERM_PROGRAM", "iTerm.app")) {
		t.Fatal("not assumed elsewhere")
	}
	m, _ := newTestModel(t)
	m.opts.PointerShape = true
	x, y := homeRow(t, m, "Packing list: Lisbon trip")
	m = step(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	if !strings.Contains(strings.Split(m.View(), "\n")[y], pointerOn) {
		t.Fatal("pointer shape on the hovered row")
	}
	hx, hy := homeRow(t, m, "IN PROGRESS")
	m = step(t, m, tea.MouseMsg{X: hx, Y: hy, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	if !strings.Contains(strings.Split(m.View(), "\n")[y], pointerOff) {
		t.Fatal("leaving the row resets the pointer")
	}
}
