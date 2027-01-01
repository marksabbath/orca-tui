package theme

import (
	"fmt"
	"sort"
	"strings"
)

// Border is how a theme draws pane borders and the lines inside panes.
type Border string

const (
	BorderRounded  Border = "rounded" // the mock's default
	BorderStraight Border = "straight"
	BorderDouble   Border = "double"
	BorderThick    Border = "thick"
	BorderASCII    Border = "ascii" // + - | only, for the hacker-style themes
)

// Borders lists every style.
func Borders() []Border {
	return []Border{BorderRounded, BorderStraight, BorderDouble, BorderThick, BorderASCII}
}

// ParseBorder accepts a style name in any case.
func ParseBorder(s string) (Border, bool) {
	b := Border(strings.ToLower(strings.TrimSpace(s)))
	for _, k := range Borders() {
		if b == k {
			return b, true
		}
	}
	return "", false
}

// Glyphs are the characters a style draws with. Each glyph has the same
// width in every style (one cell), so layout and hit-testing never depend
// on the style.
type Glyphs struct {
	TopLeft, TopRight, BottomLeft, BottomRight string
	Horizontal, Vertical                       string
	Rule                                       string // line inside a pane (above an input)
	Dotted                                     string // the sidebar legend's divider
	Branch, LastBranch                         string // sidebar tree
	Bar                                        string // in front of chat messages
	Ask                                        string // rail beside a Needs you question
	Meter, MeterEmpty                          string // usage meter cells
	// Markdown tables; empty means Glamour's default lines.
	TableRow, TableColumn, TableCross string
}

var inner = Glyphs{Rule: "─", Dotted: "┄", Branch: "├", LastBranch: "└", Bar: "│", Ask: "┆", Meter: "━", MeterEmpty: "━"}

func withBox(tl, tr, bl, br, h, v string) Glyphs {
	g := inner
	g.TopLeft, g.TopRight, g.BottomLeft, g.BottomRight, g.Horizontal, g.Vertical = tl, tr, bl, br, h, v
	return g
}

var glyphs = map[Border]Glyphs{
	BorderRounded:  withBox("╭", "╮", "╰", "╯", "─", "│"),
	BorderStraight: withBox("┌", "┐", "└", "┘", "─", "│"),
	BorderDouble:   withBox("╔", "╗", "╚", "╝", "═", "║"),
	BorderThick:    withBox("┏", "┓", "┗", "┛", "━", "┃"),
	BorderASCII: {
		TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+", Horizontal: "-", Vertical: "|",
		Rule: "-", Dotted: ".", Branch: "|", LastBranch: "`", Bar: "|", Ask: ":", Meter: "=", MeterEmpty: "-",
		TableRow: "-", TableColumn: "|", TableCross: "+",
	},
}

// Glyphs returns the style's characters; an unknown or empty style is rounded.
func (b Border) Glyphs() Glyphs {
	if g, ok := glyphs[b]; ok {
		return g
	}
	return glyphs[BorderRounded]
}

// Glyphs returns the characters the theme draws borders with.
func (t Theme) Glyphs() Glyphs { return t.Border.Glyphs() }

// CheckCustom reports problems in custom themes that do not stop them from
// loading (today: an unknown border, which falls back to the base theme's).
// The UI shows them once at start-up.
func CheckCustom(custom map[string]Custom) []error {
	names := make([]string, 0, len(custom))
	for n := range custom {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []error
	for _, n := range names {
		if b := custom[n].Border; b != "" {
			if _, ok := ParseBorder(b); !ok {
				out = append(out, fmt.Errorf("theme %q: unknown border %q (use %s); using the base theme's", n, b, borderNames()))
			}
		}
	}
	return out
}

func borderNames() string {
	var s []string
	for _, b := range Borders() {
		s = append(s, string(b))
	}
	return strings.Join(s, ", ")
}
