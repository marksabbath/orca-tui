package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/split"
)

// The CLI's `bot list` has no chatSessionId (make e2e-real): in CLI
// fallback the first Home opens without an id, and must take the chat
// marked Home once the bot's chats arrive, instead of loading forever.
func TestHomeWithoutASessionIDOpensWhenTheChatsArrive(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{
		Reader: fakeReader{}, Writer: &fakeWriter{}, Config: config.Config{Theme: "amber"},
		ConfigPath: filepath.Join(dir, "config.toml"), StatePath: filepath.Join(dir, "state.json"),
		Now: testClock,
	})
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 45})
	bots := testBots()
	for i := range bots.Bots {
		bots.Bots[i].ChatSessionID = ""
	}
	bots.NeedsYou = nil
	m = step(t, m, botsMsg{res: bots})
	if c := m.tree.Focused().Content; c.Kind != split.KindChat || c.BotID != "pluto" || c.ID != "" {
		t.Fatalf("test setup: the first Home opens without an id, got %+v", c)
	}
	m, cmd := stepCmd(t, m, chatsMsg{botID: "mercury", chats: testChats()["mercury"]})
	if m.tree.Focused().Content.ID != "" || cmd != nil {
		t.Fatal("another bot's chats leave the open Home alone")
	}
	m, cmd = stepCmd(t, m, chatsMsg{botID: "pluto", chats: testChats()["pluto"]})
	if c := m.tree.Focused().Content; c.ID != "c-pluto-home" {
		t.Fatalf("the Home takes the chat marked Home: %+v", c)
	}
	m = runCmd(t, m, cmd)
	if v := screenText(m); !strings.Contains(v, "Can you plan a trip?") {
		t.Fatalf("the Home conversation is shown:\n%s", v)
	}
}
