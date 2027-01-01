package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/usage"
)

// fakeWriter records writes; nothing reaches Orca.
type fakeWriter struct {
	sent      []string
	answers   []string
	termSent  []string // handle|text|enter
	sendErr   error
	botSet    []string // bot|model|effort
	botSetErr error
	// sendHook, when set, decides each TerminalSend's error from its text.
	sendHook func(text string) error
	// deadlines records how long each TerminalSend had left on its context.
	deadlines []time.Duration
	cleared   []string // ClearChat's chats
	clearErr  error
}

func (w *fakeWriter) ClearChat(ctx context.Context, chatID string) error {
	w.cleared = append(w.cleared, chatID)
	return w.clearErr
}

func (w *fakeWriter) BotSet(ctx context.Context, bot, model, effort string) (orca.Bot, error) {
	w.botSet = append(w.botSet, bot+"|"+model+"|"+effort)
	if w.botSetErr != nil {
		return orca.Bot{}, w.botSetErr
	}
	b := orca.Bot{Name: bot}
	b.Launch.Model = model
	b.Launch.Options.Effort = effort
	return b, nil
}

func (w *fakeWriter) SendMessage(ctx context.Context, chatID, text string) error {
	w.sent = append(w.sent, chatID+"|"+text)
	return nil
}
func (w *fakeWriter) AnswerItem(ctx context.Context, item orca.Item, decision int, label string) error {
	w.answers = append(w.answers, label)
	return nil
}
func (w *fakeWriter) TerminalSend(ctx context.Context, handle, text string, enter bool) error {
	w.termSent = append(w.termSent, fmt.Sprintf("%s|%s|%v", handle, text, enter))
	if dl, ok := ctx.Deadline(); ok {
		w.deadlines = append(w.deadlines, time.Until(dl))
	}
	if w.sendHook != nil {
		return w.sendHook(text)
	}
	return w.sendErr
}
func (w *fakeWriter) TerminalInterrupt(ctx context.Context, handle string) error {
	w.termSent = append(w.termSent, handle+"|^C")
	return w.sendErr
}

// fakeReader serves fixed data; tests mostly inject data messages directly.
type fakeReader struct{}

func (fakeReader) Status(context.Context) (orca.Status, error) {
	return orca.Status{RuntimeID: "rt"}, nil
}
func (fakeReader) Bots(context.Context) (orca.BotsResult, error) {
	return testBots(), nil
}
func (fakeReader) Chats(_ context.Context, botID string) ([]orca.Chat, error) {
	return testChats()[botID], nil
}
func (fakeReader) AgentRead(_ context.Context, id string, _ int) (orca.Conversation, error) {
	return testConversation(id), nil
}
func (fakeReader) AgentStates(context.Context) (map[string]string, error) {
	return map[string]string{"c-pluto-home": "working", "c-run": "done"}, nil
}
func (fakeReader) Items(_ context.Context, botID string) (orca.ItemsResult, error) {
	return testItems(botID), nil
}
func (fakeReader) Work(context.Context, string) ([]orca.Work, error) {
	return []orca.Work{{Title: "budget-drafts", State: "working", DispatchID: "ctx_w1", StartedAt: time.Now().Add(-12 * time.Minute).UnixMilli()}}, nil
}
func (fakeReader) Terminals(context.Context) ([]orca.Terminal, error) {
	return []orca.Terminal{{Handle: "term_1", Title: "api shell", Connected: true}}, nil
}
func (fakeReader) TerminalScreen(context.Context, string) (orca.Screen, error) {
	return orca.Screen{Handle: "term_1", Lines: []string{"$ go test ./...", "ok"}}, nil
}
func (fakeReader) ItemShow(_ context.Context, n int) (orca.ItemDetail, error) {
	d := orca.ItemDetail{Item: orca.Item{Number: n}}
	d.Events = append(d.Events, orca.ItemEvent{Kind: "commented"})
	d.Events[0].Data.Text = "Latest: waiting on the owner."
	return d, nil
}
func (fakeReader) AgentModels(_ context.Context, agent string) ([]orca.ModelInfo, error) {
	return testModels(), nil
}
func (fakeReader) ChatTree(context.Context, string) ([]orca.ChatTreeChat, error) {
	return nil, fmt.Errorf("no chat tree in this fake") // the sidebar falls back to agent.list
}

