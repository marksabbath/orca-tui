package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
)

func testModels() []orca.ModelInfo {
	return []orca.ModelInfo{
		{ID: "claude-opus-5-5", Label: "Opus 5.5", IsDefault: true, DefaultEffort: "high",
			Efforts: []orca.Effort{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}},
		{ID: "claude-haiku-4-5", Label: "Haiku 4.5"},
	}
}

// modelsReader counts catalog reads and can fail them.
type modelsReader struct {
	fakeReader
	calls *int
	err   error
}

func (r modelsReader) AgentModels(ctx context.Context, agent string) ([]orca.ModelInfo, error) {
	*r.calls++
	if r.err != nil {
		return nil, r.err
	}
	return r.fakeReader.AgentModels(ctx, agent)
}

func withModels(t *testing.T, err error) (*Model, *fakeWriter, *int) {
	m, w := newTestModel(t)
	n := 0
	m.opts.Reader = modelsReader{calls: &n, err: err}
	return m, w, &n
}

func overlayText(m *Model) string { return ansi.Strip(strings.Join(m.modelPickerBody(), "\n")) }

func TestModelPickerOpensForTheFocusedChatsBotAndCachesTheCatalog(t *testing.T) {
	m, _, n := withModels(t, nil)
	m = step(t, m, ctrlB)
	m, cmd := stepCmd(t, m, runes("m"))
	if !m.modelPicker.open || m.modelPicker.botID != "pluto" || m.modelPicker.agent != "claude" {
		t.Fatalf("picker = %+v", m.modelPicker)
	}
	if body := overlayText(m); !strings.Contains(body, "loading claude models") {
		t.Fatalf("spinner while the catalog loads:\n%s", body)
	}
	m = runCmd(t, m, cmd)
	body := overlayText(m)
	if !strings.Contains(body, "Opus 5.5") || !strings.Contains(body, "claude-haiku-4-5") || !strings.Contains(body, "default") {
		t.Fatalf("catalog:\n%s", body)
	}
	if !strings.Contains(body, "whole bot") {
		t.Fatalf("says the choice applies to the whole bot:\n%s", body)
	}
	m = step(t, m, keyEsc)
	if m.modelPicker.open {
		t.Fatal("esc closes")
	}
	// `m` in NORMAL with the chat focused reopens it, from the cache.
	m, cmd = stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	if !m.modelPicker.open || *n != 1 || !strings.Contains(overlayText(m), "Opus 5.5") {
		t.Fatalf("open %v, catalog reads %d", m.modelPicker.open, *n)
	}
}

func TestModelKeyOnlyWhenAChatIsFocused(t *testing.T) {
	m, _, _ := withModels(t, nil)
	m.focus = layout.PaneSidebar
	m = step(t, m, runes("m"))
	if m.modelPicker.open {
		t.Fatal("m in the sidebar does nothing")
	}
}

func TestModelPickerSetsModelAndEffortAfterConfirm(t *testing.T) {
	m, w, _ := withModels(t, nil)
	m, cmd := stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	m = step(t, m, keyEnter) // Opus 5.5 → effort step
	if m.modelPicker.stage != stageEffort || !strings.Contains(overlayText(m), "High") {
		t.Fatalf("effort step:\n%s", overlayText(m))
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown}) // keep current, Low, High
	m = step(t, m, keyEnter)
	if m.confirm == nil || !strings.Contains(m.confirm.text, "claude-opus-5-5") || !strings.Contains(m.confirm.text, "whole bot") {
		t.Fatalf("confirm = %+v", m.confirm)
	}
	if len(w.botSet) != 0 {
		t.Fatal("nothing is written before y")
	}
	m = step(t, m, runes("n"))
	if len(w.botSet) != 0 || m.confirm != nil {
		t.Fatal("n cancels")
	}

	m, cmd = stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	m = step(t, m, keyEnter)
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, keyEnter)
	m, cmd = stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	if len(w.botSet) != 1 || w.botSet[0] != "Pluto|claude-opus-5-5|high" {
		t.Fatalf("bot set = %v", w.botSet)
	}
	if m.status != "Pluto → claude-opus-5-5 (high) · applies on next turn" || m.statusBad {
		t.Fatalf("status = %q", m.status)
	}
	if b := m.bot("pluto"); b.Launch.Model != "claude-opus-5-5" || b.Launch.Options.Effort != "high" {
		t.Fatalf("launch = %+v", b.Launch)
	}
	if !strings.Contains(ansi.Strip(m.View()), "claude-opus-5-5 (high)") {
		t.Fatal("the chat header shows the new model")
	}
}

func TestModelWithoutEffortsSkipsTheEffortStep(t *testing.T) {
	m, w, _ := withModels(t, nil)
	m, cmd := stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown}) // Haiku 4.5
	m = step(t, m, keyEnter)
	if m.confirm == nil {
		t.Fatal("straight to confirm")
	}
	m, cmd = stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	if len(w.botSet) != 1 || w.botSet[0] != "Pluto|claude-haiku-4-5|" {
		t.Fatalf("bot set = %v", w.botSet)
	}
	if m.status != "Pluto → claude-haiku-4-5 · applies on next turn" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestModelPickerErrors(t *testing.T) {
	m, _, _ := withModels(t, errors.New("claude: The provider account is signed out."))
	m, cmd := stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	if !m.statusBad || !strings.Contains(overlayText(m), "signed out") {
		t.Fatalf("catalog error: %q\n%s", m.status, overlayText(m))
	}
	m = step(t, m, keyEnter) // nothing to pick
	if m.confirm != nil {
		t.Fatal("no confirm without a model")
	}

	m, w, _ := withModels(t, nil)
	w.botSetErr = errors.New("Invalid launch choice")
	m, cmd = stepCmd(t, m, runes("m"))
	m = runCmd(t, m, cmd)
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = step(t, m, keyEnter)
	m, cmd = stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	if !m.statusBad || !strings.Contains(m.status, "Invalid launch choice") || m.bot("pluto").Launch.Model != "" {
		t.Fatalf("bot set error: %q", m.status)
	}

	// A bot without an agent cannot list models.
	m, _, _ = withModels(t, nil)
	m.bots[0].Agent = ""
	m = step(t, m, runes("m"))
	if m.modelPicker.open || !m.statusBad {
		t.Fatalf("no agent: open=%v status=%q", m.modelPicker.open, m.status)
	}
}
