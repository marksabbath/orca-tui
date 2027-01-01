package theme

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestEveryBuiltinHasAValidBorderStyle(t *testing.T) {
	for _, th := range Builtins() {
		if _, ok := ParseBorder(string(th.Border)); !ok || th.Border == "" {
			t.Errorf("%s: border %q is not one of %v", th.Name, th.Border, Borders())
		}
	}
}

func TestBorderStylesFitTheirThemes(t *testing.T) {
	want := map[string]Border{
		"amber": BorderRounded, "green-rain": BorderASCII, "wasteland": BorderASCII,
		"retro-blue": BorderDouble, "high-contrast": BorderThick, "nord": BorderStraight,
	}
	for name, b := range want {
		th, _ := Resolve(name, nil)
		if th.Border != b {
			t.Errorf("%s: border %q, want %q", name, th.Border, b)
		}
	}
	used := map[Border]bool{}
	for _, th := range Builtins() {
		used[th.Border] = true
	}
	for _, b := range Borders() {
		if !used[b] {
			t.Errorf("no built-in theme uses %q", b)
		}
	}
}

func TestGlyphsHaveTheSameWidthInEveryStyle(t *testing.T) {
	ref := BorderRounded.Glyphs()
	for _, b := range Borders() {
		g := b.Glyphs()
		for i, pair := range [][2]string{
			{g.TopLeft, ref.TopLeft}, {g.TopRight, ref.TopRight}, {g.BottomLeft, ref.BottomLeft},
			{g.BottomRight, ref.BottomRight}, {g.Horizontal, ref.Horizontal}, {g.Vertical, ref.Vertical},
			{g.Rule, ref.Rule}, {g.Dotted, ref.Dotted}, {g.Branch, ref.Branch}, {g.LastBranch, ref.LastBranch},
			{g.Bar, ref.Bar}, {g.Ask, ref.Ask}, {g.Meter, ref.Meter}, {g.MeterEmpty, ref.MeterEmpty},
		} {
			if pair[0] == "" || ansi.StringWidth(pair[0]) != ansi.StringWidth(pair[1]) {
				t.Errorf("%s glyph %d: %q is %d cells, %q is %d", b, i, pair[0], ansi.StringWidth(pair[0]), pair[1], ansi.StringWidth(pair[1]))
			}
		}
	}
}

func TestASCIIGlyphsArePlainASCII(t *testing.T) {
	g := BorderASCII.Glyphs()
	all := strings.Join([]string{g.TopLeft, g.TopRight, g.BottomLeft, g.BottomRight, g.Horizontal, g.Vertical,
		g.Rule, g.Dotted, g.Branch, g.LastBranch, g.Bar, g.Ask, g.Meter, g.MeterEmpty, g.TableRow, g.TableColumn, g.TableCross}, "")
	for _, r := range all {
		if r >= utf8.RuneSelf {
			t.Fatalf("non-ASCII glyph %q", r)
		}
	}
}

func TestEmptyBorderMeansRounded(t *testing.T) {
	if (Theme{}).Glyphs() != BorderRounded.Glyphs() {
		t.Fatal("a theme without a border style draws rounded borders")
	}
}

func TestCustomThemeBorder(t *testing.T) {
	custom := map[string]Custom{
		"a": {Base: "green-rain"},                   // inherits ascii
		"b": {Base: "green-rain", Border: "double"}, // overrides
		"c": {Base: "nord", Border: "zigzag"},       // unknown: base's style
		"d": {Border: "THICK"},                      // case-insensitive
	}
	for name, want := range map[string]Border{"a": BorderASCII, "b": BorderDouble, "c": BorderStraight, "d": BorderThick} {
		th, err := Resolve(name, custom)
		if err != nil {
			t.Fatalf("%s: an unknown border must not reject the theme: %v", name, err)
		}
		if th.Border != want {
			t.Errorf("%s: border %q, want %q", name, th.Border, want)
		}
	}
	problems := CheckCustom(custom)
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "zigzag") || !strings.Contains(problems[0].Error(), `"c"`) {
		t.Fatalf("problems = %v", problems)
	}
}

func TestGalleryShowsEachThemesBorder(t *testing.T) {
	html := GalleryHTML()
	for _, th := range Builtins() {
		if !strings.Contains(html, `data-theme="`+th.Name+`" data-border="`+string(th.Border)+`"`) {
			t.Errorf("gallery card for %s does not show border %q", th.Name, th.Border)
		}
	}
}
