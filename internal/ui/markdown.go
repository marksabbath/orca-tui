package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/glamour"
	gansi "github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"

	"github.com/marksabbath/orca-tui/internal/theme"
)

// markdown renders assistant messages with Glamour, themed from the active
// palette. Chats are polled every 400 ms, so renders are cached by
// (theme, width, text), least recently used out first, so a long chat
// never has to re-render everything at once.
type markdown struct {
	renderers *lru[string, *glamour.TermRenderer]
	cache     *lru[string, []string]
}

const (
	// maxRenderCache is how many rendered messages are kept: a few full
	// chats at a couple of widths.
	maxRenderCache = 400
	// maxRenderers is how many Glamour renderers (one per theme and width)
	// are kept; dragging a column through many widths needs only the last.
	maxRenderers = 8
)

func newMarkdown() *markdown {
	return &markdown{
		renderers: newLRU[string, *glamour.TermRenderer](maxRenderers),
		cache:     newLRU[string, []string](maxRenderCache),
	}
}

func renderKey(t theme.Theme, width int, text string) string {
	return fmt.Sprintf("%s|%d|%s", t.Name+t.Acc+t.Bg+string(t.Border), width, text)
}

func sp(s string) *string { return &s }
func up(u uint) *uint     { return &u }
func bp(b bool) *bool     { return &b }

func glamourStyle(t theme.Theme) gansi.StyleConfig {
	// Anything not overridden below (code-block syntax colors, for one)
	// comes from the base, so a light theme needs Glamour's light base.
	s := styles.DarkStyleConfig
	if t.Light() {
		s = styles.LightStyleConfig
	}
	s.Document = gansi.StyleBlock{
		StylePrimitive: gansi.StylePrimitive{Color: sp(t.Fg), BackgroundColor: sp(t.Bg)},
		Margin:         up(0),
	}
	s.Paragraph = gansi.StyleBlock{}
	s.Text = gansi.StylePrimitive{Color: sp(t.Fg), BackgroundColor: sp(t.Bg)}
	s.Heading = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Color: sp(t.Acc2), Bold: bp(true), BlockSuffix: "\n"}}
	s.H1 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "# ", Color: sp(t.Acc2), Bold: bp(true)}}
	s.H2 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "## "}}
	s.H3 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "### "}}
	s.H4 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "#### "}}
	s.H5 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "##### "}}
	s.H6 = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: "###### "}}
	s.Strong = gansi.StylePrimitive{Bold: bp(true)}
	s.Emph = gansi.StylePrimitive{Italic: bp(true)}
	s.Code = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Color: sp(t.Acc2), BackgroundColor: sp(t.Bg2), Prefix: " ", Suffix: " "}}
	s.CodeBlock.Margin = up(0)
	s.CodeBlock.Color = sp(t.Acc2)
	s.Link = gansi.StylePrimitive{Color: sp(t.You), Underline: bp(true)}
	s.LinkText = gansi.StylePrimitive{Color: sp(t.You), Bold: bp(true)}
	g := t.Glyphs()
	s.BlockQuote = gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Color: sp(t.Dim)}, Indent: up(1), IndentToken: sp(g.Bar + " ")}
	s.Table.Color = sp(t.Fg)
	if g.TableRow != "" {
		s.Table.RowSeparator, s.Table.ColumnSeparator, s.Table.CenterSeparator = sp(g.TableRow), sp(g.TableColumn), sp(g.TableCross)
	}
	s.HorizontalRule = gansi.StylePrimitive{Color: sp(t.Faint), Format: "\n" + strings.Repeat(g.Rule, 8) + "\n"}
	return s
}

// Render returns the message as lines at most width cells wide. On any
// Glamour failure it falls back to wrapped plain text.
func (md *markdown) Render(t theme.Theme, width int, text string) []string {
	if width < 8 {
		return wrapText(text, max(width, 1))
	}
	key := renderKey(t, width, text)
	if lines, ok := md.cache.Get(key); ok {
		return lines
	}
	rkey := fmt.Sprintf("%s|%s|%d", t.Name, t.Acc+t.Bg+t.Fg+string(t.Border), width)
	r, ok := md.renderers.Get(rkey)
	if !ok {
		var err error
		r, err = glamour.NewTermRenderer(
			glamour.WithStyles(glamourStyle(t)),
			glamour.WithWordWrap(width),
			glamour.WithColorProfile(lipgloss.ColorProfile()),
		)
		if err != nil {
			return wrapText(text, width)
		}
		md.renderers.Put(rkey, r)
	}
	out, err := r.Render(text)
	if err != nil {
		return wrapText(text, width)
	}
	lines := strings.Split(strings.Trim(out, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	md.cache.Put(key, lines)
	return lines
}
