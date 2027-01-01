// Package theme holds the color palettes. The four built-ins are copied from
// docs/mock.html (.term, .t-phosphor, .t-mocha, .t-gruv).
package theme

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Theme is a full palette. Field names follow the mock's CSS variables.
type Theme struct {
	Name  string
	Bg    string // pane background
	Bg2   string // raised surfaces: status line, chips, overlays
	Fg    string // body text
	Dim   string // secondary text
	Faint string // borders, separators
	Acc   string // accent: focus, bot name, prompt
	Acc2  string // headings, code
	Warn  string // needs you, amber usage
	Bad   string // red usage, errors
	Ok    string // working, green usage
	You   string // the owner's messages
	Sel   string // selected row background
	// Border is the line style of panes, splits, pickers and overlays.
	Border Border
}

// Custom is a user theme from config.toml ([themes.<name>]). Empty fields
// inherit from Base (default "amber").
type Custom struct {
	Base  string `toml:"base"`
	Bg    string `toml:"bg"`
	Bg2   string `toml:"bg2"`
	Fg    string `toml:"fg"`
	Dim   string `toml:"dim"`
	Faint string `toml:"faint"`
	Acc   string `toml:"acc"`
	Acc2  string `toml:"acc2"`
	Warn  string `toml:"warn"`
	Bad   string `toml:"bad"`
	Ok    string `toml:"ok"`
	You   string `toml:"you"`
	Sel   string `toml:"sel"`
	// Border: rounded, straight, double, thick or ascii (default: the base's).
	Border string `toml:"border"`
}

var amber = Theme{
	Name: "amber", Bg: "#0b0e14", Bg2: "#10141c", Fg: "#c9d1d9", Dim: "#5c6773", Faint: "#2a313c",
	Acc: "#f5a742", Acc2: "#7fd962", Warn: "#f5a742", Bad: "#f07178", Ok: "#7fd962", You: "#73b8ff", Sel: "#1a2130",
	Border: BorderRounded,
}

// Phosphor overrides everything but bad/ok, which it inherits from amber.
var phosphor = Theme{
	Name: "phosphor", Bg: "#050a05", Bg2: "#081008", Fg: "#b8f5b0", Dim: "#4f7a4a", Faint: "#1c2e1b",
	Acc: "#39ff6a", Acc2: "#39ff6a", Warn: "#e6ff4a", Bad: amber.Bad, Ok: amber.Ok, You: "#a6ffcb", Sel: "#0f1f0f",
	Border: BorderStraight,
}

var mocha = Theme{
	Name: "mocha", Bg: "#1e1e2e", Bg2: "#181825", Fg: "#cdd6f4", Dim: "#6c7086", Faint: "#313244",
	Acc: "#cba6f7", Acc2: "#a6e3a1", Warn: "#f9e2af", Bad: "#f38ba8", Ok: "#a6e3a1", You: "#89b4fa", Sel: "#2a2b3d",
	Border: BorderRounded,
}

var gruvbox = Theme{
	Name: "gruvbox", Bg: "#1d2021", Bg2: "#282828", Fg: "#ebdbb2", Dim: "#7c6f64", Faint: "#3c3836",
	Acc: "#fe8019", Acc2: "#b8bb26", Warn: "#fabd2f", Bad: "#fb4934", Ok: "#b8bb26", You: "#83a598", Sel: "#32302f",
	Border: BorderStraight,
}

// Default is the theme used when none is configured.
const Default = "amber"

// Builtins returns the shipped themes in menu order.
func Builtins() []Theme {
	return append([]Theme{amber, phosphor, mocha, gruvbox}, extraThemes()...)
}

// Labels are the human names shown in the theme picker.
var Labels = map[string]string{
	"amber": "Amber", "phosphor": "Phosphor", "mocha": "Catppuccin Mocha", "gruvbox": "Gruvbox",
}

var aliases = map[string]string{
	"": "amber", "catppuccin": "mocha", "catppuccin-mocha": "mocha", "catppuccin_mocha": "mocha",
	"gruv": "gruvbox", "t-gruv": "gruvbox", "t-mocha": "mocha", "t-phosphor": "phosphor",
}

func builtin(name string) (Theme, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	if a, ok := aliases[n]; ok {
		n = a
	}
	for _, t := range Builtins() {
		if t.Name == n {
			return t, true
		}
	}
	return Theme{}, false
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Resolve finds a theme by name among custom themes, then built-ins. An
// unknown or invalid theme returns amber plus an error the UI can show.
func Resolve(name string, custom map[string]Custom) (Theme, error) {
	if c, ok := custom[name]; ok {
		return fromCustom(name, c)
	}
	if t, ok := builtin(name); ok {
		return t, nil
	}
	return amber, fmt.Errorf("unknown theme %q, using amber", name)
}

func fromCustom(name string, c Custom) (Theme, error) {
	base := amber
	if c.Base != "" {
		b, ok := builtin(c.Base)
		if !ok {
			return amber, fmt.Errorf("theme %q: unknown base %q", name, c.Base)
		}
		base = b
	}
	t := base
	t.Name = name
	fields := []struct {
		key string
		val string
		dst *string
	}{
		{"bg", c.Bg, &t.Bg}, {"bg2", c.Bg2, &t.Bg2}, {"fg", c.Fg, &t.Fg}, {"dim", c.Dim, &t.Dim},
		{"faint", c.Faint, &t.Faint}, {"acc", c.Acc, &t.Acc}, {"acc2", c.Acc2, &t.Acc2},
		{"warn", c.Warn, &t.Warn}, {"bad", c.Bad, &t.Bad}, {"ok", c.Ok, &t.Ok},
		{"you", c.You, &t.You}, {"sel", c.Sel, &t.Sel},
	}
	if b, ok := ParseBorder(c.Border); ok {
		t.Border = b // an unknown value keeps the base's (CheckCustom reports it)
	}
	for _, f := range fields {
		if f.val == "" {
			continue
		}
		if !hexColor.MatchString(f.val) {
			return amber, fmt.Errorf("theme %q: %s = %q is not a #rrggbb color", name, f.key, f.val)
		}
		*f.dst = f.val
	}
	return t, nil
}

// All returns built-ins followed by valid custom themes sorted by name.
func All(custom map[string]Custom) []Theme {
	out := Builtins()
	names := make([]string, 0, len(custom))
	for n := range custom {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if t, err := fromCustom(n, custom[n]); err == nil {
			out = append(out, t)
		}
	}
	return out
}

// Label returns the display name of a theme.
func (t Theme) Label() string {
	if l, ok := Labels[t.Name]; ok {
		return l
	}
	return t.Name
}
