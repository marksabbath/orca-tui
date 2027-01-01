package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/usage"
)

const requestTimeout = 4 * time.Second

// writeTimeout is deliberately long. A write that outlives its context is
// reported as failed and its text put back in the input, so a tight limit
// would invite sending the same message or command twice.
const writeTimeout = 20 * time.Second

// fallbackSlowdown stretches the poll intervals while reads go through the
// CLI: each read is then a process (~250 ms) instead of a 5 ms socket call.
const fallbackSlowdown = 4

// Data messages: each fetch command returns exactly one.
type (
	botsMsg struct {
		res orca.BotsResult
		err error
	}
	chatsMsg struct {
		botID string
		chats []orca.Chat
		err   error
	}
	statesMsg struct {
		states map[string]string
		err    error
	}
	convMsg struct {
		id   string
		conv orca.Conversation
		err  error
	}
	itemsMsg struct {
		botID string
		res   orca.ItemsResult
		err   error
	}
	workMsg struct {
		botID string
		work  []orca.Work
		err   error
	}
	terminalsMsg struct {
		terms []orca.Terminal
		err   error
	}
	screenMsg struct {
		handle string
		screen orca.Screen
		err    error
	}
	usageMsg struct {
		readings []usage.Reading
		err      error
	}
	writeMsg struct {
		what string
		err  error
		// restore is put back into the input line when a send fails.
		restore string
	}
	tickMsg struct{ kind tickKind }
)

type tickKind int

const (
	tickChat tickKind = iota
	tickPanes
	tickBots
	tickTerm
	tickTermFast
	tickUsage
	tickClock
)

func (m *Model) interval(k tickKind) time.Duration {
	d := m.baseInterval(k)
	if k != tickClock && k != tickUsage && m.opts.Fallback != nil && m.opts.Fallback() {
		d *= fallbackSlowdown
	}
	return d
}

func (m *Model) baseInterval(k tickKind) time.Duration {
	p := m.opts.Config.Poll
	switch k {
	case tickChat:
		return p.Chat()
	case tickPanes:
		return p.Panes()
	case tickBots:
		return p.Bots()
	case tickTerm:
		return p.Terminal()
	case tickTermFast:
		return fastTermInterval
	case tickUsage:
		return p.Usage()
	default:
		return 15 * time.Second
	}
}

func (m *Model) tick(k tickKind) tea.Cmd {
	return m.opts.Tick(m.interval(k), func(time.Time) tea.Msg { return tickMsg{kind: k} })
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), requestTimeout)
}

func writeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), writeTimeout)
}

// guard drops a fetch whose previous run has not answered yet.
func (m *Model) guard(key string, cmd tea.Cmd) tea.Cmd {
	if m.inflight[key] {
		return nil
	}
	m.inflight[key] = true
	return cmd
}

func (m *Model) fetchBots() tea.Cmd {
	r := m.opts.Reader
	return m.guard("bots", func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		res, err := r.Bots(c)
		return botsMsg{res: res, err: err}
	})
}

func (m *Model) fetchStates() tea.Cmd {
	r := m.opts.Reader
	return m.guard("states", func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		st, err := r.AgentStates(c)
		return statesMsg{states: st, err: err}
	})
}

func (m *Model) fetchChats(botID string) tea.Cmd {
	r := m.opts.Reader
	return tea.Batch(m.guard("chats:"+botID, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		chats, err := r.Chats(c, botID)
		return chatsMsg{botID: botID, chats: chats, err: err}
	}), m.fetchChatTree(botID))
}

type chatTreeMsg struct {
	botID string
	tree  []orca.ChatTreeChat
	err   error
}

// fetchChatTree reads bots.chatTree, the source the GUI sidebar lists from.
func (m *Model) fetchChatTree(botID string) tea.Cmd {
	r := m.opts.Reader
	return m.guard("tree:"+botID, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		tree, err := r.ChatTree(c, botID)
		return chatTreeMsg{botID: botID, tree: tree, err: err}
	})
}

// convLimit is how many entries agent.read returns per chat.
const convLimit = 60

func (m *Model) fetchConv(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	r := m.opts.Reader
	return m.guard("conv:"+id, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		conv, err := r.AgentRead(c, id, convLimit)
		return convMsg{id: id, conv: conv, err: err}
	})
}

