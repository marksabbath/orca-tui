package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/orca"
)

func tab(b bool) *bool { return &b }

func chatTitles(m *Model, botID string) []string {
	var out []string
	for _, r := range m.sidebarRows() {
		if r.botID == botID && !r.head {
			out = append(out, r.title)
		}
	}
	return out
}

func TestSidebarListsWhatTheGUIListsFromTheChatTree(t *testing.T) {
	m, _ := newTestModel(t)
	now := m.opts.Now().UnixMilli()
	m = step(t, m, chatsMsg{botID: "mercury", chats: []orca.Chat{
		{ID: "c-mercury-home", Title: "Home", Home: true},
		{ID: "c-run", Title: "Run 29"},
		{ID: "c-auto", Title: "Digest run 30"},
		{ID: "c-side", Title: "Budget review"},
	}})
	m = step(t, m, chatTreeMsg{botID: "mercury", tree: []orca.ChatTreeChat{
		{ChatID: "c-mercury-home", Title: "Home Chat", Origin: "home", Live: "idle", Tab: tab(true)},
		{ChatID: "c-run", Title: "Run 29", Origin: "automation", Live: "idle", Tab: tab(false), LastActiveAt: now - 10},
		{ChatID: "c-auto", Title: "Digest run 30", Origin: "automation", Live: "idle", Tab: tab(false), LastActiveAt: now - 5},
		{ChatID: "c-side", Title: "Budget review", Origin: "side", Live: "idle", Tab: tab(true), LastActiveAt: now - 1},
	}})
	// agent.list still reports c-run as live (a pane with a done session); the GUI rule ignores that.
	if got := chatTitles(m, "mercury"); strings.Join(got, ",") != "Home,Budget review" {
		t.Fatalf("sidebar = %v", got)
	}
	m = step(t, m, runes("c"))
	if got := chatTitles(m, "mercury"); len(got) != 4 {
		t.Fatalf("c shows every chat: %v", got)
	}
}

func TestSidebarFoldsOlderChatsIntoTheMoreRow(t *testing.T) {
	m, _ := newTestModel(t)
	now := m.opts.Now().UnixMilli()
	day := int64(24 * time.Hour / time.Millisecond)
	m = step(t, m, chatTreeMsg{botID: "mercury", tree: []orca.ChatTreeChat{
		{ChatID: "c-mercury-home", Origin: "home", Live: "idle"},
		{ChatID: "a", Title: "fresh", Origin: "side", Live: "idle", Tab: tab(true), LastActiveAt: now - 1000},
		{ChatID: "b", Title: "old one", Origin: "side", Live: "idle", Tab: tab(true), LastActiveAt: now - 2*day},
		{ChatID: "c", Title: "old two", Origin: "side", Live: "idle", Tab: tab(true), LastActiveAt: now - 3*day},
	}})
	got := chatTitles(m, "mercury")
	if strings.Join(got, ",") != "Home,fresh,2 older" {
		t.Fatalf("sidebar = %v", got)
	}
	// Enter on the row shows them.
	for i, r := range m.sidebarRows() {
		if r.more && r.botID == "mercury" {
			m.sideCursor = i
		}
	}
	m.focus = 0 // sidebar
	m = step(t, m, keyEnter)
	if got := chatTitles(m, "mercury"); strings.Join(got, ",") != "Home,fresh,old one,old two" {
		t.Fatalf("expanded = %v", got)
	}
}

func TestSidebarHonorsBotSidebarView(t *testing.T) {
	m, _ := newTestModel(t)
	res := testBots()
	res.Bots[1].Paused = true // Mercury
	res.SidebarView = orca.BotSidebarView{SortBy: "name", HidePausedBots: true}
	m = step(t, m, botsMsg{res: res})
	var heads []string
	for _, r := range m.sidebarRows() {
		if r.head {
			heads = append(heads, r.title)
		}
	}
	if strings.Join(heads, ",") != "Andromeda,Pluto" {
		t.Fatalf("paused hidden, sorted by name: %v", heads)
	}
	m = step(t, m, runes("c"))
	heads = nil
	for _, r := range m.sidebarRows() {
		if r.head {
			heads = append(heads, r.title)
		}
	}
	if len(heads) != 3 {
		t.Fatalf("c shows every bot too: %v", heads)
	}
}

func TestSidebarHidesSleepingBotsAndSortsSmart(t *testing.T) {
	m, _ := newTestModel(t)
	res := testBots() // Andromeda has a Needs you
	res.SidebarView = orca.BotSidebarView{SortBy: "smart", HideSleepingBots: true}
	m = step(t, m, botsMsg{res: res})
	m = step(t, m, chatTreeMsg{botID: "pluto", tree: []orca.ChatTreeChat{{ChatID: "c-pluto-home", Origin: "home", Live: "replying"}}})
	m = step(t, m, chatTreeMsg{botID: "mercury", tree: []orca.ChatTreeChat{{ChatID: "c-mercury-home", Origin: "home", Live: "idle"}}})
	m = step(t, m, chatTreeMsg{botID: "andro", tree: []orca.ChatTreeChat{{ChatID: "c-andro-home", Origin: "home", Live: "idle"}}})
	var heads []string
	for _, r := range m.sidebarRows() {
		if r.head {
			heads = append(heads, r.title)
		}
	}
	if strings.Join(heads, ",") != "Andromeda,Pluto" {
		t.Fatalf("needs you first, working next, sleeping Mercury hidden: %v", heads)
	}
	if !strings.Contains(ansi.Strip(m.View()), "Andromeda") {
		t.Fatal("rendered")
	}
}
