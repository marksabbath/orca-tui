package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/theme"
)

func screenText(m *Model) string { return ansi.Strip(m.View()) }

func TestThemePickerScrollsWithTheSelection(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, tea.WindowSizeMsg{Width: 120, Height: 20})
	m = step(t, m, runes("t"))
	all := m.themes()
	if len(all) < 20 {
		t.Fatalf("expected the extra themes, got %d", len(all))
	}
	for i := 1; i < len(all); i++ {
		m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
		label := all[i].Label()
		if m.theme.Name != all[i].Name {
			t.Fatalf("step %d previews %s, want %s", i, m.theme.Name, all[i].Name)
		}
		if !strings.Contains(screenText(m), "▸ "+label) {
			t.Fatalf("selected %q is off screen at step %d:\n%s", label, i, screenText(m))
		}
	}
	// Wraps to the top, and the first group header comes back into view.
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.theme.Name != all[0].Name || !strings.Contains(screenText(m), theme.GroupOriginal) {
		t.Fatalf("wrap: %s\n%s", m.theme.Name, screenText(m))
	}
	if strings.Contains(screenText(m), "High Contrast") {
		t.Fatal("a 20-row screen cannot show every theme: the window should have moved")
	}
}

func TestThemePickerShowsGroupHeaders(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("t"))
	body := ansi.Strip(strings.Join(m.themePickerBody(), "\n"))
	at := -1
	for _, g := range theme.Groups {
		i := strings.Index(body, g)
		if i < 0 || i < at {
			t.Fatalf("group %q missing or out of order:\n%s", g, body)
		}
		at = i
	}
	// Headers are not selectable: down from the last Original theme lands on Dracula.
	for m.theme.Name != "gruvbox" {
		m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.theme.Name != "dracula" {
		t.Fatalf("after gruvbox: %s", m.theme.Name)
	}
}

func TestThemePickerFiltersAsYouType(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("t"))
	for _, r := range "sol" {
		m = step(t, m, runes(string(r)))
	}
	body := ansi.Strip(strings.Join(m.themePickerBody(), "\n"))
	if !strings.Contains(body, "Solarized Dark") || !strings.Contains(body, "Solarized Light") || strings.Contains(body, "Dracula") {
		t.Fatalf("filter sol:\n%s", body)
	}
	if !strings.Contains(body, "sol") || strings.Contains(body, theme.GroupRetro) {
		t.Fatalf("filter shown, empty groups hidden:\n%s", body)
	}
	if m.theme.Name != "solarized-dark" {
		t.Fatalf("first match previewed: %s", m.theme.Name)
	}
	m = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.theme.Name != "solarized-light" {
		t.Fatalf("down within matches: %s", m.theme.Name)
	}
	// Labels and ids both match, case-insensitively.
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	m = step(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	for _, r := range "zzz" {
		m = step(t, m, runes(string(r)))
	}
	if body := ansi.Strip(strings.Join(m.themePickerBody(), "\n")); !strings.Contains(body, "no theme matches") {
		t.Fatalf("no match:\n%s", body)
	}
	m = step(t, m, keyEnter) // nothing to pick: stays open
	if !m.themePicker.open {
		t.Fatal("enter with no match keeps the picker open")
	}
	m = step(t, m, keyEsc)
	if m.themePicker.open || m.theme.Name != "amber" {
		t.Fatalf("esc reverts: %s", m.theme.Name)
	}
}

func TestLightThemesUseGlamoursLightBase(t *testing.T) {
	light, _ := theme.Resolve("solarized-light", nil)
	dark, _ := theme.Resolve("amber", nil)
	if !light.Light() || dark.Light() {
		t.Fatal("Light() by background luminance")
	}
	ls, ds := glamourStyle(light), glamourStyle(dark)
	if ls.CodeBlock.Chroma == nil || *ls.CodeBlock.Chroma.Text.Color != *styles.LightStyleConfig.CodeBlock.Chroma.Text.Color {
		t.Fatal("light theme: code blocks keep the light base's syntax colors")
	}
	if *ds.CodeBlock.Chroma.Text.Color != *styles.DarkStyleConfig.CodeBlock.Chroma.Text.Color {
		t.Fatal("dark theme: dark base")
	}
}
