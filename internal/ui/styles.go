package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// paint returns a style with fg on the theme background. Every visible cell
// goes through a style with an explicit background so themes fill the
// screen regardless of the terminal's own background.
func (m *Model) paint(fg string) lipgloss.Style {
	return m.paintOn(fg, m.theme.Bg)
}

func (m *Model) paintOn(fg, bg string) lipgloss.Style {
	s := lipgloss.NewStyle().Background(lipgloss.Color(bg))
	if fg != "" {
		s = s.Foreground(lipgloss.Color(fg))
	}
	return s
}

// spaces renders n background-colored blanks.
func (m *Model) spaces(n int, bg string) string {
	if n <= 0 {
		return ""
	}
	return m.paintOn("", bg).Render(strings.Repeat(" ", n))
}

// fit truncates s (keeping styles) to w cells and pads it with bg blanks.
func (m *Model) fit(s string, w int, bg string) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw > w {
		s = ansi.Truncate(s, w, "…")
		sw = ansi.StringWidth(s)
	}
	return s + m.spaces(w-sw, bg)
}

// blankLines returns h lines of w background blanks.
func (m *Model) blankLines(w, h int) []string {
	out := make([]string, h)
	for i := range out {
		out[i] = m.spaces(w, m.theme.Bg)
	}
	return out
}

// box draws a pane w×h in the theme's border style with a title in the top
// border (as in the mock) and body lines inside. pad adds one blank column
// on each side.
func (m *Model) box(w, h int, title, right string, focused, pad bool, body []string) []string {
	if w < 2 || h < 2 {
		return m.blankLines(max(w, 0), max(h, 0))
	}
	border := m.theme.Faint
	titleStyle := m.paint(m.theme.Dim)
	if focused {
		border = m.theme.Acc
		titleStyle = m.paint(m.theme.Acc).Bold(true)
	}
	bs := m.paint(border)
	g := m.theme.Glyphs()
	inner := w - 2

	// Top border: ╭─ TITLE ───── right ─╮
	top := bs.Render(g.TopLeft)
	used := 0
	if title != "" && inner >= 4 {
		t := ansi.Truncate(" "+title+" ", inner-2, "…")
		top += bs.Render(g.Horizontal) + titleStyle.Render(t)
		used = 1 + ansi.StringWidth(t)
	}
	rightPart := ""
	if right != "" && inner-used >= 6 {
		r := ansi.Truncate(" "+right+" ", inner-used-3, "…")
		if ansi.Strip(r) == r {
			r = m.paint(m.theme.Dim).Render(r)
		}
		rightPart = r + bs.Render(g.Horizontal)
		used += ansi.StringWidth(r) + 1
	}
	top += bs.Render(strings.Repeat(g.Horizontal, max(inner-used, 0))) + rightPart + bs.Render(g.TopRight)

	lines := []string{top}
	cw := inner
	if pad {
		cw = inner - 2
	}
	for i := 0; i < h-2; i++ {
		content := ""
		if i < len(body) {
			content = body[i]
		}
		if pad && cw > 0 {
			lines = append(lines, bs.Render(g.Vertical)+m.spaces(1, m.theme.Bg)+m.fit(content, cw, m.theme.Bg)+m.spaces(1, m.theme.Bg)+bs.Render(g.Vertical))
		} else {
			lines = append(lines, bs.Render(g.Vertical)+m.fit(content, inner, m.theme.Bg)+bs.Render(g.Vertical))
		}
	}
	lines = append(lines, bs.Render(g.BottomLeft+strings.Repeat(g.Horizontal, inner)+g.BottomRight))
	return lines
}

// boxInner returns the content width/height of a box.
func boxInner(w, h int, pad bool) (int, int) {
	cw := w - 2
	if pad {
		cw -= 2
	}
	return max(cw, 0), max(h-2, 0)
}

// overlay draws block (lines of equal width) over base at (x, y).
func overlay(base []string, block []string, x, y int) []string {
	out := append([]string(nil), base...)
	for i, b := range block {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		line := out[row]
		bw := ansi.StringWidth(b)
		left := ansi.Truncate(line, x, "")
		if lw := ansi.StringWidth(left); lw < x {
			left += strings.Repeat(" ", x-lw)
		}
		right := ansi.TruncateLeft(line, x+bw, "")
		out[row] = left + b + right
	}
	return out
}

// wrapText word-wraps plain or styled text to width.
func wrapText(s string, width int) []string {
	if width <= 0 {
		return nil
	}
	return strings.Split(ansi.Wrap(s, width, " -"), "\n")
}
