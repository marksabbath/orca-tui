package ui

import (
	"testing"
)

func tl(plain string, gutter, entry int) textLine {
	return textLine{styled: plain, plain: plain, gutter: gutter, entry: entry}
}

func TestSelectionBoundsOrderAnchorAndHead(t *testing.T) {
	s := selection{anchor: pos{5, 3}, head: pos{2, 7}}
	a, b := s.bounds()
	if a != (pos{2, 7}) || b != (pos{5, 3}) {
		t.Fatalf("bounds = %v %v", a, b)
	}
	s = selection{anchor: pos{2, 9}, head: pos{2, 1}}
	if a, b := s.bounds(); a.col != 1 || b.col != 9 {
		t.Fatalf("same line bounds = %v %v", a, b)
	}
}

func TestSelectionLineSpan(t *testing.T) {
	l := tl("0123456789", 0, 0)
	s := selection{anchor: pos{1, 4}, head: pos{3, 2}}
	cases := []struct {
		line     int
		from, to int
		ok       bool
	}{{0, 0, 0, false}, {1, 4, 10, true}, {2, 0, 10, true}, {3, 0, 3, true}, {4, 0, 0, false}}
	for _, c := range cases {
		from, to, ok := s.lineSpan(c.line, l)
		if ok != c.ok || (ok && (from != c.from || to != c.to)) {
			t.Errorf("line %d: got %d,%d,%v want %d,%d,%v", c.line, from, to, ok, c.from, c.to, c.ok)
		}
	}
	// Line-wise covers whole lines whatever the columns.
	s.lineWise = true
	if from, to, ok := s.lineSpan(1, l); !ok || from != 0 || to != 10 {
		t.Fatalf("line-wise span = %d,%d,%v", from, to, ok)
	}
	// A one-cell selection on a single line.
	s = selection{anchor: pos{0, 3}, head: pos{0, 3}}
	if from, to, _ := s.lineSpan(0, l); from != 3 || to != 4 {
		t.Fatalf("single cell = %d,%d", from, to)
	}
}

func TestWordAt(t *testing.T) {
	line := "foo bar-baz  qux"
	cases := []struct {
		col      int
		from, to int
	}{{0, 0, 3}, {5, 4, 11}, {10, 4, 11}, {11, 11, 13}, {14, 13, 16}, {99, 13, 16}}
	for _, c := range cases {
		if from, to := wordAt(line, c.col); from != c.from || to != c.to {
			t.Errorf("col %d: got [%d,%d) want [%d,%d)", c.col, from, to, c.from, c.to)
		}
	}
	// Wide runes count two cells.
	if from, to := wordAt("日本 go", 1); from != 0 || to != 4 {
		t.Errorf("wide word = [%d,%d)", from, to)
	}
	if from, to := wordAt("日本 go", 5); from != 5 || to != 7 {
		t.Errorf("after wide = [%d,%d)", from, to)
	}
	if from, to := wordAt("", 3); from != 0 || to != 0 {
		t.Errorf("empty = [%d,%d)", from, to)
	}
}

func TestClampPosKeepsInsideThePane(t *testing.T) {
	lines := []textLine{tl("abc", 0, 0), tl("", 0, 0), tl("abcdef", 0, 0)}
	cases := []struct{ in, want pos }{
		{pos{-3, 2}, pos{0, 2}},
		{pos{9, 1}, pos{2, 1}},
		{pos{1, -4}, pos{1, 0}},
		{pos{0, 50}, pos{0, 19}}, // clamped to the pane width, not the text
	}
	for _, c := range cases {
		if got := clampPos(c.in, len(lines), 20); got != c.want {
			t.Errorf("clamp %v = %v, want %v", c.in, got, c.want)
		}
	}
}

// chatFixture mimics chatLines: headers and chips are chrome (entry -1),
// message lines carry the "│ " gutter and their entry index.
func chatFixture() ([]textLine, []string) {
	lines := []textLine{
		tl("you", 0, -1),
		tl("│ Can you plan", 2, 0),
		tl("│ a trip?", 2, 0),
		tl("", 0, -1),
		tl("  (✓ Bash) (⟳ Write)", 0, -1),
		tl("", 0, -1),
		tl("pluto", 0, -1),
		tl("│ Hello world", 2, 1),
		tl("│", 2, 1),
		tl("│ second para   ", 2, 1),
	}
	raws := []string{"Can you plan a trip?", "Hello **world**\n\nsecond para"}
	return lines, raws
}

func TestExtractWholeMessageGivesItAsWritten(t *testing.T) {
	lines, raws := chatFixture()
	s := selection{anchor: pos{6, 0}, head: pos{9, 40}}
	if got := extractText(lines, raws, s); got != "Hello **world**\n\nsecond para" {
		t.Fatalf("got %q", got)
	}
	s = selection{anchor: pos{7, 0}, head: pos{9, 0}, lineWise: true}
	if got := extractText(lines, raws, s); got != "Hello **world**\n\nsecond para" {
		t.Fatalf("line-wise whole message: got %q", got)
	}
}

func TestExtractPartialDropsGutterAndChrome(t *testing.T) {
	lines, raws := chatFixture()
	// From "plan" on line 1 to "Hello" on line 7: crosses chrome lines.
	s := selection{anchor: pos{1, 10}, head: pos{7, 6}}
	want := "plan\na trip?\n\nHello"
	if got := extractText(lines, raws, s); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// A selection that starts inside the gutter does not copy the bar.
	s = selection{anchor: pos{2, 0}, head: pos{2, 4}}
	if got := extractText(lines, raws, s); got != "a t" {
		t.Fatalf("got %q", got)
	}
	// Only chrome selected: nothing.
	s = selection{anchor: pos{4, 0}, head: pos{6, 3}}
	if got := extractText(lines, raws, s); got != "" {
		t.Fatalf("chrome only: got %q", got)
	}
}

func TestExtractTerminalLinesTrimsTrailingBlanks(t *testing.T) {
	lines := []textLine{tl("$ ls   ", 0, 0), tl("a  b   ", 0, 0), tl("", 0, 0), tl("$ ", 0, 0)}
	s := selection{anchor: pos{0, 0}, head: pos{3, 1}}
	if got := extractText(lines, nil, s); got != "$ ls\na  b\n\n$" {
		t.Fatalf("got %q", got)
	}
}
