// Package ui is the Bubble Tea front end: three resizable columns (bots,
// a tmux-like split center, home), a usage line and a status line.
package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/clipboard"
	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/links"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/theme"
	"github.com/marksabbath/orca-tui/internal/usage"
)

// Options wires the model to Orca and the filesystem.
type Options struct {
	Reader     orca.Reader
	Writer     orca.Writer
	Config     config.Config
	ConfigPath string
	State      config.State
	StatePath  string
	UsagePath  string
	// Fallback reports whether reads currently go through the CLI.
	Fallback func() bool
	// Clipboard backs copy (selection, copy mode) and ctrl+b ].
	Clipboard clipboard.Clipboard
	// Opener opens links (macOS `open`); Hyperlinks emits OSC 8.
	Opener     links.Opener
	Hyperlinks bool
	// PointerShape sends OSC 22 (pointer cursor) over clickable Home rows.
	PointerShape bool
	Now          func() time.Time
	// Tick schedules timers (tea.Tick when nil); tests replace it.
	Tick func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
	// Shell is the program ctrl+b c runs (nil: $SHELL as an interactive
	// login shell).
	Shell []string
	// Send delivers messages from background goroutines (local terminal
	// output) to the running program: tea.Program.Send. Without it local
	// terminals only repaint on other events.
	Send func(tea.Msg)
	// OnPanic receives a panic raised in a local terminal's goroutine
	// (localterm.Options.OnPanic). Nil: the panic ends the process.
	OnPanic func(v any, stack []byte)
}

type mode int

const (
	modeNormal mode = iota
	modeInsert
)

type dragKind int

const (
	dragNone dragKind = iota
	dragColumn
	dragSplit
)

type pickerEntry struct {
	label   string
	content split.Content
}

type pickerState struct {
	open   bool
	filter string
	index  int
}

type themePickerState struct {
	open     bool
	index    int // into the filtered list (pickerThemes)
	original theme.Theme
	filter   string
	top      int // first body row shown when the list scrolls
}

type confirmState struct {
	text   string
	action tea.Cmd
	// apply, when set, runs on "yes" instead of action, so state changes
	// (and the commands they need) only happen once confirmed.
	apply func() tea.Cmd
	// yes labels the y key ("send" when empty).
	yes string
	// scroll is the first text line shown when the text does not fit.
	scroll int
	// quit marks the "quit anyway?" question: ctrl+c again quits.
	quit bool
}

// Model is the whole UI state.
type Model struct {
	opts  Options
	theme theme.Theme

	width, height int
	focus         layout.Pane
	cols          layout.Columns
	flags         layout.Flags

	// Orca data.
	bots       []orca.Bot
	botsLoaded bool
	needsYou   map[string]int
	chats      map[string][]orca.Chat
	trees      map[string][]orca.ChatTreeChat // bots.chatTree, for the GUI sidebar rule
	sideView   orca.BotSidebarView
	states     map[string]string
	convs      *lru[string, orca.Conversation]
	items      map[string]orca.ItemsResult
	work       map[string][]orca.Work
	terminals  []orca.Terminal
	screens    *lru[string, orca.Screen]
	// Terminal line mode: the line being typed, history, fast polling.
	termLine    map[string]string
	termHist    map[string]*termState
	fastTerm    map[string]time.Time
	fastTicking bool
	readings    []usage.Reading
	usageErr    error
	connErr     error
	inflight    map[string]bool
	botTicks    int

	// Sidebar.
	collapsed    map[string]bool
	showAllChats map[string]bool
	allChats     bool // list chats without a live session too (`c`)
	sideCursor   int
	sideScroll   int

	// Center.
	tree   *split.Tree
	scroll map[int]int // leaf id → lines scrolled up from the bottom

	// The frame View last drew and how many it drew (for tests). stale
	// says a message since then changed what the screen shows; keepFrame
	// is how a handler says the message it is handling changed nothing.
	frame       string
	frameAt     string // frameClock when frame was drawn
	framesDrawn int
	stale       bool
	keepFrame   bool

	// Home.
	homeCursor   int
	homeScroll   int
	doneExpanded bool

	// Input and overlays.
	mode        mode
	input       string
	prefix      bool
	help        bool
	picker      pickerState
	themePicker themePickerState
	modelPicker modelPickerState
	models      map[string][]orca.ModelInfo // model catalog per agent
	confirm     *confirmState
	status      string
	statusBad   bool
	statusAt    time.Time

	// Selection and copy mode (see selection.go, copy.go).
	panes      map[int]*paneView // per leaf, filled by each render
	sel        *selection
	selecting  bool // mouse button held since a press in a pane
	selMoved   bool
	clicks     clickState
	copyMode   copyModeState
	linkPicker linkPickerState

	// Item card, question scroll and flash, worker output, Home hover.
	card          *itemCard
	pending       *pendingItem
	pendingScroll map[int]int // leaf → message ordinal to bring on screen
	flash         *flashState
	workers       *lru[string, orca.WorkerOutput]
	homeView      homeViewState
	hoverHome     int
	prevHover     int

	// Mouse drag.
	drag        dragKind
	dragBorder  layout.Border
	dragDivider split.Divider

	md *markdown

	// Multi-line paste into a terminal, in flight (see paste.go).
	paste    *pasteState
	pasteSeq int

	// Local terminals (ctrl+b c), by id (see localterm.go).
	locals   map[string]*localTerm
	localSeq int
	registry *registry
	// mailOpen: agent mails whose details are expanded, by mailKey.
	mailOpen map[string]bool
}

