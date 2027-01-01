package ui

import (
	"reflect"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/split"
)

// Bubble Tea draws a frame after every message. Most messages are polls
// that bring the same data back (the focused chat every 400 ms), or keys
// typed into a local shell, which show nothing until the shell answers:
// drawing a whole frame for each kept a busy machine repainting the same
// screen, and the keyboard waited behind it. Those messages keep the frame
// View drew last, unless time alone has changed what it shows.

// View draws the screen, or returns the last frame when no message since
// changed anything and the clock has not moved on.
func (m *Model) View() string {
	clock := m.frameClock()
	if !m.stale && m.frame != "" && clock == m.frameAt {
		return m.frame
	}
	m.frame, m.frameAt, m.stale = m.draw(), clock, false
	return m.frame
}

// frameClock is what moves the screen with time alone: the clock, "Nm ago"
// labels and a status that goes away after a few seconds (all to the
// second), and the spinner while a model list loads.
func (m *Model) frameClock() string {
	s := strconv.FormatInt(m.opts.Now().Unix(), 10)
	if m.modelPicker.open {
		s += m.spinner()
	}
	return s
}

// bringsNothingNew reports whether msg, a poll result or a poll tick,
// leaves the screen as it is: the same data as last time and no error to
// show. It runs before the message is applied.
func (m *Model) bringsNothingNew(msg tea.Msg) bool {
	focused := m.tree.Focused().Content
	switch msg := msg.(type) {
	case tickMsg:
		// A poll tick only starts fetches; the clock's own tick redraws.
		return msg.kind != tickClock
	case botsMsg:
		// The first bots fill an empty center with the first bot's Home.
		fills := len(msg.res.Bots) > 0 && len(m.tree.Leaves()) == 1 && focused.Kind == split.KindEmpty
		return msg.err == nil && m.connErr == nil && m.botsLoaded && !fills &&
			reflect.DeepEqual(m.bots, msg.res.Bots) &&
			reflect.DeepEqual(m.needsYou, msg.res.NeedsYou) &&
			reflect.DeepEqual(m.sideView, msg.res.SidebarView)
	case statesMsg:
		return msg.err != nil || reflect.DeepEqual(m.states, msg.states)
	case chatsMsg:
		// A Home opened without its chat id takes it from the bot's chats.
		fills := focused.Kind == split.KindChat && focused.BotID == msg.botID && focused.ID == ""
		old, ok := m.chats[msg.botID]
		return msg.err != nil || ok && !fills && reflect.DeepEqual(old, msg.chats)
	case chatTreeMsg:
		old, ok := m.trees[msg.botID]
		return msg.err != nil || ok && reflect.DeepEqual(old, msg.tree)
	case convMsg:
		if msg.err != nil || m.pending != nil && m.pending.chatID == msg.id {
			return false
		}
		old, ok := m.convs.Peek(msg.id)
		return ok && reflect.DeepEqual(old, msg.conv)
	case itemsMsg:
		old, ok := m.items[msg.botID]
		return msg.err != nil || ok && reflect.DeepEqual(old, msg.res)
	case workMsg:
		old, ok := m.work[msg.botID]
		return msg.err != nil || ok && reflect.DeepEqual(old, msg.work)
	case terminalsMsg:
		return msg.err != nil || reflect.DeepEqual(m.terminals, msg.terms)
	case screenMsg:
		if msg.err != nil {
			return true
		}
		old, ok := m.screens.Peek(msg.handle)
		return ok && reflect.DeepEqual(old, msg.screen)
	case usageMsg:
		sameErr := (m.usageErr == nil) == (msg.err == nil) &&
			(msg.err == nil || m.usageErr.Error() == msg.err.Error())
		return sameErr && (msg.err != nil || reflect.DeepEqual(m.readings, msg.readings))
	}
	return false
}
