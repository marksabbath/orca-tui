package theme

import (
	"math"
	"testing"
)

func TestContrastRatioKnownValues(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"#000000", "#ffffff", 21},
		{"#ffffff", "#000000", 21},
		{"#777777", "#777777", 1},
		{"#767676", "#ffffff", 4.54},
	}
	for _, c := range cases {
		if got := contrastRatio(c.a, c.b); math.Abs(got-c.want) > 0.01 {
			t.Errorf("contrastRatio(%s, %s) = %.3f, want %.2f", c.a, c.b, got, c.want)
		}
	}
}

func TestDeltaEKnownValues(t *testing.T) {
	if d := deltaE("#ff0000", "#ff0000"); d != 0 {
		t.Errorf("same color: %f", d)
	}
	// Black to white is 100 in CIE76 (L* goes 0 → 100, a* b* stay 0).
	if d := deltaE("#000000", "#ffffff"); math.Abs(d-100) > 0.1 {
		t.Errorf("black/white = %f, want 100", d)
	}
	if d := deltaE("#ff0000", "#00ff00"); d < 100 {
		t.Errorf("red/green = %f, want > 100", d)
	}
}

func TestLightByBackground(t *testing.T) {
	for _, n := range []string{"solarized-light", "catppuccin-latte"} {
		th, _ := Resolve(n, nil)
		if !th.Light() {
			t.Errorf("%s should be light", n)
		}
	}
	for _, th := range Builtins() {
		if th.Name != "solarized-light" && th.Name != "catppuccin-latte" && th.Light() {
			t.Errorf("%s should be dark", th.Name)
		}
	}
}