// New builds a model. Call Init (via tea.Program) to start polling.
func New(opts Options) *Model {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Tick == nil {
		opts.Tick = tea.Tick
	}
	th, err := opts.Config.ResolveTheme()
	m := &Model{
		opts:          opts,
		theme:         th,
		focus:         layout.PaneCenter,
		cols:          layout.Columns{Sidebar: opts.State.SidebarWidth, Home: opts.State.HomeWidth},
		flags:         layout.Flags{SidebarCollapsed: opts.State.SidebarCollapsed},
		needsYou:      map[string]int{},
		chats:         map[string][]orca.Chat{},
		trees:         map[string][]orca.ChatTreeChat{},
		models:        map[string][]orca.ModelInfo{},
		states:        map[string]string{},
		items:         map[string]orca.ItemsResult{},
		work:          map[string][]orca.Work{},
		termLine:      map[string]string{},
		termHist:      map[string]*termState{},
		fastTerm:      map[string]time.Time{},
		inflight:      map[string]bool{},
		collapsed:     map[string]bool{},
		mailOpen:      map[string]bool{},
		showAllChats:  map[string]bool{},
		tree:          split.New(split.Content{}),
		scroll:        map[int]int{},
		panes:         map[int]*paneView{},
		pendingScroll: map[int]int{},
		hoverHome:     -1,
		prevHover:     -1,
		md:            newMarkdown(),
		locals:        map[string]*localTerm{},
		registry:      &registry{},
	}
	m.initCaches()
	for _, id := range opts.State.CollapsedBots {
		m.collapsed[id] = true
	}
	if err != nil {
		m.setStatus(err.Error(), true)
	} else if problems := theme.CheckCustom(opts.Config.Themes); len(problems) > 0 {
		// Reported once here, never per frame.
		msg := problems[0].Error()
		if len(problems) > 1 {
			msg += fmt.Sprintf(" (+%d more)", len(problems)-1)
		}
		m.setStatus(msg, true)
	}
	return m
}

// Init starts the first fetches and the poll timers.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		m.fetchBots(), m.fetchStates(), m.fetchUsage(),
		m.tick(tickChat), m.tick(tickPanes), m.tick(tickBots), m.tick(tickTerm), m.tick(tickUsage), m.tick(tickClock),
	)
}

func (m *Model) setStatus(s string, bad bool) {
	// Statuses quote errors, names and titles: clean them whatever their
	// source (the runtime's replies are cleaned already; this is the
	// second barrier).
	m.status, m.statusBad, m.statusAt = orca.CleanText(s), bad, m.opts.Now()
}

