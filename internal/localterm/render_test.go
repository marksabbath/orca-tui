package localterm

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func emu(t *testing.T, cols, rows int, out string) *cvt.Emulator {
	t.Helper()
	e := cvt.NewEmulator(cols, rows)
	e.SetScrollbackSize(100)
	go func() { // replies to queries go here; nobody reads them
		buf := make([]byte, 256)
		for {
			if _, err := e.Read(buf); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { _ = e.Close() })
	if _, err := e.WriteString(out); err != nil {
		t.Fatal(err)
	}
	return e
}

// runs splits a rendered line into (SGR params, text) pairs.
func runs(line string) [][2]string {
	var out [][2]string
	for line != "" {
		if !strings.HasPrefix(line, "\x1b[") {
			i := strings.Index(line, "\x1b[")
			if i < 0 {
				i = len(line)
			}
			out = append(out, [2]string{"", line[:i]})
			line = line[i:]
			continue
		}
		end := strings.IndexByte(line, 'm')
		params := line[2:end]
		line = line[end+1:]
		i := strings.Index(line, "\x1b[")
		if i < 0 {
			i = len(line)
		}
		if params != "0" {
			out = append(out, [2]string{params, line[:i]})
		}
		line = line[i:]
	}
	return out
}

func paramsOf(t *testing.T, line, text string) string {
	t.Helper()
	for _, r := range runs(line) {
		if strings.Contains(r[1], text) {
			return r[0]
		}
	}
	t.Fatalf("%q not found in %q", text, line)
	return ""
}

func TestRenderDefaultCellsUseThePalette(t *testing.T) {
	e := emu(t, 10, 2, "hi")
	r := renderEmu(e, View{Palette: truecolor})
	if len(r.Lines) != 2 || len(r.Plain) != 2 {
		t.Fatalf("want 2 rows, got %d/%d", len(r.Lines), len(r.Plain))
	}
	p := paramsOf(t, r.Lines[0], "hi")
	if !strings.Contains(p, "38;2;238;238;238") || !strings.Contains(p, "48;2;16;16;16") {
		t.Fatalf("default colors should be the palette's: %q", p)
	}
	if r.Plain[0] != "hi        " || ansi.StringWidth(r.Lines[1]) != 10 {
		t.Fatalf("rows must fill the width: %q / %d", r.Plain[0], ansi.StringWidth(r.Lines[1]))
	}
}

func TestRenderColorsAndAttributes(t *testing.T) {
	out := "\x1b[31mA\x1b[0m\x1b[94mB\x1b[0m\x1b[38;5;200mC\x1b[0m\x1b[38;2;1;2;3mD\x1b[0m" +
		"\x1b[1mE\x1b[0m\x1b[3mF\x1b[0m\x1b[4mG\x1b[0m\x1b[7mH\x1b[0m\x1b[9mI\x1b[0m\x1b[2mJ\x1b[0m\x1b[42mK\x1b[0m"
	e := emu(t, 20, 1, out)
	l := renderEmu(e, View{Palette: truecolor}).Lines[0]
	for text, want := range map[string]string{
		"A": "31", "B": "94", "C": "38;5;200", "D": "38;2;1;2;3",
		"E": "1", "F": "3", "G": "4", "H": "7", "I": "9", "J": "2", "K": "42",
	} {
		p := ";" + paramsOf(t, l, text) + ";"
		if !strings.Contains(p, ";"+want+";") {
			t.Errorf("%s: params %q lack %q", text, p, want)
		}
	}
}

func TestRenderDegradesColorsToTheProfile(t *testing.T) {
	e := emu(t, 10, 1, "\x1b[38;2;250;10;10mR\x1b[0m\x1b[38;5;200mC\x1b[0m")
	l := renderEmu(e, View{Palette: Palette{Fg: "#eeeeee", Bg: "#101010", Profile: termenv.ANSI}}).Lines[0]
	for _, text := range []string{"R", "C"} {
		p := paramsOf(t, l, text)
		if strings.Contains(p, "38;2") || strings.Contains(p, "38;5") {
			t.Fatalf("16-color profile got %q", p)
		}
	}
	l = renderEmu(e, View{Palette: Palette{Fg: "#eeeeee", Bg: "#101010", Profile: termenv.Ascii}}).Lines[0]
	if strings.Contains(l, "38;") || strings.Contains(l, "48;") || strings.Contains(l, "[31") {
		t.Fatalf("no-color profile got colors: %q", l)
	}
}

func TestRenderWideCharactersKeepTheGrid(t *testing.T) {
	e := emu(t, 8, 1, "日本x")
	r := renderEmu(e, View{Palette: truecolor})
	if ansi.StringWidth(r.Plain[0]) != 8 || !strings.HasPrefix(r.Plain[0], "日本x") {
		t.Fatalf("plain = %q (width %d)", r.Plain[0], ansi.StringWidth(r.Plain[0]))
	}
	if ansi.StringWidth(r.Lines[0]) != 8 {
		t.Fatalf("styled width = %d", ansi.StringWidth(r.Lines[0]))
	}
}

func TestRenderCursor(t *testing.T) {
	e := emu(t, 6, 2, "ab")
	l := renderEmu(e, View{Palette: truecolor, Cursor: true}).Lines[0]
	if p := paramsOf(t, l[strings.Index(l, "b")+1:], " "); !strings.Contains(";"+p+";", ";7;") {
		t.Fatalf("cursor cell should be reversed: %q", l)
	}
	if l := renderEmu(e, View{Palette: truecolor}).Lines[0]; strings.Contains(l, ";7m") || strings.Contains(l, "[7;") {
		t.Fatalf("no cursor asked, none drawn: %q", l)
	}
	_, _ = e.WriteString("\x1b[?25l") // hidden by the program
	if l := renderEmu(e, View{Palette: truecolor, Cursor: true}).Lines[0]; strings.Contains(l, ";7m") || strings.Contains(l, "[7;") {
		t.Fatalf("hidden cursor drawn: %q", l)
	}
}

func TestRenderScrollbackOffset(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "line%02d\r\n", i)
	}
	e := emu(t, 10, 5, b.String())
	r := renderEmu(e, View{Palette: truecolor})
	if r.Scrollback != 26 || !strings.HasPrefix(r.Plain[3], "line30") {
		t.Fatalf("bottom: sb=%d %q", r.Scrollback, r.Plain)
	}
	r = renderEmu(e, View{Palette: truecolor, Offset: 10})
	if r.Offset != 10 || !strings.HasPrefix(r.Plain[0], "line17") || !strings.HasPrefix(r.Plain[4], "line21") {
		t.Fatalf("offset 10: %q", r.Plain)
	}
	r = renderEmu(e, View{Palette: truecolor, Offset: 999})
	if r.Offset != 26 || !strings.HasPrefix(r.Plain[0], "line01") {
		t.Fatalf("offset clamps to the scrollback: %d %q", r.Offset, r.Plain)
	}
	// The alternate screen has no scrollback.
	_, _ = e.WriteString("\x1b[?1049hALT")
	r = renderEmu(e, View{Palette: truecolor, Offset: 5})
	if r.Offset != 0 || !strings.HasPrefix(r.Plain[0], "ALT") {
		t.Fatalf("alt screen: %d %q", r.Offset, r.Plain)
	}
}

func TestSafeContent(t *testing.T) {
	for in, want := range map[string]string{
		"a": "a", "日": "日", "e\u0301": "e\u0301", "\x1b": "", "\u009b": "", "\u202e": "", "\x07": "", "a\x1b]": "",
	} {
		if got := safeContent(in); got != want {
			t.Errorf("safeContent(%q) = %q, want %q", in, got, want)
		}
	}
}
