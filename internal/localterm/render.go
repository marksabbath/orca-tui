package localterm

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Palette is how cells with the terminal's default colors are drawn (the
// TUI theme), and what the host terminal can show.
type Palette struct {
	Fg, Bg  string // "#rrggbb"; "" leaves the host's default
	Profile termenv.Profile
}

// View is what to render: Offset lines scrolled back into the history, and
// whether to draw the cursor.
type View struct {
	Offset  int
	Palette Palette
	Cursor  bool
}

// Rendered is one frame: Lines are exactly the terminal's size, styled
// with SGR sequences only; Plain is the same text without styles.
type Rendered struct {
	Lines      []string
	Plain      []string
	Offset     int // Offset as applied (clamped to the history)
	Scrollback int // lines in the history
}

// renderEmu draws e's screen; the caller holds whatever lock guards e.
func renderEmu(e *cvt.Emulator, v View) Rendered {
	cols, rows := e.Width(), e.Height()
	sbLen := 0
	var sb *cvt.Scrollback
	if !e.IsAltScreen() {
		if sb = e.Scrollback(); sb != nil {
			sbLen = sb.Len()
		}
	}
	off := max(0, min(v.Offset, sbLen))
	r := Rendered{Lines: make([]string, rows), Plain: make([]string, rows), Offset: off, Scrollback: sbLen}
	cur := e.CursorPosition()
	showCursor := v.Cursor && off == 0 && !e.CursorHidden()
	w := newRowWriter(v.Palette)
	for y := 0; y < rows; y++ {
		src := y - off
		var at func(x int) *uv.Cell
		if src < 0 {
			line := sb.Line(sbLen + src)
			at = func(x int) *uv.Cell {
				if x < len(line) {
					return &line[x]
				}
				return nil
			}
		} else {
			at = func(x int) *uv.Cell { return e.CellAt(x, src) }
		}
		cx := -1
		if showCursor && src == cur.Y {
			cx = cur.X
		}
		r.Lines[y], r.Plain[y] = w.row(cols, at, cx)
	}
	return r
}

type rowWriter struct {
	p          Palette
	fg, bg     string // SGR params for the default colors
	styled     strings.Builder
	plain      strings.Builder
	run        strings.Builder
	runParams  string
	prevStyle  uv.Style
	prevCursor bool
	havePrev   bool
}

func newRowWriter(p Palette) *rowWriter {
	w := &rowWriter{p: p}
	w.fg, w.bg = w.hex(p.Fg, false), w.hex(p.Bg, true)
	return w
}

// row renders one line of cols cells; cursorX is the cursor column or -1.
func (w *rowWriter) row(cols int, at func(int) *uv.Cell, cursorX int) (string, string) {
	w.styled.Reset()
	w.plain.Reset()
	w.havePrev = false
	for x := 0; x < cols; {
		content, width, st := " ", 1, uv.Style{}
		if c := at(x); c != nil {
			if c.Width == 0 && c.Content == "" {
				// The second half of a wide character drawn just before.
				x++
				continue
			}
			content, width, st = safeContent(c.Content), max(c.Width, 1), c.Style
			if x+width > cols {
				content, width = "", 1
			}
			if content == "" || ansi.StringWidth(content) != width {
				// Blank, unsafe, or a width the host would draw differently:
				// spaces keep the grid.
				content = strings.Repeat(" ", width)
			}
		}
		cursor := x == cursorX
		if !w.havePrev || cursor != w.prevCursor || !st.Equal(&w.prevStyle) {
			w.flush()
			w.runParams = w.params(st, cursor)
			w.prevStyle, w.prevCursor, w.havePrev = st, cursor, true
		}
		w.run.WriteString(content)
		w.plain.WriteString(content)
		x += width
	}
	w.flush()
	return w.styled.String(), w.plain.String()
}

func (w *rowWriter) flush() {
	if w.run.Len() == 0 {
		return
	}
	if w.runParams == "" {
		w.styled.WriteString(w.run.String())
	} else {
		w.styled.WriteString("\x1b[" + w.runParams + "m" + w.run.String() + "\x1b[0m")
	}
	w.run.Reset()
}

