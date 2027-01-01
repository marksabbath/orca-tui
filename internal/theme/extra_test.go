package theme

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var kebab = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func fields(th Theme) map[string]string {
	return map[string]string{
		"bg": th.Bg, "bg2": th.Bg2, "fg": th.Fg, "dim": th.Dim, "faint": th.Faint, "acc": th.Acc,
		"acc2": th.Acc2, "warn": th.Warn, "bad": th.Bad, "ok": th.Ok, "you": th.You, "sel": th.Sel,
	}
}

func TestBuiltinsKeepTheOriginalsFirstThenGroupsInOrder(t *testing.T) {
	all := Builtins()
	if len(all) < 4+16 {
		t.Fatalf("want at least 16 new themes, have %d in total", len(all))
	}
	for i, want := range []string{"amber", "phosphor", "mocha", "gruvbox"} {
		if all[i].Name != want {
			t.Fatalf("builtin %d = %q, want %q", i, all[i].Name, want)
		}
	}
	order := map[string]int{}
	for i, g := range Groups {
		order[g] = i
	}
	if len(Groups) != 4 || Groups[0] != GroupOriginal {
		t.Fatalf("Groups = %v", Groups)
	}
	last := 0
	count := map[string]int{}
	for _, th := range all {
		info, ok := InfoFor(th.Name)
		if !ok {
			t.Fatalf("%s has no Info", th.Name)
		}
		g, known := order[info.Group]
		if !known {
			t.Fatalf("%s: unknown group %q", th.Name, info.Group)
		}
		if g < last {
			t.Fatalf("%s (group %q) is out of group order", th.Name, info.Group)
		}
		last = g
		count[info.Group]++
	}
	if count[GroupOriginal] != 4 || count[GroupClassic] < 8 || count[GroupRetro] < 6 || count[GroupMinimal] < 2 {
		t.Fatalf("group sizes = %v", count)
	}
}

func TestClassicGroupHasLightThemes(t *testing.T) {
	light := 0
	for _, th := range Builtins() {
		info, _ := InfoFor(th.Name)
		if info.Group == GroupClassic && luminance(th.Bg) > 0.5 {
			light++
		}
	}
	if light < 2 || light > 3 {
		t.Fatalf("want 2–3 light classics, have %d", light)
	}
}

func TestEveryBuiltinIsComplete(t *testing.T) {
	names, labels := map[string]bool{}, map[string]bool{}
	for _, th := range Builtins() {
		if !kebab.MatchString(th.Name) {
			t.Errorf("%q is not a kebab-case id", th.Name)
		}
		if names[th.Name] {
			t.Errorf("duplicate id %q", th.Name)
		}
		names[th.Name] = true
		for k, v := range fields(th) {
			if !hexColor.MatchString(v) || v != strings.ToLower(v) {
				t.Errorf("%s.%s = %q, want lowercase #rrggbb", th.Name, k, v)
			}
		}
		l := th.Label()
		if _, ok := Labels[th.Name]; !ok {
			t.Errorf("%s has no entry in Labels", th.Name)
		}
		if labels[l] {
			t.Errorf("duplicate display name %q", l)
		}
		labels[l] = true
		// The picker gives the name a 20-cell column; keep one cell of gap.
		if utf8.RuneCountInString(l) > 19 {
			t.Errorf("%s: display name %q is longer than 19 cells", th.Name, l)
		}
		info, _ := InfoFor(th.Name)
		if info.Source == "" || info.License == "" {
			t.Errorf("%s: missing source or license: %+v", th.Name, info)
		}
	}
}

func TestEveryBuiltinResolvesAndWorksAsCustomBase(t *testing.T) {
	for _, th := range Builtins() {
		got, err := Resolve(th.Name, nil)
		if err != nil || got != th {
			t.Errorf("Resolve(%q) = %+v, %v", th.Name, got, err)
		}
		c, err := Resolve("mine", map[string]Custom{"mine": {Base: th.Name, Acc: "#123456"}})
		if err != nil || c.Bg != th.Bg || c.Acc != "#123456" {
			t.Errorf("custom with base %q: %+v, %v", th.Name, c, err)
		}
	}
}

func TestNewAliasesResolve(t *testing.T) {
	for alias, want := range map[string]string{
		"latte": "catppuccin-latte", "tokyonight": "tokyo-night", "onedark": "one-dark",
		"rosepine": "rose-pine", "Dracula": "dracula", "bw": "high-contrast",
	} {
		th, err := Resolve(alias, nil)
		if err != nil || th.Name != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", alias, th.Name, err, want)
		}
	}
}

type contrastCheck struct {
	what   string
	fg, bg string
	min    float64
}

func TestEveryBuiltinIsReadable(t *testing.T) {
	for _, th := range Builtins() {
		minFg := 4.5
		if th.Name == "high-contrast" {
			minFg = 7
		}
		checks := []contrastCheck{
			{"fg on bg", th.Fg, th.Bg, minFg},
			{"fg on bg2", th.Fg, th.Bg2, minFg},
			{"fg on sel", th.Fg, th.Sel, minFg},
			{"dim on bg", th.Dim, th.Bg, 3},
			{"acc on bg", th.Acc, th.Bg, 3},
			{"you on bg", th.You, th.Bg, 3},
			{"ok on bg", th.Ok, th.Bg, 2.5},
			{"warn on bg", th.Warn, th.Bg, 2.5},
			{"bad on bg", th.Bad, th.Bg, 2.5},
		}
		if th.Name == "high-contrast" {
			checks = append(checks,
				contrastCheck{"dim on bg (AAA)", th.Dim, th.Bg, 7},
				contrastCheck{"acc on bg (AAA)", th.Acc, th.Bg, 7})
		}
		for _, c := range checks {
			if r := contrastRatio(c.fg, c.bg); r < c.min {
				t.Errorf("%s: %s = %.2f:1, want ≥ %.1f:1", th.Name, c.what, r, c.min)
			}
		}
	}
}

func TestStatusColorsAreDistinguishable(t *testing.T) {
	const min = 20.0 // CIE76 ΔE; ~2.3 is a just-noticeable difference
	for _, th := range Builtins() {
		pairs := [][3]string{
			{"ok/warn", th.Ok, th.Warn}, {"ok/bad", th.Ok, th.Bad}, {"warn/bad", th.Warn, th.Bad},
			{"ok/fg", th.Ok, th.Fg}, {"warn/fg", th.Warn, th.Fg}, {"bad/fg", th.Bad, th.Fg},
		}
		for _, p := range pairs {
			if d := deltaE(p[1], p[2]); d < min {
				t.Errorf("%s: %s ΔE = %.1f, want ≥ %.0f", th.Name, p[0], d, min)
			}
		}
	}
}

// The project's own palettes carry the project's license (LICENSE, 0BSD).
func TestOwnThemesCarryTheProjectLicense(t *testing.T) {
	for _, th := range Builtins() {
		info, _ := InfoFor(th.Name)
		if info.Source != ours && info.Source != originalSource {
			continue
		}
		if info.License != "0BSD (orca-tui)" {
			t.Errorf("%s: license %q, want the project's (0BSD)", th.Name, info.License)
		}
	}
}