// Update handles every message, then stops local terminals that no leaf
// shows any more.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	same := m.bringsNothingNew(msg)
	m.keepFrame = false
	_, cmd := m.update(msg)
	m.reapLocals()
	if !m.keepFrame && !same {
		m.stale = true
	}
	return m, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	case tickMsg:
		return m, m.onTick(msg.kind)
	case botsMsg:
		delete(m.inflight, "bots")
		return m, m.onBots(msg)
	case statesMsg:
		delete(m.inflight, "states")
		if msg.err == nil {
			m.states = msg.states
		}
	case chatsMsg:
		delete(m.inflight, "chats:"+msg.botID)
		if msg.err == nil {
			m.chats[msg.botID] = msg.chats
			m.clampSidebarCursor()
			m.pruneConvs()
			return m, m.fillHome(msg.botID)
		}
	case modelsMsg:
		m.onModels(msg)
	case botSetMsg:
		return m, m.onBotSet(msg)
	case clearedMsg:
		return m, m.onCleared(msg)
	case chatTreeMsg:
		delete(m.inflight, "tree:"+msg.botID)
		if msg.err == nil {
			m.trees[msg.botID] = msg.tree
			m.clampSidebarCursor()
			m.pruneConvs()
		}
	case convMsg:
		delete(m.inflight, "conv:"+msg.id)
		if msg.err == nil {
			m.convs.Put(msg.id, msg.conv)
			if m.pending != nil && m.pending.chatID == msg.id {
				return m, m.resolvePending(msg.conv)
			}
		} else {
			m.setStatus("chat: "+shortErr(msg.err), true)
		}
	case itemsMsg:
		delete(m.inflight, "items:"+msg.botID)
		if msg.err == nil {
			m.items[msg.botID] = msg.res
		}
	case workMsg:
		delete(m.inflight, "work:"+msg.botID)
		if msg.err == nil {
			m.work[msg.botID] = msg.work
			m.pruneWorkers()
		}
	case terminalsMsg:
		delete(m.inflight, "terminals")
		if msg.err == nil {
			m.terminals = msg.terms
			m.pruneTerminals(true)
		}
	case screenMsg:
		delete(m.inflight, "screen:"+msg.handle)
		if msg.err == nil {
			m.screens.Put(msg.handle, msg.screen)
			m.pruneTerminals(false)
		}
	case usageMsg:
		delete(m.inflight, "usage")
		m.usageErr = msg.err
		if msg.err == nil {
			m.readings = msg.readings
		}
	case localStartedMsg:
		return m, m.onLocalStarted(msg)
	case localOutputMsg:
		return m, m.onLocalOutput(msg)
	case termSentMsg:
		return m, m.onTermSent(msg)
	case pasteChunkMsg:
		return m, m.onPasteChunk(msg)
	case copiedMsg:
		if msg.err != nil {
			m.setStatus("copy failed: "+shortErr(msg.err), true)
		} else {
			m.setStatus(fmt.Sprintf("copied %d chars", msg.n), false)
		}
	case itemDetailMsg:
		m.onItemDetail(msg)
	case flashEndMsg:
		if m.flash != nil && !m.opts.Now().Before(m.flash.until) {
			m.flash = nil
		}
	case workerMsg:
		delete(m.inflight, "worker:"+msg.dispatch)
		if msg.err == nil {
			m.workers.Put(msg.dispatch, msg.out)
		} else {
			m.setStatus("worker: "+shortErr(msg.err), true)
		}
	case openedMsg:
		if msg.err != nil {
			m.setStatus(shortErr(msg.err), true)
		}
	case clipPasteMsg:
		return m, m.onClipPaste(msg)
	case writeMsg:
		if msg.err != nil {
			m.setStatus("write failed: "+shortErr(msg.err), true)
			if msg.restore != "" && m.input == "" {
				m.input = msg.restore
			}
		} else {
			m.setStatus(msg.what, false)
			if id := m.focusedChatID(); id != "" {
				return m, m.fetchConv(id)
			}
		}
	}
	return m, nil
}