// WorktreePath: every folder workspace is the temp dir; anything else fails.
func (fakeReader) WorktreePath(_ context.Context, sel string) (string, error) {
	if strings.HasPrefix(sel, "folder:") {
		return os.TempDir(), nil
	}
	return "", errors.New("selector_not_found")
}

func (fakeReader) WorkerRead(_ context.Context, dispatch string, _ int) (orca.WorkerOutput, error) {
	return orca.WorkerOutput{Dispatch: dispatch, Source: "transcript", Worker: "working", Conv: orca.Conversation{Entries: []orca.Entry{
		{Kind: "message", Role: "assistant", Text: "Rewriting the trip budget."},
	}}}, nil
}

func testBots() orca.BotsResult {
	return orca.BotsResult{
		Bots: []orca.Bot{
			{ID: "pluto", Name: "Pluto", Agent: "claude", ChatSessionID: "c-pluto-home", FolderWorkspaceID: "f-pluto"},
			{ID: "mercury", Name: "Mercury", ChatSessionID: "c-mercury-home"},
			{ID: "andro", Name: "Andromeda", ChatSessionID: "c-andro-home"},
		},
		NeedsYou: map[string]int{"andro": 1},
	}
}

func testChats() map[string][]orca.Chat {
	return map[string][]orca.Chat{
		"pluto":   {{ID: "c-pluto-home", Title: "Home", Home: true}},
		"mercury": {{ID: "c-mercury-home", Title: "Home", Home: true}, {ID: "c-run", Title: "Run 29"}},
		"andro":   {{ID: "c-andro-home", Title: "Home", Home: true}},
	}
}

func testConversation(id string) orca.Conversation {
	return orca.Conversation{OrcaSessionID: id, State: "working", Entries: []orca.Entry{
		{Kind: "message", Role: "user", Text: "Can you plan a trip?"},
		{Kind: "tool", Name: "Bash", State: "completed"},
		{Kind: "tool", Name: "Write", State: "running"},
		{Kind: "message", Role: "assistant", Text: "## Provider bar\nOrca writes `usage` readings."},
	}}
}

func testItems(botID string) orca.ItemsResult {
	return orca.ItemsResult{BotID: botID, Counts: map[string]int{"done": 8}, Items: []orca.Item{
		{Number: 7, Title: "Trip: continue with the schedule?", Status: orca.StatusNeedsYou,
			Chat: &orca.ChatRef{ID: "c-pluto-home"},
			Question: &orca.Question{Gist: "Book a refundable one?", Decisions: []orca.Decision{{
				Question: "Book the train?", Replies: []orca.Reply{{Label: "Yes, now", Recommended: true}, {Label: "Not yet"}}}}}},
		{Number: 8, Title: "Packing list: Lisbon trip", Status: orca.StatusWorking},
		{Number: 9, Title: "PR #42 CI running", Status: orca.StatusWaiting, Wait: &orca.ItemWait{Text: "watch until 18:00"}},
		{Number: 3, Title: "Old thing", Status: orca.StatusDone},
	}}
}

// testNow is the instant the fixtures are written against (item and
// worker times, "Nm ago" labels).
var testNow = time.Date(2027, 2, 9, 9, 12, 0, 0, time.Local)

func testClock() time.Time { return testNow }

func newTestModel(t *testing.T) (*Model, *fakeWriter) {
	t.Helper()
	dir := t.TempDir()
	w := &fakeWriter{}
	m := New(Options{
		Reader:     fakeReader{},
		Writer:     w,
		Config:     config.Config{Theme: "amber"},
		ConfigPath: filepath.Join(dir, "config.toml"),
		StatePath:  filepath.Join(dir, "state.json"),
		Now:        testClock,
	})
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 45})
	m = step(t, m, botsMsg{res: testBots()})
	for id, chats := range testChats() {
		m = step(t, m, chatsMsg{botID: id, chats: chats})
	}
	// agent.list: the chats that are open (live) in Orca, with their state.
	m = step(t, m, statesMsg{states: map[string]string{"c-pluto-home": "working", "c-run": "done"}})
	m = step(t, m, convMsg{id: "c-pluto-home", conv: testConversation("c-pluto-home")})
	m = step(t, m, itemsMsg{botID: "pluto", res: testItems("pluto")})
	return m, w
}

