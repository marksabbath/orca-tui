package theme

// Extra built-in themes, registered after the four originals from the mock.
//
// Terminal classics use the schemes' published palettes. Where a published
// value fails the readability tests (extra_test.go), the nearest color from the
// same palette is used, or a lightened one; each case is noted on the theme.
// Licenses (all for the color schemes; the values are reproduced here):
//
//   - Dracula: MIT, draculatheme.com
//   - Nord: MIT, nordtheme.com (Arctic Ice Studio)
//   - Solarized: MIT, ethanschoonover.com/solarized
//   - Tokyo Night: MIT, github.com/enkia/tokyo-night-vscode-theme
//   - One Dark: MIT, github.com/atom/atom (packages/one-dark-syntax)
//   - Monokai: Wimer Hazenberg, monokai.nl; the classic palette ships with
//     no license and is reused by most editors
//   - Rosé Pine: MIT, rosepinetheme.com
//   - Everforest: MIT, github.com/sainnhe/everforest
//   - Kanagawa: MIT, github.com/rebelot/kanagawa.nvim
//   - Catppuccin: MIT, catppuccin.com
//
// Hacker / retro and minimal themes are original to orca-tui, with generic
// names inspired by old terminals and screens.

// Theme groups, in picker order.
const (
	GroupOriginal = "Original"
	GroupClassic  = "Terminal classics"
	GroupRetro    = "Hacker & retro"
	GroupMinimal  = "Minimal"
)

// Groups lists the theme groups in picker order.
var Groups = []string{GroupOriginal, GroupClassic, GroupRetro, GroupMinimal}

// Info describes a built-in theme for the picker and the gallery.
type Info struct {
	Label   string
	Group   string
	Source  string
	License string
}

const originalSource = "docs/mock.html"

var originalInfo = map[string]Info{
	"amber":    {Label: "Amber", Group: GroupOriginal, Source: originalSource, License: "0BSD (orca-tui)"},
	"phosphor": {Label: "Phosphor", Group: GroupOriginal, Source: originalSource, License: "0BSD (orca-tui)"},
	"mocha":    {Label: "Catppuccin Mocha", Group: GroupOriginal, Source: "catppuccin.com", License: "MIT"},
	"gruvbox":  {Label: "Gruvbox", Group: GroupOriginal, Source: "github.com/morhetz/gruvbox", License: "MIT"},
}

type extra struct {
	info  Info
	theme Theme
}

const ours = "orca-tui (original)"