// params is the SGR parameter list for a style.
func (w *rowWriter) params(st uv.Style, cursor bool) string {
	var p []string
	add := func(s string) {
		if s != "" {
			p = append(p, s)
		}
	}
	if w.p.Profile != termenv.Ascii {
		if st.Fg == nil {
			add(w.fg)
		} else {
			add(w.color(st.Fg, false))
		}
		if st.Bg == nil {
			add(w.bg)
		} else {
			add(w.color(st.Bg, true))
		}
	}
	a := st.Attrs
	if a&uv.AttrBold != 0 {
		add("1")
	}
	if a&uv.AttrFaint != 0 {
		add("2")
	}
	if a&uv.AttrItalic != 0 {
		add("3")
	}
	if st.Underline != uv.UnderlineNone {
		add("4")
	}
	if a&(uv.AttrBlink|uv.AttrRapidBlink) != 0 {
		add("5")
	}
	if (a&uv.AttrReverse != 0) != cursor {
		add("7")
	}
	if a&uv.AttrConceal != 0 {
		add("8")
	}
	if a&uv.AttrStrikethrough != 0 {
		add("9")
	}
	return strings.Join(p, ";")
}

// color maps an emulator color to SGR parameters the host can show.
func (w *rowWriter) color(c color.Color, bg bool) string {
	switch c := c.(type) {
	case ansi.BasicColor:
		return basic(int(c), bg)
	case ansi.IndexedColor:
		if c < 16 {
			return basic(int(c), bg)
		}
		if w.p.Profile <= termenv.ANSI256 { // TrueColor (0) or ANSI256 (1)
			if bg {
				return "48;5;" + strconv.Itoa(int(c))
			}
			return "38;5;" + strconv.Itoa(int(c))
		}
		return w.p.Profile.Convert(termenv.ANSI256Color(c)).Sequence(bg)
	}
	r, g, b, _ := c.RGBA()
	return w.rgb(uint8(r>>8), uint8(g>>8), uint8(b>>8), bg)
}

func basic(i int, bg bool) string {
	base := 30
	if i >= 8 {
		base, i = 90, i-8
	}
	if bg {
		base += 10
	}
	return strconv.Itoa(base + i)
}

func (w *rowWriter) rgb(r, g, b uint8, bg bool) string {
	if w.p.Profile == termenv.TrueColor {
		if bg {
			return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
		}
		return fmt.Sprintf("38;2;%d;%d;%d", r, g, b)
	}
	return w.p.Profile.Convert(termenv.RGBColor(fmt.Sprintf("#%02x%02x%02x", r, g, b))).Sequence(bg)
}

// hex is the SGR parameters for a "#rrggbb" theme color ("" when unset or
// invalid, which leaves the host's default color).
func (w *rowWriter) hex(h string, bg bool) string {
	if w.p.Profile == termenv.Ascii || len(h) != 7 || h[0] != '#' {
		return ""
	}
	v, err := strconv.ParseUint(h[1:], 16, 32)
	if err != nil {
		return ""
	}
	return w.rgb(uint8(v>>16), uint8(v>>8), uint8(v), bg)
}

// safeContent is a cell's text when it is safe to draw: no control
// characters (C0, DEL, C1), no bidi controls, valid UTF-8. Anything else
// gives "" and the cell is drawn blank.
func safeContent(s string) string {
	if len(s) == 1 {
		if b := s[0]; b >= 0x20 && b < 0x7f {
			return s
		}
		return ""
	}
	if !utf8.ValidString(s) {
		return ""
	}
	for _, r := range s {
		if unsafeRune(r) {
			return ""
		}
	}
	return s
}

// unsafeRune: a control character (C0, DEL, C1) or a bidi control, which
// must never reach the host terminal from a local program.
func unsafeRune(r rune) bool { return r < 0x20 || r >= 0x7f && r < 0xa0 || isBidi(r) }

// isBidi: Unicode controls that reorder text on screen.
func isBidi(r rune) bool {
	switch {
	case r == 0x061c, r == 0x200e, r == 0x200f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}