func step(t *testing.T, m *Model, msg tea.Msg) *Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(*Model)
}

func stepCmd(t *testing.T, m *Model, msg tea.Msg) (*Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(*Model), cmd
}

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

var ctrlB = tea.KeyMsg{Type: tea.KeyCtrlB}

func prefixed(t *testing.T, m *Model, k tea.KeyMsg) *Model {
	t.Helper()
	return step(t, step(t, m, ctrlB), k)
}

func TestFirstBotHomeOpensInCenterWhenBotsArrive(t *testing.T) {
	m, _ := newTestModel(t)
	c := m.tree.Focused().Content
	if c.Kind != split.KindChat || c.ID != "c-pluto-home" || c.BotID != "pluto" {
		t.Fatalf("center leaf = %+v", c)
	}
	if m.homeBotID() != "pluto" {
		t.Fatalf("home bot = %q", m.homeBotID())
	}
}

func TestTabAndHLCyclePanes(t *testing.T) {
	m, _ := newTestModel(t)
	if m.focus != layout.PaneCenter {
		t.Fatalf("initial focus = %v", m.focus)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != layout.PaneHome {
		t.Fatalf("tab -> %v", m.focus)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != layout.PaneSidebar {
		t.Fatalf("tab wraps -> %v", m.focus)
	}
	m = step(t, m, runes("l"))
	if m.focus != layout.PaneCenter {
		t.Fatalf("l -> %v", m.focus)
	}
	m = step(t, m, runes("h"))
	if m.focus != layout.PaneSidebar {
		t.Fatalf("h -> %v", m.focus)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.focus != layout.PaneHome {
		t.Fatalf("shift+tab -> %v", m.focus)
	}
}

func TestSidebarNavigationAndToggles(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("h")) // sidebar
	rows := m.sidebarRows()
	if len(rows) == 0 || rows[0].botID != "pluto" || !rows[0].head {
		t.Fatalf("rows: %+v", rows)
	}
	// All groups start expanded: pluto(head, home) mercury(head, home, run) andro(head, home)
	if len(rows) != 7 {
		t.Fatalf("want 7 rows, got %d", len(rows))
	}
	m = step(t, m, runes("j"))
	m = step(t, m, runes("j"))
	if r := m.sidebarRows()[m.sideCursor]; r.botID != "mercury" || !r.head {
		t.Fatalf("cursor at %+v", r)
	}
	m = step(t, m, runes(" "))
	if !m.collapsed["mercury"] || len(m.sidebarRows()) != 5 {
		t.Fatalf("space should collapse mercury: %v rows=%d", m.collapsed, len(m.sidebarRows()))
	}
	m = step(t, m, runes("-"))
	if len(m.sidebarRows()) != 3 {
		t.Fatalf("- collapses all, rows=%d", len(m.sidebarRows()))
	}
	m = step(t, m, runes("+"))
	if len(m.sidebarRows()) != 7 {
		t.Fatalf("+ expands all, rows=%d", len(m.sidebarRows()))
	}
}

func TestEnterOnSidebarChatOpensItInFocusedLeaf(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("h"))
	for i := 0; i < 4; i++ { // pluto, home, mercury, mercury home, run
		m = step(t, m, runes("j"))
	}
	if r := m.sidebarRows()[m.sideCursor]; r.chatID != "c-run" {
		t.Fatalf("cursor at %+v", r)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if c := m.tree.Focused().Content; c.ID != "c-run" || c.BotID != "mercury" {
		t.Fatalf("leaf = %+v", c)
	}
	if m.homeBotID() != "mercury" {
		t.Fatalf("home should follow the open chat's bot, got %q", m.homeBotID())
	}
}

func TestZoomAndSidebarToggle(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("z"))
	if !m.flags.Zoom || m.focus != layout.PaneCenter {
		t.Fatal("z should zoom the center")
	}
	m = step(t, m, runes("z"))
	m = step(t, m, runes("b"))
	if !m.flags.SidebarCollapsed {
		t.Fatal("b should collapse the sidebar")
	}
	st, _ := config.LoadState(m.opts.StatePath)
	if !st.SidebarCollapsed {
		t.Fatal("sidebar collapse should persist")
	}
}

func TestPrefixSplitsFocusesAndCloses(t *testing.T) {
	m, _ := newTestModel(t)
	m = prefixed(t, m, runes("%"))
	if len(m.tree.Leaves()) != 2 || m.tree.Focused().Content.Kind != split.KindEmpty {
		t.Fatalf("prefix %% should split: %d leaves", len(m.tree.Leaves()))
	}
	if !m.picker.open {
		t.Fatal("a new empty leaf should open the picker")
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = prefixed(t, m, runes("\""))
	if len(m.tree.Leaves()) != 3 {
		t.Fatalf("prefix \" should split again: %d leaves", len(m.tree.Leaves()))
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = prefixed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.tree.Focused().Content.ID != "c-pluto-home" {
		t.Fatalf("prefix ← should focus the left leaf, at %+v", m.tree.Focused().Content)
	}
	m = prefixed(t, m, runes("l"))
	m = prefixed(t, m, runes("x"))
	if len(m.tree.Leaves()) != 2 {
		t.Fatalf("prefix x should close a leaf: %d", len(m.tree.Leaves()))
	}
	if m.prefix {
		t.Fatal("prefix must reset after a command")
	}
}

func TestPrefixArrowPastTheEdgeMovesToSidePane(t *testing.T) {
	m, _ := newTestModel(t)
	m = prefixed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != layout.PaneSidebar {
		t.Fatalf("prefix ← from the only leaf should reach the sidebar, focus=%v", m.focus)
	}
	m = prefixed(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.focus != layout.PaneCenter {
		t.Fatalf("prefix → from the sidebar returns to center, focus=%v", m.focus)
	}
}

func TestPickerAssignsTerminalToLeaf(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, terminalsMsg{terms: []orca.Terminal{{Handle: "term_1", Title: "api shell"}}})
	m = prefixed(t, m, runes("o"))
	if !m.picker.open {
		t.Fatal("prefix o opens picker")
	}
	for _, r := range "api" {
		m = step(t, m, runes(string(r)))
	}
	entries := m.pickerEntries()
	if len(entries) != 1 || entries[0].content.Kind != split.KindTerminal {
		t.Fatalf("filter should leave the terminal: %+v", entries)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if c := m.tree.Focused().Content; c.Kind != split.KindTerminal || c.ID != "term_1" {
		t.Fatalf("leaf = %+v", c)
	}
}

func TestKeyboardResizeAndResetPersist(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("h")) // sidebar focused
	before := layout.Compute(160, m.cols, m.flags).SideW
	m = prefixed(t, m, runes(">"))
	after := layout.Compute(160, m.cols, m.flags).SideW
	if after != before+2 {
		t.Fatalf("prefix > should grow sidebar by 2: %d -> %d", before, after)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyLeft, Alt: true})
	if got := layout.Compute(160, m.cols, m.flags).SideW; got != before {
		t.Fatalf("alt+← should shrink back: %d", got)
	}
	m = prefixed(t, m, runes(">"))
	st, _ := config.LoadState(m.opts.StatePath)
	if st.SidebarWidth != before+2 {
		t.Fatalf("width not persisted: %+v", st)
	}
	m = prefixed(t, m, runes("="))
	if m.cols != layout.Reset() {
		t.Fatalf("prefix = resets: %+v", m.cols)
	}
}

func TestPrefixHJKLResizesSplits(t *testing.T) {
	m, _ := newTestModel(t)
	m = prefixed(t, m, runes("%"))
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	r := m.centerRect()
	id := m.tree.Focused().ID
	w0 := m.tree.Layout(r)[id].W
	m = prefixed(t, m, runes("H"))
	if w := m.tree.Layout(r)[id].W; w <= w0 {
		t.Fatalf("prefix H should move the divider left, growing the right leaf: %d -> %d", w0, w)
	}
}

func TestMouseDragOnColumnBorderResizes(t *testing.T) {
	m, _ := newTestModel(t)
	g := layout.Compute(160, m.cols, m.flags)
	m = step(t, m, tea.MouseMsg{X: g.SideW - 1, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = step(t, m, tea.MouseMsg{X: g.SideW + 9, Y: 5, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	m = step(t, m, tea.MouseMsg{X: g.SideW + 9, Y: 5, Action: tea.MouseActionRelease})
	if got := layout.Compute(160, m.cols, m.flags).SideW; got != g.SideW+10 {
		t.Fatalf("drag should widen the sidebar by 10: %d -> %d", g.SideW, got)
	}
	st, _ := config.LoadState(m.opts.StatePath)
	if st.SidebarWidth != g.SideW+10 {
		t.Fatalf("drag not persisted: %+v", st)
	}
}

func TestMouseDragOnSplitDivider(t *testing.T) {
	m, _ := newTestModel(t)
	m = prefixed(t, m, runes("%"))
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	r := m.centerRect()
	first := m.tree.Leaves()[0].ID
	a := m.tree.Layout(r)[first]
	x := a.X + a.W - 1
	m = step(t, m, tea.MouseMsg{X: x, Y: 10, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = step(t, m, tea.MouseMsg{X: x + 6, Y: 10, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	m = step(t, m, tea.MouseMsg{X: x + 6, Y: 10, Action: tea.MouseActionRelease})
	if w := m.tree.Layout(r)[first].W; w != a.W+6 {
		t.Fatalf("divider drag: %d -> %d", a.W, w)
	}
}

func TestClickFocusesPane(t *testing.T) {
	m, _ := newTestModel(t)
	g := layout.Compute(160, m.cols, m.flags)
	m = step(t, m, tea.MouseMsg{X: g.HomeX + 5, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if m.focus != layout.PaneHome {
		t.Fatalf("click on home should focus it: %v", m.focus)
	}
}

func TestThemePickerPreviewsRevertsAndSaves(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("t"))
	if !m.themePicker.open {
		t.Fatal("t opens the theme picker")
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.theme.Name != "phosphor" {
		t.Fatalf("live preview should apply phosphor, got %s", m.theme.Name)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.theme.Name != "amber" || m.themePicker.open {
		t.Fatalf("esc reverts: %s", m.theme.Name)
	}
	m = step(t, m, runes("t"))
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.theme.Name != "mocha" {
		t.Fatalf("enter keeps mocha, got %s", m.theme.Name)
	}
	b, err := os.ReadFile(m.opts.ConfigPath)
	if err != nil || !strings.Contains(string(b), `theme = "mocha"`) {
		t.Fatalf("theme not saved: %q %v", b, err)
	}
}

func TestInsertModeSendsThroughWriter(t *testing.T) {
	m, w := newTestModel(t)
	m = step(t, m, runes("i"))
	if m.mode != modeInsert {
		t.Fatal("i enters insert mode")
	}
	for _, r := range "hi there" {
		m = step(t, m, runes(string(r)))
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m, cmd := stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter should return a send command")
	}
	runCmd(t, m, cmd)
	if len(w.sent) != 1 || w.sent[0] != "c-pluto-home|hi ther" {
		t.Fatalf("sent = %v", w.sent)
	}
	if m.input != "" {
		t.Fatalf("input should clear, got %q", m.input)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal {
		t.Fatal("esc leaves insert mode")
	}
	// In normal mode, q quits; in insert mode it would have been text.
	_, cmd = stepCmd(t, m, runes("q"))
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("q should quit")
	}
}

func TestInsertWorksOnTerminalLeaves(t *testing.T) {
	m, _ := newTestModel(t)
	m.tree.Focused().Content = split.Content{Kind: split.KindTerminal, ID: "term_1"}
	m.focus = layout.PaneSidebar
	m = step(t, m, tea.KeyMsg{Type: tea.KeyTab}) // center
	m = step(t, m, runes("i"))
	if m.mode != modeInsert || m.focus != layout.PaneCenter {
		t.Fatalf("i on a terminal leaf enters INSERT (mode %v, focus %v)", m.mode, m.focus)
	}
}

func TestAnsweringNeedsYouAsksForConfirmation(t *testing.T) {
	m, w := newTestModel(t)
	m = step(t, m, tea.KeyMsg{Type: tea.KeyTab}) // home
	m = step(t, m, runes("1"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "Yes, now") {
		t.Fatalf("1 should ask to confirm the first option: %+v", m.confirm)
	}
	m = step(t, m, runes("n"))
	if m.confirm != nil || len(w.answers) != 0 {
		t.Fatal("n cancels without writing")
	}
	m = step(t, m, runes("2"))
	m, cmd := stepCmd(t, m, runes("y"))
	runCmd(t, m, cmd)
	if len(w.answers) != 1 || w.answers[0] != "Not yet" {
		t.Fatalf("answers = %v", w.answers)
	}
}

func TestHelpOverlayToggles(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("?"))
	if !m.help {
		t.Fatal("? opens help")
	}
	if !strings.Contains(ansi.Strip(m.View()), "shortcuts") {
		t.Fatal("help overlay not rendered")
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.help {
		t.Fatal("esc closes help")
	}
}

func TestViewRendersAllRegionsAtExactSize(t *testing.T) {
	m, _ := newTestModel(t)
	rs, _ := usage.Parse([]byte(`{"version":1,"series":{"local|claude|default|session":{"windowMinutes":300,"points":[[1802181600,41,1802198400]]}}}`))
	m = step(t, m, usageMsg{readings: rs})
	out := m.View()
	lines := strings.Split(out, "\n")
	if len(lines) != 45 {
		t.Fatalf("view has %d lines, want 45", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 160 {
			t.Fatalf("line %d is %d wide, want 160: %q", i, w, ansi.Strip(l))
		}
	}
	plain := ansi.Strip(out)
	for _, want := range []string{"BOTS", "PLUTO · HOME", "HOME · PLUTO", "NEEDS YOU", "IN PROGRESS", "WAITING",
		"DONE", "Yes, now", "✓ Bash", "⟳ Write", "Can you plan a trip?", "NORMAL", "Claude", "41%", "1:chat*", "Andromeda"} {
		if !strings.Contains(plain, want) {
			t.Errorf("view missing %q", want)
		}
	}
}

func TestViewSurvivesTinyTerminals(t *testing.T) {
	m, _ := newTestModel(t)
	for _, sz := range [][2]int{{20, 6}, {40, 10}, {80, 24}} {
		m = step(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		lines := strings.Split(m.View(), "\n")
		if len(lines) != sz[1] {
			t.Fatalf("%v: %d lines", sz, len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) != sz[0] {
				t.Fatalf("%v: line width %d", sz, ansi.StringWidth(l))
			}
		}
	}
}

// runCmd executes a command and feeds resulting messages back, flattening batches.
func runCmd(t *testing.T, m *Model, cmd tea.Cmd) *Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = runCmd(t, m, c)
		}
		return m
	}
	if msg == nil {
		return m
	}
	return step(t, m, msg)
}

func TestWheelOverSidebarMovesCursor(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, tea.MouseMsg{X: 3, Y: 4, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	m = step(t, m, tea.MouseMsg{X: 3, Y: 4, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.sideCursor != 2 {
		t.Fatalf("wheel down twice should move the sidebar cursor to 2, got %d", m.sideCursor)
	}
}

func TestSnapshotLoadsLiveDataSynchronously(t *testing.T) {
	dir := t.TempDir()
	out := Snapshot(Options{
		Reader:    fakeReader{},
		Writer:    &fakeWriter{},
		Config:    config.Config{Theme: "amber"},
		UsagePath: filepath.Join(dir, "missing.json"),
		Now:       testClock,
	}, 140, 40, "mercury", "")
	plain := ansi.Strip(out)
	if len(strings.Split(out, "\n")) != 40 {
		t.Fatalf("snapshot should be 40 lines")
	}
	for _, want := range []string{"MERCURY · HOME", "HOME · MERCURY", "Can you plan a trip?", "budget-drafts", "Pluto"} {
		if !strings.Contains(plain, want) {
			t.Errorf("snapshot missing %q\n%s", want, plain)
		}
	}
}

func TestSnapshotWithoutBotShowsFirstBotAndAllChats(t *testing.T) {
	out := ansi.Strip(Snapshot(Options{
		Reader: fakeReader{},
		Writer: &fakeWriter{},
		Config: config.Config{Theme: "amber"},
		Now:    testClock,
	}, 140, 40, "", ""))
	for _, want := range []string{"PLUTO · HOME", "Run 29", "Can you plan a trip?", "NEEDS YOU"} {
		if !strings.Contains(out, want) {
			t.Errorf("snapshot missing %q\n%s", want, out)
		}
	}
}

func TestSnapshotWithTerminalShowsItInASideBySideSplit(t *testing.T) {
	w := &fakeWriter{}
	out := ansi.Strip(Snapshot(Options{
		Reader: fakeReader{},
		Writer: w,
		Config: config.Config{Theme: "amber"},
		Now:    testClock,
	}, 160, 30, "pluto", "term_1"))
	for _, want := range []string{"PLUTO · HOME", "TERM · API SHELL", "$ go test ./...", "line mode"} {
		if !strings.Contains(out, want) {
			t.Errorf("snapshot missing %q\n%s", want, out)
		}
	}
	// Both panes on the same rows: the chat title and terminal title share a line.
	found := false
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "PLUTO · HOME") && strings.Contains(l, "TERM · API SHELL") {
			found = true
		}
	}
	if !found {
		t.Errorf("want the terminal beside the chat\n%s", out)
	}
	if len(w.termSent)+len(w.sent) != 0 {
		t.Fatal("a snapshot only reads")
	}
}

func TestSidebarLegendFitsDefaultWidth(t *testing.T) {
	m, _ := newTestModel(t)
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "○ idle") || !strings.Contains(plain, "◐ needs you") {
		t.Fatalf("legend truncated:\n%s", plain)
	}
}

func TestLongChatListsAreCappedWithMoreRow(t *testing.T) {
	m, _ := newTestModel(t)
	chats := []orca.Chat{{ID: "h", Title: "Home", Home: true}}
	for i := 0; i < 10; i++ {
		chats = append(chats, orca.Chat{ID: fmt.Sprintf("c%d", i), Title: fmt.Sprintf("Run %d", i)})
	}
	m = step(t, m, chatsMsg{botID: "mercury", chats: chats})
	live := map[string]string{"c-pluto-home": "working"}
	for _, c := range chats {
		live[c.ID] = "done"
	}
	m = step(t, m, statesMsg{states: live})
	var mgr []sidebarRow
	for _, r := range m.sidebarRows() {
		if r.botID == "mercury" && !r.head {
			mgr = append(mgr, r)
		}
	}
	if len(mgr) != maxChatsShown+1 || !mgr[len(mgr)-1].more {
		t.Fatalf("want %d chats + more row, got %+v", maxChatsShown, mgr)
	}
	if !strings.Contains(ansi.Strip(m.View()), fmt.Sprintf("+%d more", 11-maxChatsShown)) {
		t.Fatal("more row not rendered")
	}
	// Enter on the more row shows every chat.
	m = step(t, m, runes("h"))
	for i, r := range m.sidebarRows() {
		if r.more {
			m.sideCursor = i
		}
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	n := 0
	for _, r := range m.sidebarRows() {
		if r.botID == "mercury" && !r.head {
			n++
		}
	}
	if n != 11 {
		t.Fatalf("enter on more should show all 11 chats, got %d", n)
	}
}

func TestNoUnstyledCellsAfterResetsInColor(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	m, _ := newTestModel(t)
	rs, _ := usage.Parse([]byte(`{"version":1,"series":{"local|claude|default|session":{"windowMinutes":300,"points":[[1802181600,41,1802198400]]}}}`))
	m = step(t, m, usageMsg{readings: rs})
	bare := regexp.MustCompile("\x1b\\[0m[^\x1b]")
	for i, l := range strings.Split(m.View(), "\n") {
		if loc := bare.FindStringIndex(l); loc != nil {
			t.Fatalf("line %d has a cell without theme colors after a reset: %q", i, ansi.Strip(l))
		}
		if !strings.HasPrefix(l, "\x1b[") {
			t.Fatalf("line %d does not start with the theme base style", i)
		}
	}
}

func TestTerminalLeafShowsScreenAndInputLine(t *testing.T) {
	m, _ := newTestModel(t)
	m = prefixed(t, m, runes("%"))
	m = step(t, m, terminalsMsg{terms: []orca.Terminal{{Handle: "term_1", Title: "api shell"}}})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyEnter}) // first picker entry is a chat; pick the terminal instead
	m.tree.Focused().Content = split.Content{Kind: split.KindTerminal, ID: "term_1", Title: "api shell"}
	m = step(t, m, screenMsg{handle: "term_1", screen: orca.Screen{Lines: []string{"$ go test ./...", "ok  all"}}})
	plain := ansi.Strip(m.View())
	for _, want := range []string{"TERM · API SHELL", "line mode", "$ go test ./...", "ok  all", "PLUTO · HOME", "i to type a line"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSidebarShowsOnlyOpenChatsUntilToggled(t *testing.T) {
	m, _ := newTestModel(t)
	// bots.chats also returns chats that are not closed but have no live
	// session (no tab in Orca); the GUI does not list those.
	m = step(t, m, chatsMsg{botID: "mercury", chats: []orca.Chat{
		{ID: "c-mercury-home", Title: "Home", Home: true},
		{ID: "c-run", Title: "Run 29"},
		{ID: "c-stale", Title: "Old run 3"},
	}})
	titles := func() []string {
		var out []string
		for _, r := range m.sidebarRows() {
			if r.botID == "mercury" && !r.head {
				out = append(out, r.title)
			}
		}
		return out
	}
	if got := titles(); len(got) != 2 || got[0] != "Home" || got[1] != "Run 29" {
		t.Fatalf("default should list Home and live chats only, got %v", got)
	}
	if strings.Contains(ansi.Strip(m.View()), "Old run 3") {
		t.Fatal("a chat without a live session must not be rendered by default")
	}
	m = step(t, m, runes("c"))
	if got := titles(); len(got) != 3 {
		t.Fatalf("c should show every non-closed chat, got %v", got)
	}
	m = step(t, m, runes("c"))
	if got := titles(); len(got) != 2 {
		t.Fatalf("c again should go back to open chats, got %v", got)
	}
}

func TestOpeningAChatSelectsAndRevealsItsBotInTheSidebar(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, tea.WindowSizeMsg{Width: 120, Height: 16})
	res := orca.BotsResult{NeedsYou: map[string]int{}}
	for i := 0; i < 20; i++ {
		res.Bots = append(res.Bots, orca.Bot{ID: fmt.Sprintf("b%d", i), Name: fmt.Sprintf("Bot%02d", i), ChatSessionID: fmt.Sprintf("h%d", i)})
	}
	m = step(t, m, botsMsg{res: res})
	for _, b := range res.Bots {
		m = step(t, m, chatsMsg{botID: b.ID, chats: []orca.Chat{{ID: b.ChatSessionID, Title: "Home", Home: true}}})
	}
	runCmd(t, m, m.open(m.chatContent("b19", "h19")))
	r := m.sidebarRows()[m.sideCursor]
	if r.botID != "b19" {
		t.Fatalf("opening a chat should move the sidebar selection to it, at %+v", r)
	}
	if !strings.Contains(ansi.Strip(m.View()), "Bot19") {
		t.Fatalf("selected bot must be scrolled into view:\n%s", ansi.Strip(m.View()))
	}
}

func TestWorkersListOnlyLiveWorkersWithMatchingCount(t *testing.T) {
	m, _ := newTestModel(t)
	now := m.opts.Now()
	m = step(t, m, workMsg{botID: "pluto", work: []orca.Work{
		{Title: "alpha-running", State: "working", StartedAt: now.Add(-5 * time.Minute).UnixMilli()},
		{Title: "beta-idle", State: "working", Idle: true, StartedAt: now.Add(-50 * time.Minute).UnixMilli()},
		{Title: "gamma-finished", State: "completed"},
		{Title: "delta-failed", State: "failed"},
	}})
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "WORKERS 2") || !strings.Contains(plain, "alpha-running") || !strings.Contains(plain, "beta-idle") {
		t.Fatalf("live workers missing or count wrong:\n%s", plain)
	}
	if strings.Contains(plain, "gamma-finished") || strings.Contains(plain, "delta-failed") {
		t.Fatal("finished and failed workers are not workers")
	}
	m = step(t, m, workMsg{botID: "pluto", work: []orca.Work{{Title: "gamma-finished", State: "completed"}}})
	plain = ansi.Strip(m.View())
	if !strings.Contains(plain, "WORKERS 0") || !strings.Contains(plain, "none running") || strings.Contains(plain, "gamma-finished") {
		t.Fatalf("no live workers: want count 0 and no rows:\n%s", plain)
	}
}
