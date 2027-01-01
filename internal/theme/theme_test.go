package theme

import "testing"

func TestBuiltinsMatchTheMockPalettes(t *testing.T) {
	names := []string{}
	for _, th := range Builtins() {
		names = append(names, th.Name)
	}
	want := []string{"amber", "phosphor", "mocha", "gruvbox"}
	for i := range want {
		if i >= len(names) || names[i] != want[i] {
			t.Fatalf("builtins = %v, want %v", names, want)
		}
	}
	amber, _ := Resolve("amber", nil)
	if amber.Bg != "#0b0e14" || amber.Acc != "#f5a742" || amber.You != "#73b8ff" || amber.Sel != "#1a2130" {
		t.Fatalf("amber palette wrong: %+v", amber)
	}
	ph, _ := Resolve("phosphor", nil)
	// Phosphor does not override bad/ok in the mock: they inherit amber's.
	if ph.Acc != "#39ff6a" || ph.Warn != "#e6ff4a" || ph.Bad != "#f07178" || ph.Ok != "#7fd962" {
		t.Fatalf("phosphor palette wrong: %+v", ph)
	}
	mo, _ := Resolve("mocha", nil)
	if mo.Bg != "#1e1e2e" || mo.Acc != "#cba6f7" || mo.Bad != "#f38ba8" {
		t.Fatalf("mocha palette wrong: %+v", mo)
	}
	gr, _ := Resolve("gruvbox", nil)
	if gr.Bg != "#1d2021" || gr.Acc != "#fe8019" || gr.Warn != "#fabd2f" {
		t.Fatalf("gruvbox palette wrong: %+v", gr)
	}
}

func TestResolveAcceptsAliases(t *testing.T) {
	for alias, want := range map[string]string{"catppuccin": "mocha", "catppuccin-mocha": "mocha", "gruv": "gruvbox", "Amber": "amber", "": "amber"} {
		th, err := Resolve(alias, nil)
		if err != nil || th.Name != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", alias, th.Name, err, want)
		}
	}
}

func TestUnknownThemeFallsBackToAmberWithError(t *testing.T) {
	th, err := Resolve("solarized", nil)
	if err == nil || th.Name != "amber" {
		t.Fatalf("got %q, %v", th.Name, err)
	}
}

func TestCustomThemeInheritsFromBase(t *testing.T) {
	custom := map[string]Custom{"night": {Base: "gruvbox", Acc: "#ff00aa"}}
	th, err := Resolve("night", custom)
	if err != nil {
		t.Fatal(err)
	}
	if th.Name != "night" || th.Acc != "#ff00aa" || th.Bg != "#1d2021" {
		t.Fatalf("custom theme: %+v", th)
	}
}

func TestCustomThemeWithoutBaseInheritsAmber(t *testing.T) {
	th, err := Resolve("x", map[string]Custom{"x": {Bg: "#000000"}})
	if err != nil || th.Bg != "#000000" || th.Acc != "#f5a742" {
		t.Fatalf("got %+v %v", th, err)
	}
}

func TestCustomThemeRejectsBadColors(t *testing.T) {
	_, err := Resolve("x", map[string]Custom{"x": {Acc: "orange"}})
	if err == nil {
		t.Fatal("want error for a non-hex color")
	}
}

func TestAllListsBuiltinsThenCustomsSorted(t *testing.T) {
	all := All(map[string]Custom{"zeta": {}, "alpha": {}})
	n := len(Builtins())
	if len(all) != n+2 || all[n].Name != "alpha" || all[n+1].Name != "zeta" {
		names := []string{}
		for _, a := range all {
			names = append(names, a.Name)
		}
		t.Fatalf("All = %v", names)
	}
}
