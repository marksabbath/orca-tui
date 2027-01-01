// Package config loads ~/.config/orca-tui/config.toml (user-edited) and
// state.json (written by the app: pane widths, collapsed groups).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/marksabbath/orca-tui/internal/theme"
)

// Dir is ~/.config/orca-tui (XDG_CONFIG_HOME respected).
func Dir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "orca-tui")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "orca-tui")
}

// Path is the config file path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// StatePath is the app-managed state file path.
func StatePath() string { return filepath.Join(Dir(), "state.json") }

// Poll intervals in milliseconds; zero means default.
type Poll struct {
	ChatMS     int `toml:"chat_ms"`
	BotsMS     int `toml:"bots_ms"`
	PanesMS    int `toml:"panes_ms"`
	UsageMS    int `toml:"usage_ms"`
	TerminalMS int `toml:"terminal_ms"`
}

func ms(v, def int) time.Duration {
	if v <= 0 {
		v = def
	}
	return time.Duration(v) * time.Millisecond
}

// Chat is the focused chat refresh interval.
func (p Poll) Chat() time.Duration { return ms(p.ChatMS, 400) }

// Bots is the bots list / Home refresh interval.
func (p Poll) Bots() time.Duration { return ms(p.BotsMS, 2000) }

// Panes is the refresh interval for visible but unfocused chat leaves.
func (p Poll) Panes() time.Duration { return ms(p.PanesMS, 2500) }

// Usage is the usage-file refresh interval.
func (p Poll) Usage() time.Duration { return ms(p.UsageMS, 30000) }

// Terminal is the refresh interval for terminal leaves.
func (p Poll) Terminal() time.Duration { return ms(p.TerminalMS, 1000) }

// Config is config.toml.
type Config struct {
	Theme    string `toml:"theme"`
	NerdFont *bool  `toml:"nerd_font"`
	Poll     Poll   `toml:"poll"`
	// Clipboard is "system" (pbcopy/pbpaste, the default) or "osc52".
	Clipboard string `toml:"clipboard"`
	// Hyperlinks is "auto" (detect the terminal, the default), "on" or "off".
	Hyperlinks string                  `toml:"hyperlinks"`
	Themes     map[string]theme.Custom `toml:"themes"`
}

// NerdFontIcons reports whether provider icons use Nerd Font glyphs
// (default true); false uses colored initials.
func (c Config) NerdFontIcons() bool { return c.NerdFont == nil || *c.NerdFont }

// ResolveTheme returns the configured theme (amber plus an error if invalid).
func (c Config) ResolveTheme() (theme.Theme, error) { return theme.Resolve(c.Theme, c.Themes) }

// Load reads the config; a missing file yields defaults.
func Load(path string) (Config, error) {
	c := Config{Theme: theme.Default}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(b), &c); err != nil {
		return Config{Theme: theme.Default}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Theme == "" {
		c.Theme = theme.Default
	}
	return c, nil
}

var (
	topThemeLine = regexp.MustCompile(`^\s*theme\s*=`)
	tableHeader  = regexp.MustCompile(`^\s*\[`)
)

// SetTheme writes `theme = "<name>"` into the config with a line-level edit,
// so the user's comments and layout survive. Only the top-level key (before
// the first [table]) is touched; it is inserted if absent.
func SetTheme(path, name string) error {
	line := fmt.Sprintf("theme = %q", name)
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var lines []string
	if len(b) > 0 {
		lines = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
	replaced := false
	for i, l := range lines {
		if tableHeader.MatchString(l) {
			break
		}
		if topThemeLine.MatchString(l) {
			lines[i] = line
			replaced = true
			break
		}
	}
	if !replaced {
		insertAt := len(lines)
		for i, l := range lines {
			if tableHeader.MatchString(l) {
				insertAt = i
				break
			}
		}
		lines = append(lines[:insertAt], append([]string{line}, lines[insertAt:]...)...)
	}
	return writeAtomic(path, []byte(strings.Join(lines, "\n")+"\n"))
}

// State is what the app persists between runs.
type State struct {
	SidebarWidth     int      `json:"sidebarWidth,omitempty"`
	HomeWidth        int      `json:"homeWidth,omitempty"`
	SidebarCollapsed bool     `json:"sidebarCollapsed,omitempty"`
	CollapsedBots    []string `json:"collapsedBots,omitempty"`
}

// LoadState reads state.json; a missing file yields a zero State.
func LoadState(path string) (State, error) {
	var s State
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// SaveState writes state.json atomically.
func SaveState(path string, s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(b, '\n'))
}

// writeAtomic writes data to path through a temporary file in the same
// directory (created if missing), so a reader never sees half a file.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".orca-tui-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
