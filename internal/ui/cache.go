package ui

import (
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// Cache bounds for a TUI left running for days. What a visible pane shows
// is never evicted (see lru.pinned); the rest goes least recently used
// first, and entries for chats, terminals and workers that no longer exist
// are dropped as soon as a fresh list says so.
const (
	maxConvs   = 32 // agent.read results
	maxScreens = 16 // terminal.read screens (and each terminal's line state)
	maxWorkers = 16 // orchestration.workerRead outputs
)

func (m *Model) initCaches() {
	m.convs = newLRU[string, orca.Conversation](maxConvs)
	m.convs.pinned = func(id string) bool { return m.onScreen(split.KindChat, id) }
	m.screens = newLRU[string, orca.Screen](maxScreens)
	m.screens.pinned = func(h string) bool { return m.onScreen(split.KindTerminal, h) }
	m.workers = newLRU[string, orca.WorkerOutput](maxWorkers)
	m.workers.pinned = func(id string) bool { return m.onScreen(split.KindWorker, id) }
}

// onScreen reports whether a center leaf shows this content.
func (m *Model) onScreen(k split.Kind, id string) bool {
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == k && l.Content.ID == id {
			return true
		}
	}
	return false
}

// pruneConvs drops conversations of chats no list knows any more (closed,
// deleted) that are not on screen.
func (m *Model) pruneConvs() {
	known := map[string]bool{}
	for _, b := range m.bots {
		known[b.ChatSessionID] = true
	}
	for _, chats := range m.chats {
		for _, c := range chats {
			known[c.ID] = true
		}
	}
	for _, tree := range m.trees {
		for _, c := range tree {
			known[c.ChatID] = true
		}
	}
	m.convs.DeleteFunc(func(id string, _ orca.Conversation) bool {
		return !known[id] && !m.onScreen(split.KindChat, id)
	})
}

// pruneTerminals keeps terminal state only for terminals still around: on
// screen, in the screen cache, and (when listed is set, after a fresh
// terminal.list) still listed by Orca.
func (m *Model) pruneTerminals(listed bool) {
	if listed {
		alive := map[string]bool{}
		for _, t := range m.terminals {
			alive[t.Handle] = true
		}
		m.screens.DeleteFunc(func(h string, _ orca.Screen) bool {
			return !alive[h] && !m.onScreen(split.KindTerminal, h)
		})
	}
	keep := func(h string) bool {
		_, cached := m.screens.Peek(h)
		return cached || m.onScreen(split.KindTerminal, h)
	}
	for h := range m.termLine {
		if !keep(h) {
			delete(m.termLine, h)
		}
	}
	for h := range m.termHist {
		if !keep(h) {
			delete(m.termHist, h)
		}
	}
	for h := range m.fastTerm {
		if !keep(h) {
			delete(m.fastTerm, h)
		}
	}
}

// pruneWorkers drops outputs of workers no longer listed and not on screen.
func (m *Model) pruneWorkers() {
	live := map[string]bool{}
	for _, ws := range m.work {
		for _, w := range ws {
			live[w.DispatchID] = true
			live[w.ID] = true
		}
	}
	m.workers.DeleteFunc(func(id string, _ orca.WorkerOutput) bool {
		return !live[id] && !m.onScreen(split.KindWorker, id)
	})
}

// pruneBots forgets per-bot data of bots that bots.list no longer returns.
func (m *Model) pruneBots() {
	ids := map[string]bool{}
	for _, b := range m.bots {
		ids[b.ID] = true
	}
	for id := range m.chats {
		if !ids[id] {
			delete(m.chats, id)
		}
	}
	for id := range m.trees {
		if !ids[id] {
			delete(m.trees, id)
		}
	}
	for id := range m.items {
		if !ids[id] {
			delete(m.items, id)
		}
	}
	for id := range m.work {
		if !ids[id] {
			delete(m.work, id)
		}
	}
}

// pruneLeafState drops per-leaf state of leaves that were closed.
func (m *Model) pruneLeafState() {
	ids := map[int]bool{}
	for _, l := range m.tree.Leaves() {
		ids[l.ID] = true
	}
	for id := range m.scroll {
		if !ids[id] {
			delete(m.scroll, id)
		}
	}
	for id := range m.pendingScroll {
		if !ids[id] {
			delete(m.pendingScroll, id)
		}
	}
}