func (m *Model) fetchItems(botID string) tea.Cmd {
	if botID == "" {
		return nil
	}
	r := m.opts.Reader
	return m.guard("items:"+botID, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		res, err := r.Items(c, botID)
		return itemsMsg{botID: botID, res: res, err: err}
	})
}

func (m *Model) fetchWork(botID string) tea.Cmd {
	if botID == "" {
		return nil
	}
	r := m.opts.Reader
	return m.guard("work:"+botID, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		w, err := r.Work(c, botID)
		return workMsg{botID: botID, work: w, err: err}
	})
}

func (m *Model) fetchTerminals() tea.Cmd {
	r := m.opts.Reader
	return m.guard("terminals", func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		t, err := r.Terminals(c)
		return terminalsMsg{terms: t, err: err}
	})
}

func (m *Model) fetchScreen(handle string) tea.Cmd {
	r := m.opts.Reader
	return m.guard("screen:"+handle, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		s, err := r.TerminalScreen(c, handle)
		return screenMsg{handle: handle, screen: s, err: err}
	})
}

func (m *Model) fetchUsage() tea.Cmd {
	path := m.opts.UsagePath
	if path == "" {
		return nil
	}
	return m.guard("usage", func() tea.Msg {
		rs, err := usage.Load(path)
		return usageMsg{readings: rs, err: err}
	})
}

// visibleChatLeaves returns chat ids shown in the center, focused first.
func (m *Model) visibleChatLeaves() (focused string, others []string) {
	f := m.tree.Focused()
	if f.Content.Kind == split.KindChat {
		focused = f.Content.ID
	}
	seen := map[string]bool{focused: true}
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == split.KindChat && !seen[l.Content.ID] {
			seen[l.Content.ID] = true
			others = append(others, l.Content.ID)
		}
	}
	return focused, others
}

// onTick fans out the fetches due for a tick kind and re-arms it. Only what
// is visible is polled.
func (m *Model) onTick(k tickKind) tea.Cmd {
	if k == tickTermFast {
		return m.onFastTermTick()
	}
	cmds := []tea.Cmd{m.tick(k)}
	switch k {
	case tickChat:
		focused, _ := m.visibleChatLeaves()
		cmds = append(cmds, m.fetchConv(focused))
	case tickPanes:
		_, others := m.visibleChatLeaves()
		for _, id := range others {
			cmds = append(cmds, m.fetchConv(id))
		}
	case tickBots:
		m.botTicks++
		cmds = append(cmds, m.fetchBots(), m.fetchStates())
		if m.sidebarVisible() && !m.flags.SidebarCollapsed {
			for _, b := range m.bots {
				// Collapsed groups only show a count: refresh them less often.
				if !m.collapsed[b.ID] || m.botTicks%4 == 0 {
					cmds = append(cmds, m.fetchChats(b.ID))
				}
			}
		}
		if m.homeVisible() {
			id := m.homeBotID()
			cmds = append(cmds, m.fetchItems(id), m.fetchWork(id))
		}
	case tickTerm:
		for _, l := range m.tree.Leaves() {
			switch l.Content.Kind {
			case split.KindTerminal:
				cmds = append(cmds, m.fetchScreen(l.Content.ID))
			case split.KindWorker:
				cmds = append(cmds, m.fetchWorker(l.Content.ID))
			}
		}
	case tickUsage:
		cmds = append(cmds, m.fetchUsage())
	}
	return tea.Batch(cmds...)
}

func (m *Model) sendMessage(chatID, text string) tea.Cmd {
	w := m.opts.Writer
	return func() tea.Msg {
		c, cancel := writeCtx()
		defer cancel()
		err := w.SendMessage(c, chatID, text)
		return writeMsg{what: "message sent", err: err, restore: text}
	}
}

func (m *Model) answerItem(item orca.Item, decision int, label string) tea.Cmd {
	w := m.opts.Writer
	return func() tea.Msg {
		c, cancel := writeCtx()
		defer cancel()
		err := w.AnswerItem(c, item, decision, label)
		return writeMsg{what: "answer sent", err: err}
	}
}
