package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/orca"
)

type fakeOpener struct {
	opened []string
	err    error
}

func (o *fakeOpener) Open(u string) error {
	o.opened = append(o.opened, u)
	return o.err
}

func TestLayoutLinksKeepsAWrappedURLAsOneLink(t *testing.T) {
	lines := []textLine{
		tl("bot", 0, -1),
		tl("│ watch https://example.", 2, 0),
		tl("│ com/very/long/path ok", 2, 0),
	}
	targets := map[int][]linkTarget{0: {{text: "https://example.com/very/long/path", url: "https://example.com/very/long/path", isURL: true}}}
	ls := layoutLinks(lines, targets, false)
	if len(ls) != 1 || ls[0].url != "https://example.com/very/long/path" {
		t.Fatalf("links = %+v", ls)
	}
	want := []linkSeg{{line: 1, from: 8, to: 24}, {line: 2, from: 2, to: 20}}
	if len(ls[0].segs) != 2 || ls[0].segs[0] != want[0] || ls[0].segs[1] != want[1] {
		t.Fatalf("segs = %+v, want %+v", ls[0].segs, want)
	}
	for _, p := range []pos{{1, 8}, {1, 23}, {2, 2}, {2, 19}} {
		if got := linkAt(ls, p); got != "https://example.com/very/long/path" {
			t.Errorf("hit %v = %q", p, got)
		}
	}
	for _, p := range []pos{{1, 3}, {2, 21}, {0, 1}} {
		if got := linkAt(ls, p); got != "" {
			t.Errorf("miss %v = %q", p, got)
		}
	}
	if !lines[1].joinNext || lines[2].joinNext {
		t.Fatal("the line a link continues from is marked so copies join it")
	}
}

func TestLayoutLinksFindsMarkdownLinkText(t *testing.T) {
	lines := []textLine{tl("│ Watch the", 2, 0), tl("│ video now", 2, 0)}
	targets := map[int][]linkTarget{0: {{text: "the video", url: "https://youtu.be/abc"}}}
	ls := layoutLinks(lines, targets, false)
	if len(ls) != 1 || len(ls[0].segs) != 2 || linkAt(ls, pos{1, 3}) != "https://youtu.be/abc" || linkAt(ls, pos{0, 8}) != "https://youtu.be/abc" {
		t.Fatalf("links = %+v", ls)
	}
}

func TestLayoutLinksDetectsURLsInTerminalLines(t *testing.T) {
	lines := []textLine{
		tl("$ curl https://exam", 0, 0), // full width: wraps into the next line
		tl("ple.com/x done     ", 0, 0),
		tl("see https://a.io", 0, 0), // short: the next line is not a continuation
		tl("next", 0, 0),
	}
	ls := layoutLinks(lines, nil, true)
	if len(ls) != 2 || ls[0].url != "https://example.com/x" || ls[1].url != "https://a.io" {
		t.Fatalf("links = %+v", ls)
	}
	if linkAt(ls, pos{1, 0}) != "https://example.com/x" || linkAt(ls, pos{3, 0}) != "" {
		t.Fatal("hit testing on the wrapped part")
	}
}

func TestCopyingAWrappedURLGivesOneLine(t *testing.T) {
	lines := []textLine{tl("│ watch https://example.", 2, 0), tl("│ com/very/long/path ok", 2, 0)}
	layoutLinks(lines, map[int][]linkTarget{0: {{text: "https://example.com/very/long/path", url: "https://example.com/very/long/path", isURL: true}}}, false)
	s := selection{anchor: pos{0, 8}, head: pos{1, 19}}
	if got := extractText(lines, []string{"x"}, s); got != "https://example.com/very/long/path" {
		t.Fatalf("got %q", got)
	}
}

func linkConv() orca.Conversation {
	return orca.Conversation{OrcaSessionID: "c-pluto-home", Entries: []orca.Entry{
		{Kind: "message", Role: "user", Text: "send me the video"},
		{Kind: "message", Role: "assistant", Text: "Here: [the video](https://youtu.be/abc?t=42). Docs at https://go.dev/doc/."},
	}}
}

func withLinks(t *testing.T, hyperlinks bool) (*Model, *fakeOpener, *fakeClip) {
	t.Helper()
	m, _, c := withClip(t)
	o := &fakeOpener{}
	m.opts.Opener = o
	m.opts.Hyperlinks = hyperlinks
	m = step(t, m, convMsg{id: "c-pluto-home", conv: linkConv()})
	m.View()
	return m, o, c
}

