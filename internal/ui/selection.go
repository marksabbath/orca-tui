package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Selection works on a pane's content lines, never on the screen: a
// position is a line index into the pane's rendered lines and a cell column
// inside the pane's content area (0 = first cell after the border padding).
// That keeps every selection inside the pane where it started.

type pos struct{ line, col int }

func (p pos) before(q pos) bool { return p.line < q.line || p.line == q.line && p.col < q.col }

// textLine is one rendered content line plus what copying needs to know.
type textLine struct {
	styled string // as drawn (ANSI)
	plain  string // ansi.Strip(styled)
	gutter int    // leading cells of chrome (the chat's "│ " bar)
	entry  int    // message index; -1 for chrome lines (headers, tool chips)
	// joinNext: a link continues on the next line, so a copy joins them
	// without a line break.
	joinNext bool
	// toggle: a click on this line opens or closes the details of the
	// agent mail with this key (see mailKey).
	toggle string
}

func newTextLine(styled string, gutter, entry int) textLine {
	return textLine{styled: styled, plain: ansi.Strip(styled), gutter: gutter, entry: entry}
}

// selection is anchored where it started; head follows the mouse/cursor.
type selection struct {
	leaf         int
	anchor, head pos
	lineWise     bool
}

func (s selection) bounds() (pos, pos) {
	if s.head.before(s.anchor) {
		return s.head, s.anchor
	}
	return s.anchor, s.head
}

// lineSpan is the cell range [from, to) selected on line i.
func (s selection) lineSpan(i int, l textLine) (int, int, bool) {
	a, b := s.bounds()
	if i < a.line || i > b.line {
		return 0, 0, false
	}
	w := ansi.StringWidth(l.plain)
	if s.lineWise {
		return 0, w, true
	}
	from, to := 0, w
	if i == a.line {
		from = a.col
	}
	if i == b.line {
		to = b.col + 1
	}
	if i != b.line && to < w {
		to = w
	}
	return from, to, true
}

// clampPos keeps p inside a pane of n lines and width cells.
func clampPos(p pos, n, width int) pos {
	p.line = max(0, min(p.line, n-1))
	p.col = max(0, min(p.col, width-1))
	return p
}

// cells splits a plain line into runes with their starting cell.
func cells(plain string) (runes []rune, starts []int, width int) {
	for _, r := range plain {
		runes = append(runes, r)
		starts = append(starts, width)
		width += max(ansi.StringWidth(string(r)), 0)
	}
	return runes, starts, width
}

// wordAt is the run of word (non-space) or space cells around col, as a
// cell range [from, to). Past the end it picks the last run.
func wordAt(plain string, col int) (int, int) {
	runes, starts, width := cells(plain)
	if len(runes) == 0 {
		return 0, 0
	}
	idx := len(runes) - 1
	for i := range runes {
		end := width
		if i+1 < len(runes) {
			end = starts[i+1]
		}
		if col >= starts[i] && col < end {
			idx = i
			break
		}
	}
	space := unicode.IsSpace(runes[idx])
	lo, hi := idx, idx
	for lo > 0 && unicode.IsSpace(runes[lo-1]) == space {
		lo--
	}
	for hi+1 < len(runes) && unicode.IsSpace(runes[hi+1]) == space {
		hi++
	}
	to := width
	if hi+1 < len(runes) {
		to = starts[hi+1]
	}
	return starts[lo], to
}

// extractText is the clean text of a selection: no borders, no chat
// headers or tool chips, no gutter bars, no trailing blanks. A message
// selected from its first to its last cell comes out as written (raws).
func extractText(lines []textLine, raws []string, s selection) string {
	if len(lines) == 0 {
		return ""
	}
	a, b := s.bounds()
	a.line, b.line = max(a.line, 0), min(b.line, len(lines)-1)

	type part struct {
		entry     int
		text      []string
		join      []bool // join[k]: text[k] continues on text[k+1]
		fromStart bool   // starts at the entry's first line, at or before the gutter
		toEnd     bool   // reaches the end of the entry's last line
	}
	var parts []*part
	for i := a.line; i <= b.line; i++ {
		l := lines[i]
		if l.entry < 0 {
			continue
		}
		from, to, ok := s.lineSpan(i, l)
		if !ok {
			continue
		}
		if len(parts) == 0 || parts[len(parts)-1].entry != l.entry {
			parts = append(parts, &part{entry: l.entry, fromStart: from <= l.gutter && entryStartsAt(lines, i)})
		}
		p := parts[len(parts)-1]
		p.toEnd = to >= ansi.StringWidth(l.plain) && entryEndsAt(lines, i)
		from = max(from, l.gutter)
		text := ""
		if to > from {
			text = ansi.Cut(l.plain, from, to)
		}
		p.text = append(p.text, strings.TrimRight(text, " \t"))
		p.join = append(p.join, l.joinNext)
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.fromStart && p.toEnd && p.entry < len(raws) && raws[p.entry] != "" {
			out = append(out, raws[p.entry])
			continue
		}
		var b strings.Builder
		for k, t := range p.text {
			b.WriteString(t)
			if k+1 < len(p.text) && !p.join[k] {
				b.WriteString("\n")
			}
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n\n")
}

// entryStartsAt: line i is the first line of its entry.
func entryStartsAt(lines []textLine, i int) bool {
	return i == 0 || lines[i-1].entry != lines[i].entry
}

// entryEndsAt: line i is the last line of its entry.
func entryEndsAt(lines []textLine, i int) bool {
	return i == len(lines)-1 || lines[i+1].entry != lines[i].entry
}