func shortErr(err error) string {
	s := orca.CleanText(err.Error())
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

func (m *Model) onBots(msg botsMsg) tea.Cmd {
	if msg.err != nil {
		m.connErr = msg.err
		return nil
	}
	m.connErr = nil
	m.bots = msg.res.Bots
	m.needsYou = msg.res.NeedsYou
	m.sideView = msg.res.SidebarView
	m.pruneBots()
	var cmds []tea.Cmd
	if !m.botsLoaded {
		m.botsLoaded = true
		for _, b := range m.bots {
			cmds = append(cmds, m.fetchChats(b.ID))
		}
	}
	// First data: show the first bot's Home in the (single, empty) center leaf.
	if len(m.bots) > 0 && len(m.tree.Leaves()) == 1 && m.tree.Focused().Content.Kind == split.KindEmpty {
		b := m.bots[0]
		m.tree.Focused().Content = split.Content{Kind: split.KindChat, ID: b.ChatSessionID, BotID: b.ID, Title: "Home"}
		m.selectChatRow(b.ID, b.ChatSessionID)
		cmds = append(cmds, m.fetchConv(b.ChatSessionID), m.fetchItems(b.ID), m.fetchWork(b.ID))
	}
	m.clampSidebarCursor()
	return tea.Batch(cmds...)
}

// fillHome gives the first Home its chat id once the bot's chats arrive,
// when bots.list had none: the CLI's `bot list` (the fallback) has no
// chatSessionId, so the Home opened empty.
func (m *Model) fillHome(botID string) tea.Cmd {
	leaf := m.tree.Focused()
	c := leaf.Content
	if c.Kind != split.KindChat || c.BotID != botID || c.ID != "" {
		return nil
	}
	id := m.homeChatID(botID)
	if id == "" {
		return nil
	}
	leaf.Content.ID = id
	m.selectChatRow(botID, id)
	return m.fetchConv(id)
}

// --- derived state --------------------------------------------------------

func (m *Model) bot(id string) *orca.Bot {
	for i := range m.bots {
		if m.bots[i].ID == id {
			return &m.bots[i]
		}
	}
	return nil
}

func (m *Model) focusedChatID() string {
	if c := m.tree.Focused().Content; c.Kind == split.KindChat {
		return c.ID
	}
	return ""
}

// homeBotID is the bot whose Home the right pane shows: the bot of the
// focused chat leaf, else the sidebar selection, else the first bot.
func (m *Model) homeBotID() string {
	if c := m.tree.Focused().Content; c.Kind == split.KindChat && c.BotID != "" {
		return c.BotID
	}
	rows := m.sidebarRows()
	if m.sideCursor < len(rows) {
		return rows[m.sideCursor].botID
	}
	if len(m.bots) > 0 {
		return m.bots[0].ID
	}
	return ""
}

// Bot state dots.
const (
	stateIdle = iota
	stateWorking
	stateNeedsYou
	statePaused
)

// botState: needs you wins over working because it asks for action; the
// badge shows the count either way.
func (m *Model) botState(b orca.Bot) int {
	if b.Paused {
		return statePaused
	}
	if m.needsYou[b.ID] > 0 {
		return stateNeedsYou
	}
	if m.states[b.ChatSessionID] == "working" {
		return stateWorking
	}
	for _, c := range m.chats[b.ID] {
		if m.states[c.ID] == "working" {
			return stateWorking
		}
	}
	return stateIdle
}

type sidebarRow struct {
	botID  string
	chatID string
	title  string
	head   bool
	last   bool
	more   bool // "+N more" row of a capped group
}

// maxChatsShown caps a bot's chat list when there is no chat tree (the
// agent.list fallback); a "+N more" row expands it. With a tree the GUI's
// own fold applies: "N older" holds the chats settled for over a day.
const maxChatsShown = 6

func (m *Model) sidebarRows() []sidebarRow {
	var rows []sidebarRow
	for _, b := range m.sidebarBots() {
		rows = append(rows, sidebarRow{botID: b.ID, head: true, title: b.Name})
		if m.collapsed[b.ID] {
			continue
		}
		chats, older := m.listedChats(b.ID)
		hidden := 0
		var moreTitle string
		switch {
		case m.showAllChats[b.ID]:
			chats = append(chats, older...)
		case len(older) > 0:
			moreTitle = fmt.Sprintf("%d older", len(older))
		case len(chats) > maxChatsShown && m.trees[b.ID] == nil:
			hidden = len(chats) - maxChatsShown
			chats = chats[:maxChatsShown]
			moreTitle = fmt.Sprintf("+%d more", hidden)
		}
		for i, c := range chats {
			rows = append(rows, sidebarRow{botID: b.ID, chatID: c.ID, title: c.Title, last: moreTitle == "" && i == len(chats)-1})
		}
		if moreTitle != "" {
			rows = append(rows, sidebarRow{botID: b.ID, title: moreTitle, more: true, last: true})
		}
	}
	return rows
}

// sidebarBots applies the GUI's Bot options (bots.list botSidebarView):
// hide paused / sleeping bots and the sort order. `c` shows every bot.
func (m *Model) sidebarBots() []orca.Bot {
	v := m.sideView
	out := make([]orca.Bot, 0, len(m.bots))
	for _, b := range m.bots {
		if !m.allChats {
			if v.HidePausedBots && b.Paused {
				continue
			}
			if tree, ok := m.trees[b.ID]; ok && v.HideSleepingBots && orca.BotAsleep(tree, m.needsYou[b.ID]) {
				continue
			}
		}
		out = append(out, b)
	}
	recent := func(b orca.Bot) int64 {
		var at int64
		for _, c := range m.trees[b.ID] {
			at = max(at, c.LastActiveAt)
		}
		if at == 0 {
			at = b.CreatedAt
		}
		return at
	}
	// smart: what needs you, unread, working, then the rest; newest first.
	rank := func(b orca.Bot) int {
		switch {
		case b.Paused:
			return 4
		case m.needsYou[b.ID] > 0:
			return 0
		}
		for _, c := range m.trees[b.ID] {
			if c.Unread {
				return 1
			}
		}
		if m.botState(b) == stateWorking {
			return 2
		}
		for _, c := range m.trees[b.ID] {
			if c.Going() {
				return 2
			}
		}
		return 3
	}
	switch v.SortBy {
	case "name":
		sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	case "recent":
		sort.SliceStable(out, func(i, j int) bool { return recent(out[i]) > recent(out[j]) })
	case "smart":
		sort.SliceStable(out, func(i, j int) bool {
			if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
				return ri < rj
			}
			return recent(out[i]) > recent(out[j])
		})
	}
	return out
}

