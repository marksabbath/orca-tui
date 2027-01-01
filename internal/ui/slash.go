package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/split"
)

// Orca's chat commands. `orca agent send` passes a line starting with / to
// the chat, except /clear, which it refuses ("can't run /clear on a chat"):
// the TUI clears the chat the way the app's composer does (orca.ClearChat),
// in any chat and without asking. /compact goes through (Orca compacts the
// chat), /model and the rest reach the agent, which answers. /reset and
// /new reach the agent too, which ignores them without a word, so they are
// not sent.

// clearedMsg reports /clear in chatID.
type clearedMsg struct {
	chatID string
	err    error
}

// chatCommand handles a line typed into chatID that is one of the chat
// commands above. It reports false for a line that goes out as a message.
func (m *Model) chatCommand(chatID, text string) (tea.Cmd, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil, false
	}
	switch name := strings.ToLower(fields[0]); name {
	case "/clear":
		if len(fields) > 1 {
			m.setStatus("/clear takes no text · nothing sent", true)
			return nil, true
		}
		m.setStatus("clearing…", false)
		return m.clearChat(chatID), true
	case "/reset", "/new":
		m.setStatus(name+" is ignored by the agent; /clear clears this chat · nothing sent", true)
		return nil, true
	}
	return nil, false
}

func (m *Model) clearChat(chatID string) tea.Cmd {
	w := m.opts.Writer
	return func() tea.Msg {
		c, cancel := writeCtx()
		defer cancel()
		return clearedMsg{chatID: chatID, err: w.ClearChat(c, chatID)}
	}
}

// onCleared shows the emptied chat, or says why it was not cleared and
// gives the line back.
func (m *Model) onCleared(msg clearedMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus("/clear: "+shortErr(msg.err), true)
		if m.input == "" && m.focusedChatID() == msg.chatID {
			m.input = "/clear"
		}
		return nil
	}
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == split.KindChat && l.Content.ID == msg.chatID {
			m.scroll[l.ID] = 0
		}
	}
	m.setStatus("context cleared: the agent forgot this chat · Orca's app keeps the earlier messages", false)
	return m.fetchConv(msg.chatID)
}
