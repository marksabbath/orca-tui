package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMissingConfigGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != "amber" || !c.NerdFontIcons() {
		t.Fatalf("defaults: %+v", c)
	}
	if c.Poll.Chat() != 400*time.Millisecond || c.Poll.Bots() != 2*time.Second || c.Poll.Usage() != 30*time.Second {
		t.Fatalf("poll defaults: %+v", c.Poll)
	}
}

func TestLoadReadsThemeIconsPollAndCustomThemes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte(`
theme = "night"
nerd_font = false

[poll]
chat_ms = 250

[themes.night]
base = "gruvbox"
acc = "#ff00aa"
`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != "night" || c.NerdFontIcons() || c.Poll.Chat() != 250*time.Millisecond {
		t.Fatalf("parsed: %+v", c)
	}
	th, err := c.ResolveTheme()
	if err != nil || th.Acc != "#ff00aa" || th.Bg != "#1d2021" {
		t.Fatalf("custom theme: %+v %v", th, err)
	}
}

func TestLoadReportsSyntaxErrors(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("theme = \n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("want parse error")
	}
}

func TestSetThemeReplacesLineAndKeepsComments(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	original := "# my orca-tui config\ntheme = \"amber\" # default\n\n[themes.night]\nbase = \"gruvbox\"\n"
	os.WriteFile(p, []byte(original), 0o600)
	if err := SetTheme(p, "mocha"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	got := string(b)
	if !strings.Contains(got, "# my orca-tui config") || !strings.Contains(got, "[themes.night]") {
		t.Fatalf("comments or tables lost:\n%s", got)
	}
	if !strings.Contains(got, `theme = "mocha"`) || strings.Contains(got, `"amber"`) {
		t.Fatalf("theme not replaced:\n%s", got)
	}
	c, err := Load(p)
	if err != nil || c.Theme != "mocha" {
		t.Fatalf("reload: %+v %v", c, err)
	}
}

func TestSetThemeInsertsBeforeFirstTable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("[themes.x]\nacc = \"#000000\"\n"), 0o600)
	if err := SetTheme(p, "gruvbox"); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil || c.Theme != "gruvbox" || c.Themes["x"].Acc != "#000000" {
		t.Fatalf("reload: %+v %v", c, err)
	}
}

func TestSetThemeIgnoresThemeKeysInsideTables(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("[ui]\ntheme = \"keep-me\"\n"), 0o600)
	if err := SetTheme(p, "mocha"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `theme = "keep-me"`) || !strings.HasPrefix(string(b), `theme = "mocha"`) {
		t.Fatalf("table key touched or top key missing:\n%s", b)
	}
}

func TestSetThemeCreatesFileAndDirs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "config.toml")
	if err := SetTheme(p, "phosphor"); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil || c.Theme != "phosphor" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestStateRoundTripAndDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	s, err := LoadState(p)
	if err != nil || s.SidebarWidth != 0 || s.HomeWidth != 0 {
		t.Fatalf("missing state should be zero: %+v %v", s, err)
	}
	s.SidebarWidth, s.HomeWidth, s.SidebarCollapsed = 30, 40, true
	s.CollapsedBots = []string{"b1"}
	if err := SaveState(p, s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(p)
	if err != nil || got.SidebarWidth != 30 || got.HomeWidth != 40 || !got.SidebarCollapsed || len(got.CollapsedBots) != 1 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
}

func TestLoadReadsClipboardAndHyperlinks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("clipboard = \"osc52\"\nhyperlinks = \"off\"\n"), 0o600)
	c, err := Load(p)
	if err != nil || c.Clipboard != "osc52" || c.Hyperlinks != "off" {
		t.Fatalf("clipboard = %q hyperlinks = %q err %v", c.Clipboard, c.Hyperlinks, err)
	}
}
