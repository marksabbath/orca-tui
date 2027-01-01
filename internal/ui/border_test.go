package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/theme"
	"github.com/marksabbath/orca-tui/internal/usage"
)

// borderScene: sidebar with its legend, a chat with markdown that draws
// lines (quote, rule, table), a terminal split, Home and the usage meter.
func borderScene(t *testing.T, b theme.Border) *Model {
	t.Helper()
	m, _ := newTestModel(t)
	m.theme.Border = b
	m = step(t, m, convMsg{id: "c-pluto-home", conv: orca.Conversation{Entries: []orca.Entry{
		{Kind: "message", Role: "user", Text: "Show me a table"},
		{Kind: "message", Role: "assistant", Text: "> quoted\n\n---\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nDone."},
	}}})
	m.tree.Split(split.SideBySide)
	m.open(split.Content{Kind: split.KindTerminal, ID: "term_1", Title: "shell"})
	m = step(t, m, screenMsg{handle: "term_1", screen: orca.Screen{Handle: "term_1", Lines: []string{"$ ls"}}})
	now := m.opts.Now()
	m = step(t, m, usageMsg{readings: []usage.Reading{
		{Provider: "claude", Window: "session", WindowMinutes: 300, Percent: 41, At: now.Add(-time.Minute), ResetsAt: now.Add(time.Hour)},
	}})
	return m
}

// cell returns the character drawn at screen cell (x, y).
func cell(frame []string, x, y int) string {
	if y < 0 || y >= len(frame) {
		return ""
	}
	col := 0
	for _, r := range ansi.Strip(frame[y]) {
		if col == x {
			return string(r)
		}
		col += ansi.StringWidth(string(r))
		if col > x {
			return ""
		}
	}
	return ""
}

func TestBordersAreDrawnAtTheSameCellsInEveryStyle(t *testing.T) {
	var widths []string
	for _, b := range theme.Borders() {
		m := borderScene(t, b)
		g := b.Glyphs()
		frame := strings.Split(m.View(), "\n")
		if len(frame) != m.height {
			t.Fatalf("%s: %d lines, want %d", b, len(frame), m.height)
		}
		for i, l := range frame {
			if w := ansi.StringWidth(l); w != m.width {
				t.Fatalf("%s: line %d is %d cells wide, want %d", b, i, w, m.width)
			}
		}
		// Every pane's corners and sides sit exactly on its geometry, which
		// is what mouse hit-testing uses.
		geo := m.geometry()
		h := m.columnsHeight()
		rects := []split.Rect{{X: 0, Y: 0, W: geo.SideW, H: h}, {X: geo.HomeX, Y: 0, W: geo.HomeW, H: h}}
		for _, r := range m.tree.Layout(m.centerRect()) {
			rects = append(rects, r)
		}
		for _, r := range rects {
			checks := []struct {
				x, y int
				want string
			}{
				{r.X, r.Y, g.TopLeft}, {r.X + r.W - 1, r.Y, g.TopRight},
				{r.X, r.Y + r.H - 1, g.BottomLeft}, {r.X + r.W - 1, r.Y + r.H - 1, g.BottomRight},
				{r.X, r.Y + 1, g.Vertical}, {r.X + r.W - 1, r.Y + r.H/2, g.Vertical},
				{r.X + r.W/2, r.Y + r.H - 1, g.Horizontal},
			}
			for _, c := range checks {
				if got := cell(frame, c.x, c.y); got != c.want {
					t.Fatalf("%s: cell (%d,%d) of pane %+v is %q, want %q", b, c.x, c.y, r, got, c.want)
				}
			}
		}
		widths = append(widths, strings.Repeat("x", geo.SideW)+"|"+strings.Repeat("x", geo.CenterW)+"|"+strings.Repeat("x", geo.HomeW))
	}
	for _, w := range widths[1:] {
		if w != widths[0] {
			t.Fatal("column widths differ between border styles")
		}
	}
}