func TestLinksRenderAsOSC8WhenSupported(t *testing.T) {
	m, _, _ := withLinks(t, true)
	v := m.View()
	if !strings.Contains(v, "\x1b]8;;https://youtu.be/abc?t=42\x1b\\") || !strings.Contains(v, "\x1b]8;;https://go.dev/doc/\x1b\\") {
		t.Fatal("links must be OSC 8 hyperlinks")
	}
	plain := ansi.Strip(v)
	if !strings.Contains(plain, "the video") || strings.Contains(plain, "youtu.be") {
		t.Fatalf("with OSC 8 the markdown link shows its text only:\n%s", plain)
	}
}

func TestLinksShowTheURLWithoutOSC8(t *testing.T) {
	m, _, _ := withLinks(t, false)
	v := m.View()
	if strings.Contains(v, "\x1b]8;;") {
		t.Fatal("no OSC 8 when the terminal does not support it")
	}
	if !strings.Contains(ansi.Strip(v), "https://youtu.be/abc?t=42") {
		t.Fatal("the URL itself must be visible")
	}
}

func TestClickOnALinkOpensIt(t *testing.T) {
	m, o, _ := withLinks(t, true)
	x, y := cellOf(t, m, m.tree.Focused().ID, "the video.")
	m = mouse(t, m, press(x+2, y))
	m = mouse(t, m, release(x+2, y))
	if len(o.opened) != 1 || o.opened[0] != "https://youtu.be/abc?t=42" {
		t.Fatalf("opened = %q", o.opened)
	}
	if !strings.Contains(m.status, "opening youtu.be") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestDragOverALinkSelectsInsteadOfOpening(t *testing.T) {
	m, o, c := withLinks(t, true)
	x, y := cellOf(t, m, m.tree.Focused().ID, "the video.")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, motion(x+4, y))
	mouse(t, m, release(x+4, y))
	if len(o.opened) != 0 || len(c.copied) != 1 {
		t.Fatalf("opened %q copied %q", o.opened, c.copied)
	}
}

func TestOpenFailureShowsInStatus(t *testing.T) {
	m, o, _ := withLinks(t, true)
	o.err = errors.New("open: exit 1")
	x, y := cellOf(t, m, m.tree.Focused().ID, "go.dev")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if !m.statusBad {
		t.Fatalf("status = %q", m.status)
	}
}

func TestLinkPickerKeys(t *testing.T) {
	m, o, c := withLinks(t, true)
	m = step(t, m, runes("u"))
	if !m.linkPicker.open {
		t.Fatal("u opens the link picker")
	}
	// Newest (lowest on screen) first: go.dev comes after the video link.
	if len(m.linkPicker.urls) != 2 || m.linkPicker.urls[0] != "https://go.dev/doc/" || m.linkPicker.urls[1] != "https://youtu.be/abc?t=42" {
		t.Fatalf("urls = %q", m.linkPicker.urls)
	}
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "LINKS") || !strings.Contains(plain, "1 https://go.dev/doc/") {
		t.Fatalf("picker not drawn:\n%s", plain)
	}
	m, cmd := stepCmd(t, m, runes("2"))
	m = runCmd(t, m, cmd)
	if len(o.opened) != 1 || o.opened[0] != "https://youtu.be/abc?t=42" || m.linkPicker.open {
		t.Fatalf("2 opens the second link: %q", o.opened)
	}
	m = prefixed(t, m, runes("u"))
	m = step(t, m, runes("j"))
	m, cmd = stepCmd(t, m, runes("y"))
	m = runCmd(t, m, cmd)
	if len(c.copied) != 1 || c.copied[0] != "https://youtu.be/abc?t=42" {
		t.Fatalf("y copies the selected link: %q", c.copied)
	}
	m = prefixed(t, m, runes("u"))
	m, cmd = stepCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = runCmd(t, m, cmd)
	if len(o.opened) != 2 || o.opened[1] != "https://go.dev/doc/" {
		t.Fatalf("enter opens the selected link: %q", o.opened)
	}
	m = step(t, m, runes("u"))
	m = step(t, m, keyEsc)
	if m.linkPicker.open {
		t.Fatal("esc closes")
	}
}

func TestLinkPickerWithNoLinks(t *testing.T) {
	m, _, _ := withClip(t)
	m = step(t, m, runes("u"))
	if m.linkPicker.open || !strings.Contains(m.status, "no links") {
		t.Fatalf("status %q", m.status)
	}
}
