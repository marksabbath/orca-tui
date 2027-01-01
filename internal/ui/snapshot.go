package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/split"
)

// Snapshot renders one frame with data loaded synchronously, for
// `orca-tui --screen`. botName (case-insensitive, optional) picks the bot
// whose Home chat is shown; terminal (a handle, optional) is shown in a
// side-by-side split next to it, as ctrl+b % would. It only reads.
func Snapshot(opts Options, width, height int, botName, terminal string) string {
	m := New(opts)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	run(m, m.fetchBots())
	run(m, m.fetchStates())
	run(m, m.fetchUsage())
	for _, b := range m.bots {
		run(m, m.fetchChats(b.ID))
	}
	if botName != "" {
		for _, b := range m.bots {
			if strings.EqualFold(b.Name, botName) {
				run(m, m.open(split.Content{Kind: split.KindChat, ID: m.homeChatID(b.ID), BotID: b.ID, Title: "Home"}))
			}
		}
	}
	if terminal != "" {
		run(m, m.fetchTerminals())
		title := terminal
		for _, t := range m.terminals {
			if t.Handle == terminal && t.Title != "" {
				title = t.Title
			}
		}
		m.tree.Split(split.SideBySide)
		run(m, m.open(split.Content{Kind: split.KindTerminal, ID: terminal, Title: title}))
	}
	return m.View()
}

// run executes a command synchronously, feeds its message back into the
// model and follows any commands that produces. Snapshot never calls Init,
// so no tick (which would block) is ever in the chain.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			run(m, c)
		}
		return
	}
	if msg == nil {
		return
	}
	_, next := m.Update(msg)
	run(m, next)
}