var extras = []extra{
	// ── Terminal classics ──────────────────────────────────────────────
	{Info{"Dracula", GroupClassic, "draculatheme.com", "MIT"}, Theme{
		Name: "dracula", Bg: "#282a36", Bg2: "#21222c", Fg: "#f8f8f2", Dim: "#6272a4", Faint: "#44475a",
		Acc: "#bd93f9", Acc2: "#50fa7b", Warn: "#ffb86c", Bad: "#ff5555", Ok: "#50fa7b", You: "#8be9fd", Sel: "#44475a",
		Border: BorderRounded,
	}},
	// Nord: dim is a lightened nord3 (#4c566a is 1.6:1 on nord0).
	{Info{"Nord", GroupClassic, "nordtheme.com", "MIT"}, Theme{
		Name: "nord", Bg: "#2e3440", Bg2: "#3b4252", Fg: "#d8dee9", Dim: "#7b88a1", Faint: "#4c566a",
		Acc: "#88c0d0", Acc2: "#a3be8c", Warn: "#ebcb8b", Bad: "#bf616a", Ok: "#a3be8c", You: "#81a1c1", Sel: "#434c5e",
		Border: BorderStraight,
	}},
	// Solarized Dark: fg is base1 and dim base00 (base0 / base01 fall short on base03).
	{Info{"Solarized Dark", GroupClassic, "ethanschoonover.com/solarized", "MIT"}, Theme{
		Name: "solarized-dark", Bg: "#002b36", Bg2: "#073642", Fg: "#93a1a1", Dim: "#657b83", Faint: "#2a4a52",
		Acc: "#cb4b16", Acc2: "#2aa198", Warn: "#b58900", Bad: "#dc322f", Ok: "#859900", You: "#268bd2", Sel: "#073642",
		Border: BorderStraight,
	}},
	// Solarized Light: fg is base01 darkened a notch (#586e75 is 4.4:1 on base2)
	// and dim is base00 (base1 falls short).
	{Info{"Solarized Light", GroupClassic, "ethanschoonover.com/solarized", "MIT"}, Theme{
		Name: "solarized-light", Bg: "#fdf6e3", Bg2: "#eee8d5", Fg: "#4f646b", Dim: "#657b83", Faint: "#d6cfb8",
		Acc: "#268bd2", Acc2: "#2aa198", Warn: "#b58900", Bad: "#dc322f", Ok: "#859900", You: "#6c71c4", Sel: "#eee8d5",
		Border: BorderStraight,
	}},
	{Info{"Tokyo Night", GroupClassic, "github.com/enkia/tokyo-night-vscode-theme", "MIT"}, Theme{
		Name: "tokyo-night", Bg: "#1a1b26", Bg2: "#16161e", Fg: "#c0caf5", Dim: "#737aa2", Faint: "#3b4261",
		Acc: "#7aa2f7", Acc2: "#bb9af7", Warn: "#e0af68", Bad: "#f7768e", Ok: "#9ece6a", You: "#7dcfff", Sel: "#283457",
		Border: BorderRounded,
	}},
	// One Dark: dim is One Dark Pro's comment gray (#5c6370 is 2.4:1).
	{Info{"One Dark", GroupClassic, "github.com/atom/atom (one-dark-syntax)", "MIT"}, Theme{
		Name: "one-dark", Bg: "#282c34", Bg2: "#21252b", Fg: "#abb2bf", Dim: "#7f848e", Faint: "#3e4451",
		Acc: "#61afef", Acc2: "#c678dd", Warn: "#e5c07b", Bad: "#e06c75", Ok: "#98c379", You: "#56b6c2", Sel: "#2c313c",
		Border: BorderRounded,
	}},
	// Monokai: dim is a lightened comment color (#75715e).
	{Info{"Monokai", GroupClassic, "monokai.nl (Wimer Hazenberg)", "no license (classic palette, widely reused)"}, Theme{
		Name: "monokai", Bg: "#272822", Bg2: "#1e1f1c", Fg: "#f8f8f2", Dim: "#8f8a72", Faint: "#49483e",
		Acc: "#f92672", Acc2: "#e6db74", Warn: "#fd971f", Bad: "#ff4060", Ok: "#a6e22e", You: "#66d9ef", Sel: "#3e3d32",
		Border: BorderStraight,
	}},
	// Rosé Pine has no green: ok is foam.
	{Info{"Rosé Pine", GroupClassic, "rosepinetheme.com", "MIT"}, Theme{
		Name: "rose-pine", Bg: "#191724", Bg2: "#1f1d2e", Fg: "#e0def4", Dim: "#908caa", Faint: "#403d52",
		Acc: "#ebbcba", Acc2: "#c4a7e7", Warn: "#f6c177", Bad: "#eb6f92", Ok: "#9ccfd8", You: "#31a3c8", Sel: "#26233a",
		Border: BorderRounded,
	}},
	{Info{"Everforest", GroupClassic, "github.com/sainnhe/everforest", "MIT"}, Theme{
		Name: "everforest", Bg: "#2d353b", Bg2: "#232a2e", Fg: "#d3c6aa", Dim: "#859289", Faint: "#475258",
		Acc: "#a7c080", Acc2: "#dbbc7f", Warn: "#e69875", Bad: "#e67e80", Ok: "#83c092", You: "#7fbbb3", Sel: "#3d484d",
		Border: BorderRounded,
	}},
	{Info{"Kanagawa", GroupClassic, "github.com/rebelot/kanagawa.nvim", "MIT"}, Theme{
		Name: "kanagawa", Bg: "#1f1f28", Bg2: "#16161d", Fg: "#dcd7ba", Dim: "#727169", Faint: "#363646",
		Acc: "#7e9cd8", Acc2: "#957fb8", Warn: "#ff9e3b", Bad: "#e46876", Ok: "#98bb6c", You: "#7fb4ca", Sel: "#223249",
		Border: BorderRounded,
	}},
	// Catppuccin Latte: warn is peach (yellow #df8e1d is 2.2:1 on base).
	{Info{"Catppuccin Latte", GroupClassic, "catppuccin.com", "MIT"}, Theme{
		Name: "catppuccin-latte", Bg: "#eff1f5", Bg2: "#e6e9ef", Fg: "#4c4f69", Dim: "#6c6f85", Faint: "#bcc0cc",
		Acc: "#8839ef", Acc2: "#179299", Warn: "#fe640b", Bad: "#d20f39", Ok: "#40a02b", You: "#1e66f5", Sel: "#dce0e8",
		Border: BorderRounded,
	}},

	// ── Hacker & retro ─────────────────────────────────────────────────
	// Code-green rain on pure black.
	{Info{"Green Rain", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "green-rain", Bg: "#000000", Bg2: "#041208", Fg: "#5cff7f", Dim: "#1f9a3e", Faint: "#0d3a18",
		Acc: "#00ff41", Acc2: "#c4ffd2", Warn: "#f2ff3a", Bad: "#ff3b3b", Ok: "#00c8ff", You: "#b6ffc7", Sel: "#0a2a12",
		Border: BorderASCII,
	}},
	// Block-mode mainframe terminal: green fields, turquoise and white highlights.
	{Info{"Mainframe", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "mainframe", Bg: "#000000", Bg2: "#0a100a", Fg: "#33e633", Dim: "#2f9a5a", Faint: "#1a3a1a",
		Acc: "#40ffff", Acc2: "#ffffff", Warn: "#ffff40", Bad: "#ff4060", Ok: "#a0ffa0", You: "#7aa0ff", Sel: "#103010",
		Border: BorderASCII,
	}},
	// White phosphor glass terminal.
	{Info{"White Phosphor", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "white-phosphor", Bg: "#0c0c0c", Bg2: "#161616", Fg: "#e6e6dc", Dim: "#8a8a82", Faint: "#34342f",
		Acc: "#ffffff", Acc2: "#c7d0d8", Warn: "#ffd75f", Bad: "#ff6b6b", Ok: "#8fdc8f", You: "#a8c4ff", Sel: "#262624",
		Border: BorderASCII,
	}},
	// Warm monochrome amber CRT (the original Amber is a dark theme with amber accents).
	{Info{"Amber CRT", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "amber-crt", Bg: "#140b00", Bg2: "#1e1200", Fg: "#ffb000", Dim: "#a06c00", Faint: "#3d2600",
		Acc: "#ffcc33", Acc2: "#ffe0a0", Warn: "#fff27a", Bad: "#ff4466", Ok: "#b8e05a", You: "#ffd8a8", Sel: "#2e1c00",
		Border: BorderASCII,
	}},
	// Red alert console.
	{Info{"Red Alert", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "red-alert", Bg: "#0d0000", Bg2: "#180404", Fg: "#ffb8b0", Dim: "#b84a4a", Faint: "#401010",
		Acc: "#ff3030", Acc2: "#ff8c42", Warn: "#ffd23f", Bad: "#ff2020", Ok: "#7dff7a", You: "#ffd6e8", Sel: "#2c0a0a",
		Border: BorderThick,
	}},
	// Magenta and cyan neon on near-black.
	{Info{"Cyber Neon", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "cyber-neon", Bg: "#0a0612", Bg2: "#120a1f", Fg: "#e2e6ff", Dim: "#8a80b4", Faint: "#2a1f45",
		Acc: "#ff2bd6", Acc2: "#00f0ff", Warn: "#fcee0a", Bad: "#ff3860", Ok: "#39ff88", You: "#00f0ff", Sel: "#22143c",
		Border: BorderDouble,
	}},
	// Purple night, pink sun.
	{Info{"Synthwave", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "synthwave", Bg: "#1b1035", Bg2: "#241547", Fg: "#f4e9ff", Dim: "#9d86c9", Faint: "#3b2a66",
		Acc: "#ff4fd8", Acc2: "#c792ff", Warn: "#ffcc4d", Bad: "#ff4f6d", Ok: "#72f1b8", You: "#36f9f6", Sel: "#33205e",
		Border: BorderDouble,
	}},
	// Blue BASIC screen of 8-bit home computers.
	{Info{"Retro Blue", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "retro-blue", Bg: "#1d1f7a", Bg2: "#262a94", Fg: "#d4d6ff", Dim: "#9498e6", Faint: "#3f44b4",
		Acc: "#ffffff", Acc2: "#7ef0ff", Warn: "#ffe066", Bad: "#ff9090", Ok: "#8cff8c", You: "#ffc8ff", Sel: "#363bab",
		Border: BorderDouble,
	}},
	// Wrist-computer green from a post-apocalyptic wasteland.
	{Info{"Wasteland", GroupRetro, ours, "0BSD (orca-tui)"}, Theme{
		Name: "wasteland", Bg: "#0b1608", Bg2: "#122110", Fg: "#9ff27a", Dim: "#5f9a48", Faint: "#24401c",
		Acc: "#5aff3c", Acc2: "#e0ffb0", Warn: "#ffd84a", Bad: "#ff6a4a", Ok: "#40e0c0", You: "#e8ffcc", Sel: "#1c3318",
		Border: BorderASCII,
	}},

	// ── Minimal ────────────────────────────────────────────────────────
	{Info{"Mono Gray", GroupMinimal, ours, "0BSD (orca-tui)"}, Theme{
		Name: "mono-gray", Bg: "#1c1c1c", Bg2: "#242424", Fg: "#d0d0d0", Dim: "#8a8a8a", Faint: "#3a3a3a",
		Acc: "#ffffff", Acc2: "#b8b8b8", Warn: "#d9c27a", Bad: "#e08080", Ok: "#8cc08c", You: "#a8b8c8", Sel: "#323232",
		Border: BorderStraight,
	}},
	// Black and white, WCAG AAA for text, accent and dim.
	{Info{"High Contrast", GroupMinimal, ours, "0BSD (orca-tui)"}, Theme{
		Name: "high-contrast", Bg: "#000000", Bg2: "#141414", Fg: "#ffffff", Dim: "#c8c8c8", Faint: "#808080",
		Acc: "#ffff00", Acc2: "#00ffff", Warn: "#ff9f1a", Bad: "#ff6060", Ok: "#00ff66", You: "#80d0ff", Sel: "#1f3a7a",
		Border: BorderThick,
	}},
	// Low light: dim, warm, no bright blues.
	{Info{"Night", GroupMinimal, ours, "0BSD (orca-tui)"}, Theme{
		Name: "night", Bg: "#0f1012", Bg2: "#15161a", Fg: "#a39d90", Dim: "#6e695f", Faint: "#26272b",
		Acc: "#c08a5a", Acc2: "#a8a070", Warn: "#cfa950", Bad: "#c86a62", Ok: "#7fa860", You: "#b8a8c0", Sel: "#1f2024",
		Border: BorderRounded,
	}},
}

var extraAliases = map[string]string{
	"latte": "catppuccin-latte", "catppuccin_latte": "catppuccin-latte",
	"tokyonight": "tokyo-night", "tokyo_night": "tokyo-night",
	"onedark": "one-dark", "one_dark": "one-dark",
	"rosepine": "rose-pine", "rose_pine": "rose-pine", "rosé-pine": "rose-pine",
	"solarized_dark": "solarized-dark", "solarized_light": "solarized-light",
	"bw": "high-contrast", "hc": "high-contrast", "mono": "mono-gray",
}

func init() {
	for _, e := range extras {
		Labels[e.theme.Name] = e.info.Label
	}
	for a, n := range extraAliases {
		aliases[a] = n
	}
}

func extraThemes() []Theme {
	out := make([]Theme, len(extras))
	for i, e := range extras {
		out[i] = e.theme
	}
	return out
}

// InfoFor returns the group, display name, source and license of a built-in.
func InfoFor(name string) (Info, bool) {
	if i, ok := originalInfo[name]; ok {
		return i, true
	}
	for _, e := range extras {
		if e.theme.Name == name {
			return e.info, true
		}
	}
	return Info{}, false
}