func TestDraggingABorderWorksTheSameInEveryStyle(t *testing.T) {
	var results []layout.Columns
	for _, b := range theme.Borders() {
		m := borderScene(t, b)
		x := m.geometry().SideW - 1 // the sidebar's right border
		m = mouse(t, m, press(x, 5))
		m = mouse(t, m, motion(x+6, 5))
		m = mouse(t, m, release(x+6, 5))
		results = append(results, m.cols)
		if m.cols.Sidebar == 0 || m.geometry().SideW != x+1+6 {
			t.Fatalf("%s: drag moved the sidebar to %d cells, want %d", b, m.geometry().SideW, x+1+6)
		}
	}
	for _, c := range results[1:] {
		if c != results[0] {
			t.Fatalf("drag results differ: %+v vs %+v", c, results[0])
		}
	}
}

func boxDrawing(s string) []rune {
	var out []rune
	for _, r := range ansi.Strip(s) {
		if r >= 0x2500 && r <= 0x257f {
			out = append(out, r)
		}
	}
	return out
}

func TestASCIIThemeRendersNoBoxDrawingCharacters(t *testing.T) {
	m := borderScene(t, theme.BorderASCII)
	frames := map[string]string{"main": m.View()}

	m.help = true
	frames["help"] = m.View()
	m.help = false

	m = step(t, m, runes("t"))
	frames["theme picker"] = m.View()
	m = step(t, m, keyEsc)

	m.focus = layout.PaneCenter
	m = step(t, m, ctrlB)
	m = step(t, m, runes("o"))
	frames["pane picker"] = m.View()
	m = step(t, m, keyEsc)

	m.tree.FocusID(m.tree.Leaves()[0].ID)
	m.openItem(testItems("pluto").Items[0])
	frames["item card"] = m.View()
	m.askAnswerItem(testItems("pluto").Items[0], 0)
	frames["confirm"] = m.View()
	m.confirm = nil

	m.flags.SidebarCollapsed = true
	frames["rail"] = m.View()

	for name, f := range frames {
		if bad := boxDrawing(f); len(bad) > 0 {
			t.Errorf("%s: box-drawing characters in an ASCII theme: %q", name, string(bad))
		}
	}
	// The same scene in a rounded theme does draw them (the test has teeth).
	if len(boxDrawing(borderScene(t, theme.BorderRounded).View())) == 0 {
		t.Fatal("rounded theme drew no box characters")
	}
}

func TestThemePickerPreviewChangesTheBorder(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("t"))
	for _, r := range "green" {
		m = step(t, m, runes(string(r)))
	}
	if m.theme.Name != "green-rain" || m.theme.Border != theme.BorderASCII {
		t.Fatalf("preview theme %q border %q", m.theme.Name, m.theme.Border)
	}
	if bad := boxDrawing(m.View()); len(bad) > 0 {
		t.Fatalf("preview still draws %q", string(bad))
	}
}

func TestUnknownCustomBorderIsReportedOnce(t *testing.T) {
	cfgThemes := map[string]theme.Custom{"mine": {Base: "nord", Border: "zigzag"}}
	m2 := newWithThemes(t, "mine", cfgThemes)
	if !strings.Contains(m2.status, "zigzag") || !m2.statusBad {
		t.Fatalf("status %q", m2.status)
	}
	if m2.theme.Border != theme.BorderStraight {
		t.Fatalf("border %q, want nord's straight", m2.theme.Border)
	}
	// Rendering does not report it again (no per-frame warnings).
	m2.status = ""
	m2.width, m2.height = 120, 30
	for range 3 {
		_ = m2.View()
	}
	if m2.status != "" {
		t.Fatalf("status set while rendering: %q", m2.status)
	}
}

func newWithThemes(t *testing.T, name string, themes map[string]theme.Custom) *Model {
	t.Helper()
	cfg := config.Config{Theme: name, Themes: themes}
	return New(Options{Reader: fakeReader{}, Writer: &fakeWriter{}, Config: cfg,
		Now: testClock})
}
