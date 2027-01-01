package ui

import (
	"fmt"
	"testing"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/theme"
)

// A long session: hundreds of chats, terminals and workers opened and
// closed in one pane while another pane keeps showing the same chat.
func TestLongSessionKeepsEveryCacheBounded(t *testing.T) {
	m, _ := newTestModel(t)
	// Left pane: the Home chat, kept on screen the whole time.
	m.tree.Split(split.SideBySide)
	right := m.tree.Focused().ID

	for i := range 300 {
		m.tree.FocusID(right)
		switch i % 3 {
		case 0:
			id := fmt.Sprintf("c-long-%d", i)
			m.open(split.Content{Kind: split.KindChat, ID: id, BotID: "pluto"})
			m = step(t, m, convMsg{id: id, conv: orca.Conversation{Entries: []orca.Entry{{Kind: "message", Role: "assistant", Text: fmt.Sprintf("reply %d", i)}}}})
		case 1:
			h := fmt.Sprintf("term_%d", i)
			m.open(split.Content{Kind: split.KindTerminal, ID: h})
			m = step(t, m, screenMsg{handle: h, screen: orca.Screen{Handle: h, Lines: []string{"$ ls"}}})
			m.termLine[h] = "draft"
			m.term(h).history = []string{"ls"}
		case 2:
			d := fmt.Sprintf("ctx_%d", i)
			m.open(split.Content{Kind: split.KindWorker, ID: d})
			m = step(t, m, workerMsg{dispatch: d, out: orca.WorkerOutput{Dispatch: d, Source: "terminal", Lines: []string{"working"}}})
		}
		_ = m.View()
	}

	if n := m.convs.Len(); n > maxConvs {
		t.Fatalf("convs: %d entries, bound %d", n, maxConvs)
	}
	if n := m.screens.Len(); n > maxScreens {
		t.Fatalf("screens: %d entries, bound %d", n, maxScreens)
	}
	if n := m.workers.Len(); n > maxWorkers {
		t.Fatalf("workers: %d entries, bound %d", n, maxWorkers)
	}
	if n := m.md.cache.Len(); n > maxRenderCache {
		t.Fatalf("markdown cache: %d entries, bound %d", n, maxRenderCache)
	}
	// Terminal line state follows the screens it belongs to.
	if len(m.termLine) > maxScreens || len(m.termHist) > maxScreens {
		t.Fatalf("terminal line state: %d lines, %d histories", len(m.termLine), len(m.termHist))
	}
	// The chat on the left pane never left the screen: still cached.
	if _, ok := m.convs.Peek("c-pluto-home"); !ok {
		t.Fatal("the visible Home chat was evicted")
	}
	// Scroll offsets are kept only for leaves that still exist.
	if len(m.scroll) > len(m.tree.Leaves()) {
		t.Fatalf("scroll map has %d entries for %d leaves", len(m.scroll), len(m.tree.Leaves()))
	}
}

func TestVisiblePanesSurviveEvenPastTheBound(t *testing.T) {
	m, _ := newTestModel(t)
	// More terminal splits on screen than the screen cache holds.
	var handles []string
	for i := range maxScreens + 4 {
		m.tree.Split(split.Stacked)
		h := fmt.Sprintf("term_vis_%d", i)
		handles = append(handles, h)
		m.open(split.Content{Kind: split.KindTerminal, ID: h})
		m = step(t, m, screenMsg{handle: h, screen: orca.Screen{Handle: h, Lines: []string{"ok"}}})
	}
	for _, h := range handles {
		if _, ok := m.screens.Peek(h); !ok {
			t.Fatalf("visible terminal %s evicted", h)
		}
	}
}

func TestTerminalsGoneFromTheListAreDropped(t *testing.T) {
	m, _ := newTestModel(t)
	m.tree.Split(split.SideBySide)
	m.open(split.Content{Kind: split.KindTerminal, ID: "term_shown"})
	for _, h := range []string{"term_shown", "term_gone", "term_kept"} {
		m = step(t, m, screenMsg{handle: h, screen: orca.Screen{Handle: h, Lines: []string{"x"}}})
		m.termLine[h] = "draft"
		m.term(h)
	}
	// terminal.list no longer has term_gone; term_shown is gone too but on screen.
	m = step(t, m, terminalsMsg{terms: []orca.Terminal{{Handle: "term_kept"}}})
	if _, ok := m.screens.Peek("term_gone"); ok {
		t.Fatal("a closed terminal's screen is still cached")
	}
	if _, ok := m.termHist["term_gone"]; ok {
		t.Fatal("a closed terminal's history is still kept")
	}
	if _, ok := m.screens.Peek("term_shown"); !ok {
		t.Fatal("the terminal on screen must stay")
	}
	if _, ok := m.screens.Peek("term_kept"); !ok {
		t.Fatal("a listed terminal must stay")
	}
}

func TestChatsGoneFromEveryListAreDropped(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, convMsg{id: "c-run", conv: orca.Conversation{}})
	m = step(t, m, convMsg{id: "c-closed", conv: orca.Conversation{}})
	// bots.chats for mercury now lists Home only: c-run and c-closed are gone.
	m = step(t, m, chatsMsg{botID: "mercury", chats: []orca.Chat{{ID: "c-mercury-home", Home: true}}})
	if _, ok := m.convs.Peek("c-closed"); ok {
		t.Fatal("a chat no list knows is still cached")
	}
	if _, ok := m.convs.Peek("c-run"); ok {
		t.Fatal("a chat dropped from its bot's list is still cached")
	}
	if _, ok := m.convs.Peek("c-pluto-home"); !ok {
		t.Fatal("the visible chat must stay")
	}
}

func TestMarkdownCacheEvictsOldestNotEverything(t *testing.T) {
	md := newMarkdown()
	th, _ := theme.Resolve("amber", nil)
	md.Render(th, 40, "first message")
	for i := range maxRenderCache + 50 {
		md.Render(th, 40, fmt.Sprintf("message %d", i))
		md.Render(th, 40, "first message") // used every time: never the oldest
	}
	if n := md.cache.Len(); n > maxRenderCache {
		t.Fatalf("cache %d > %d", n, maxRenderCache)
	}
	if n := md.cache.Len(); n < maxRenderCache {
		t.Fatalf("cache dropped more than needed: %d", n)
	}
	key := renderKey(th, 40, "first message")
	if _, ok := md.cache.Peek(key); !ok {
		t.Fatal("a message rendered every frame was evicted")
	}
	// Renderers (one per theme and width) are bounded too: resizing a
	// column through many widths must not keep a renderer for each.
	for w := 20; w < 120; w++ {
		md.Render(th, w, "x")
	}
	if n := md.renderers.Len(); n > maxRenderers {
		t.Fatalf("renderers %d > %d", n, maxRenderers)
	}
}