// visibleChats is every chat the sidebar lists for a bot, folded ones too.
func (m *Model) visibleChats(botID string) []orca.Chat {
	recent, older := m.listedChats(botID)
	return append(recent, older...)
}

// listedChats is what the Orca GUI lists under a bot (see orca.ListedChats
// for the rule and its source): from bots.chatTree, split into recent chats
// and the ones folded as older. Without a tree (older host, CLI fallback)
// it is Home plus the chats agent.list reports as live. `c` shows them all.
func (m *Model) listedChats(botID string) (recent, older []orca.Chat) {
	all := m.chats[botID]
	if m.allChats {
		return all, nil
	}
	if tree, ok := m.trees[botID]; ok {
		r, o := orca.ListedChats(tree, m.opts.Now())
		return m.treeChats(botID, r), m.treeChats(botID, o)
	}
	out := make([]orca.Chat, 0, len(all))
	for _, c := range all {
		if _, live := m.states[c.ID]; live || c.Home {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *Model) treeChats(botID string, tree []orca.ChatTreeChat) []orca.Chat {
	out := make([]orca.Chat, 0, len(tree))
	for _, c := range tree {
		ch := orca.Chat{ID: c.ChatID, Title: c.Title, Home: c.Origin == "home"}
		switch {
		case ch.Home:
			ch.Title = "Home"
		case ch.Title == "":
			ch.Title = m.chatTitle(botID, c.ChatID)
		}
		out = append(out, ch)
	}
	return out
}

// selectChatRow moves the sidebar selection to a chat (or to its bot's row
// when the chat is not listed); rendering then scrolls it into view.
func (m *Model) selectChatRow(botID, chatID string) {
	head := -1
	for i, r := range m.sidebarRows() {
		if r.botID != botID {
			continue
		}
		if r.head {
			head = i
		}
		if r.chatID == chatID && !r.head {
			m.sideCursor = i
			return
		}
	}
	if head >= 0 {
		m.sideCursor = head
	}
}

func (m *Model) clampSidebarCursor() {
	n := len(m.sidebarRows())
	if m.sideCursor >= n {
		m.sideCursor = max(n-1, 0)
	}
}

// moveCursorToHead keeps the selection on the group's head after a collapse.
func (m *Model) moveCursorToHead(botID string) {
	for i, r := range m.sidebarRows() {
		if r.head && r.botID == botID {
			m.sideCursor = i
			return
		}
	}
	m.clampSidebarCursor()
}

func (m *Model) chatTitle(botID, chatID string) string {
	for _, c := range m.chats[botID] {
		if c.ID == chatID {
			return c.Title
		}
	}
	if b := m.bot(botID); b != nil && b.ChatSessionID == chatID {
		return "Home"
	}
	return ""
}

// --- geometry ------------------------------------------------------------

// columnsHeight is the height of the three columns (minus usage + status).
func (m *Model) columnsHeight() int { return max(m.height-2, 0) }

func (m *Model) geometry() layout.Geometry { return layout.Compute(m.width, m.cols, m.flags) }

func (m *Model) centerRect() split.Rect {
	g := m.geometry()
	return split.Rect{X: g.CenterX, Y: 0, W: g.CenterW, H: m.columnsHeight()}
}

func (m *Model) sidebarVisible() bool { return m.geometry().SideW > 0 }
func (m *Model) homeVisible() bool    { return m.geometry().HomeW > 0 }

// --- actions ---------------------------------------------------------------

func (m *Model) saveState() {
	if m.opts.StatePath == "" {
		return
	}
	st := config.State{
		SidebarWidth:     m.cols.Sidebar,
		HomeWidth:        m.cols.Home,
		SidebarCollapsed: m.flags.SidebarCollapsed,
	}
	for _, b := range m.bots {
		if m.collapsed[b.ID] {
			st.CollapsedBots = append(st.CollapsedBots, b.ID)
		}
	}
	if err := config.SaveState(m.opts.StatePath, st); err != nil {
		m.setStatus("save state: "+shortErr(err), true)
	}
}

// open shows content in the focused leaf and fetches what it needs. A leaf
// holding a running local terminal is split instead of replaced, so
// opening something never stops a shell.
func (m *Model) open(c split.Content) tea.Cmd {
	if lt := m.locals[m.tree.Focused().Content.ID]; lt != nil && !lt.exited &&
		m.tree.Focused().Content.Kind == split.KindLocal && c != m.tree.Focused().Content {
		m.tree.Split(split.SideBySide)
	}
	leaf := m.tree.Focused()
	leaf.Content = c
	m.scroll[leaf.ID] = 0
	switch c.Kind {
	case split.KindChat:
		m.homeCursor, m.homeScroll = 0, 0
		m.selectChatRow(c.BotID, c.ID)
		return tea.Batch(m.fetchConv(c.ID), m.fetchItems(c.BotID), m.fetchWork(c.BotID))
	case split.KindTerminal:
		return m.fetchScreen(c.ID)
	case split.KindWorker:
		return m.fetchWorker(c.ID)
	}
	return nil
}

func (m *Model) chatContent(botID, chatID string) split.Content {
	return split.Content{Kind: split.KindChat, ID: chatID, BotID: botID, Title: m.chatTitle(botID, chatID)}
}

func (m *Model) pickerEntries() []pickerEntry {
	var out []pickerEntry
	for _, b := range m.bots {
		for _, c := range m.chats[b.ID] {
			out = append(out, pickerEntry{label: b.Name + " · " + c.Title, content: m.chatContent(b.ID, c.ID)})
		}
	}
	for _, t := range m.terminals {
		label := "⌨ " + t.Title
		if t.WorktreePath != "" {
			label += " — " + t.WorktreePath
		}
		out = append(out, pickerEntry{label: label, content: split.Content{Kind: split.KindTerminal, ID: t.Handle, Title: t.Title}})
	}
	f := strings.ToLower(m.picker.filter)
	if f == "" {
		return out
	}
	var filtered []pickerEntry
	for _, e := range out {
		if strings.Contains(strings.ToLower(e.label), f) {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

func (m *Model) openPicker() tea.Cmd {
	m.picker = pickerState{open: true}
	return m.fetchTerminals()
}

func (m *Model) applyTheme(t theme.Theme) {
	m.theme = t
}

func (m *Model) themes() []theme.Theme { return theme.All(m.opts.Config.Themes) }

func (m *Model) saveTheme() {
	name := m.theme.Name
	m.opts.Config.Theme = name
	if m.opts.ConfigPath == "" {
		return
	}
	if err := config.SetTheme(m.opts.ConfigPath, name); err != nil {
		m.setStatus("save theme: "+shortErr(err), true)
		return
	}
	m.setStatus(fmt.Sprintf("theme %s saved", m.theme.Label()), false)
}
