package links

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func urls(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.URL)
	}
	return out
}

func TestFindBareURLs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"see https://youtu.be/abc123?t=42 now", []string{"https://youtu.be/abc123?t=42"}},
		{"end of sentence https://example.com/a.", []string{"https://example.com/a"}},
		{"list: https://a.io, https://b.io; done!", []string{"https://a.io", "https://b.io"}},
		{"wiki https://en.wikipedia.org/wiki/Go_(programming_language).", []string{"https://en.wikipedia.org/wiki/Go_(programming_language)"}},
		{"(see https://example.com/x)", []string{"https://example.com/x"}},
		{"[the video](https://youtu.be/abc)", []string{"https://youtu.be/abc"}},
		{"<https://example.com/q?a=1&b=2>", []string{"https://example.com/q?a=1&b=2"}},
		{"mail mailto:me@example.com please", []string{"mailto:me@example.com"}},
		{"http://localhost:8080/path?x=1#frag", []string{"http://localhost:8080/path?x=1#frag"}},
		{"\"https://quoted.example\"", []string{"https://quoted.example"}},
		{"no links here, just http: and https:// alone", nil},
		{"ftp://old.example.com is not offered", nil},
	}
	for _, c := range cases {
		if got := urls(Find(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFindReportsByteOffsets(t *testing.T) {
	s := "é https://x.io/ü ok"
	ms := Find(s)
	if len(ms) != 1 || s[ms[0].Start:ms[0].End] != "https://x.io/ü" {
		t.Fatalf("offsets %+v", ms)
	}
}

func TestMarkdownLinks(t *testing.T) {
	in := "Watch [the video](https://youtu.be/abc?t=1) or [docs](https://go.dev/doc/) but not ![img](https://x/i.png)."
	got := Markdown(in)
	want := []MDLink{{Text: "the video", URL: "https://youtu.be/abc?t=1"}, {Text: "docs", URL: "https://go.dev/doc/"}}
	if len(got) != 2 || got[0].Text != want[0].Text || got[0].URL != want[0].URL || got[1].Text != want[1].Text || got[1].URL != want[1].URL {
		t.Fatalf("Markdown = %+v", got)
	}
	// Parentheses inside the target, as in Wikipedia URLs.
	got = Markdown("[Go](https://en.wikipedia.org/wiki/Go_(programming_language))")
	if len(got) != 1 || got[0].URL != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Fatalf("paren target = %+v", got)
	}
}

func TestInlineMarkdownLinksKeepsTextOnly(t *testing.T) {
	out, ls := InlineMarkdownLinks("Watch [the video](https://youtu.be/abc) now, ![i](https://x/i.png) stays.")
	if out != "Watch the video now, ![i](https://x/i.png) stays." {
		t.Fatalf("out = %q", out)
	}
	if len(ls) != 1 || ls[0].Text != "the video" || ls[0].URL != "https://youtu.be/abc" {
		t.Fatalf("links = %+v", ls)
	}
}

func TestAllowed(t *testing.T) {
	for _, u := range []string{"https://a.io", "http://a.io/x", "mailto:me@a.io", "HTTPS://A.IO"} {
		if !Allowed(u) {
			t.Errorf("%q should be allowed", u)
		}
	}
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "ssh://h", "-a", "https://", "", "open -a Calculator"} {
		if Allowed(u) {
			t.Errorf("%q must be refused", u)
		}
	}
}

func TestOSC8(t *testing.T) {
	got := OSC8("https://a.io/x", "text")
	if got != "\x1b]8;;https://a.io/x\x1b\\text\x1b]8;;\x1b\\" {
		t.Fatalf("OSC8 = %q", got)
	}
}

func TestLabel(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=1": "www.youtube.com",
		"mailto:me@a.io":                    "mail to me@a.io",
	}
	for in, want := range cases {
		if got := Label(in); got != want {
			t.Errorf("Label(%q) = %q, want %q", in, got, want)
		}
	}
}

type fakeRun struct {
	name string
	args []string
	err  error
}

func (f *fakeRun) run(name string, args ...string) error {
	f.name, f.args = name, args
	return f.err
}

func TestOpenerExecsOpenWithURLArgument(t *testing.T) {
	f := &fakeRun{}
	o := &ExecOpener{Run: f.run, goos: "darwin"}
	if err := o.Open("https://youtu.be/abc?t=1&x=$(id)"); err != nil {
		t.Fatal(err)
	}
	if f.name != "open" || !reflect.DeepEqual(f.args, []string{"https://youtu.be/abc?t=1&x=$(id)"}) {
		t.Fatalf("ran %q %q", f.name, f.args)
	}
}

func TestOpenerUsesXdgOpenOffMacOS(t *testing.T) {
	for _, goos := range []string{"linux", "freebsd"} {
		f := &fakeRun{}
		o := &ExecOpener{Run: f.run, goos: goos}
		if err := o.Open("mailto:me@example.com"); err != nil {
			t.Fatal(err)
		}
		if f.name != "xdg-open" || !reflect.DeepEqual(f.args, []string{"mailto:me@example.com"}) {
			t.Fatalf("%s: ran %q %q", goos, f.name, f.args)
		}
		f.err = errors.New("exit status 3")
		if err := o.Open("https://a.io"); err == nil || !strings.Contains(err.Error(), "xdg-open") {
			t.Fatalf("%s: error %v should name xdg-open", goos, err)
		}
	}
}

func TestOpenerRefusesOtherSchemesWithoutRunning(t *testing.T) {
	f := &fakeRun{}
	o := &ExecOpener{Run: f.run}
	if err := o.Open("file:///Applications/Calculator.app"); err == nil {
		t.Fatal("file: must be refused")
	}
	if f.name != "" {
		t.Fatal("nothing may run for a refused URL")
	}
	f.err = errors.New("open: failed")
	if err := o.Open("https://a.io"); err == nil {
		t.Fatal("runner errors surface")
	}
}

func TestSupportsHyperlinks(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	yes := [][]string{
		{"TERM_PROGRAM", "iTerm.app"}, {"TERM_PROGRAM", "WezTerm"}, {"TERM_PROGRAM", "ghostty"},
		{"TERM", "xterm-kitty"}, {"KITTY_WINDOW_ID", "1"}, {"TERM", "xterm-ghostty"}, {"VTE_VERSION", "6800"},
	}
	for _, kv := range yes {
		if !SupportsHyperlinks("auto", env(kv...)) {
			t.Errorf("%v should support OSC 8", kv)
		}
	}
	no := [][]string{{"TERM_PROGRAM", "Apple_Terminal"}, {"TERM", "xterm-256color"}, {"VTE_VERSION", "4000"}}
	for _, kv := range no {
		if SupportsHyperlinks("auto", env(kv...)) {
			t.Errorf("%v should not be assumed to support OSC 8", kv)
		}
	}
	if !SupportsHyperlinks("on", env("TERM_PROGRAM", "Apple_Terminal")) || SupportsHyperlinks("off", env("TERM_PROGRAM", "iTerm.app")) {
		t.Error("on/off override detection")
	}
}
