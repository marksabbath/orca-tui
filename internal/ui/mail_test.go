package ui

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// A synthetic agent mail as Orca delivers it to a bot (a user turn).
var testMail = strings.Join([]string{
	"──── From: STRUCTWORKER_00000000-0000-4000-8000-000000000001 (structworker_00000000-0000-4000-8000-000000000001) (worker_done) ────",
	"Subject: Example site published",
	"The example site is live at https://visible.example/site and nothing changed.",
	`[Payload: {"taskId":"task_1","outcome":"succeeded","reportPath":"https://hidden.example/report"}]`,
	"[To give this worker more work: orca orchestration send --to dispatch:ctx_1 --subject '...' --body '...']",
	strings.Repeat("─", 60),
	"",
	"[Agent mail. Status never wakes: put where your work stands on your item (bot) or task (worker).]",
}, "\n")

func mailConv(extra ...orca.Entry) orca.Conversation {
	entries := []orca.Entry{
		{Kind: "message", Role: "user", Text: "Please publish the example site"},
		{Kind: "message", Role: "assistant", Text: "Sent a worker."},
		{Kind: "message", Role: "user", Text: testMail},
		{Kind: "message", Role: "assistant", Text: "It is live."},
		{Kind: "message", Role: "system", Text: "Context cleared"},
	}
	return orca.Conversation{OrcaSessionID: "c-pluto-home", Entries: append(entries, extra...)}
}

func withMail(t *testing.T, extra ...orca.Entry) (*Model, *fakeClip) {
	t.Helper()
	m, _, c := withClip(t)
	m = step(t, m, convMsg{id: "c-pluto-home", conv: mailConv(extra...)})
	m.View()
	return m, c
}

// paneText is the focused chat's lines, without borders.
func paneText(t *testing.T, m *Model) []string {
	t.Helper()
	m.View()
	pv := m.panes[m.tree.Focused().ID]
	if pv == nil {
		t.Fatal("no pane cache")
	}
	out := make([]string, len(pv.lines))
	for i, l := range pv.lines {
		out[i] = strings.TrimRight(l.plain, " ")
	}
	return out
}

func countLines(lines []string, s string) int {
	n := 0
	for _, l := range lines {
		if strings.TrimSpace(l) == s {
			n++
		}
	}
	return n
}

func TestMailShowsItsSenderSubjectAndBodyNotYou(t *testing.T) {
	m, _ := withMail(t)
	lines := paneText(t, m)
	text := strings.Join(lines, "\n")
	if n := countLines(lines, "you"); n != 1 {
		t.Fatalf("%d \"you\" headers, want 1 (only the owner's message):\n%s", n, text)
	}
	// M2: the literal handle sits next to the label.
	if countLines(lines, "worker (structworker_00000000-0000-4000-8000-000000000001) · worker_done") != 1 {
		t.Fatalf("no worker header with its handle:\n%s", text)
	}
	for _, want := range []string{"Example site published", "The example site is live", "▸ details"} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q missing:\n%s", want, text)
		}
	}
	for _, bad := range []string{"──── From:", "[Payload:", "[Agent mail.", "[To give this worker", strings.Repeat("─", 60)} {
		if strings.Contains(text, bad) {
			t.Fatalf("collapsed mail shows %q:\n%s", bad, text)
		}
	}
}

func TestMailDetailsToggleWithD(t *testing.T) {
	m, _ := withMail(t)
	m = step(t, m, runes("d"))
	text := strings.Join(paneText(t, m), "\n")
	for _, want := range []string{"▾ details", "[Payload:", "[To give this worker more work:", "[Agent mail."} {
		if !strings.Contains(text, want) {
			t.Fatalf("expanded mail misses %q:\n%s", want, text)
		}
	}
	m = step(t, m, runes("d"))
	if text := strings.Join(paneText(t, m), "\n"); strings.Contains(text, "[Payload:") || !strings.Contains(text, "▸ details") {
		t.Fatalf("d again collapses:\n%s", text)
	}
}

func TestMailDetailsToggleOnClick(t *testing.T) {
	m, c := withMail(t)
	x, y := cellOf(t, m, m.tree.Focused().ID, "▸ details")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if text := strings.Join(paneText(t, m), "\n"); !strings.Contains(text, "[Payload:") {
		t.Fatalf("a click on details expands them:\n%s", text)
	}
	if len(c.copied) != 0 {
		t.Fatalf("a click is not a copy: %q", c.copied)
	}
	x, y = cellOf(t, m, m.tree.Focused().ID, "▾ details")
	m = mouse(t, m, press(x, y))
	m = mouse(t, m, release(x, y))
	if text := strings.Join(paneText(t, m), "\n"); strings.Contains(text, "[Payload:") {
		t.Fatalf("a second click collapses them:\n%s", text)
	}
}

// mailSelection selects the mail's lines, from its first to its last.
func mailSelection(t *testing.T, m *Model) selection {
	t.Helper()
	pv := m.panes[m.tree.Focused().ID]
	first, last := -1, -1
	for i, l := range pv.lines {
		if strings.Contains(l.plain, "Example site published") {
			first = i
		}
		if first >= 0 && l.entry == pv.lines[first].entry {
			last = i
		}
	}
	if first < 0 {
		t.Fatal("mail not on screen")
	}
	return selection{leaf: m.tree.Focused().ID, anchor: pos{first, 0}, head: pos{last, 0}, lineWise: true}
}

func TestCopyingAWholeMailGivesTheOriginalText(t *testing.T) {
	for _, expanded := range []bool{false, true} {
		m, _ := withMail(t)
		if expanded {
			m = step(t, m, runes("d"))
		}
		m.View()
		pv := m.panes[m.tree.Focused().ID]
		if got := extractText(pv.lines, pv.raws, mailSelection(t, m)); got != testMail {
			t.Fatalf("expanded=%v: copy = %q, want the envelope as written", expanded, got)
		}
	}
}

func paneURLs(m *Model) []string {
	m.View()
	var out []string
	for _, l := range m.panes[m.tree.Focused().ID].links {
		out = append(out, l.url)
	}
	return out
}

func hasURL(urls []string, u string) bool {
	for _, x := range urls {
		if x == u {
			return true
		}
	}
	return false
}

func TestMailLinksComeFromWhatIsVisible(t *testing.T) {
	m, _ := withMail(t)
	urls := paneURLs(m)
	if !hasURL(urls, "https://visible.example/site") {
		t.Fatalf("the body's link is missing: %q", urls)
	}
	if hasURL(urls, "https://hidden.example/report") {
		t.Fatalf("a link in collapsed details is clickable: %q", urls)
	}
	m = step(t, m, runes("d"))
	if urls := paneURLs(m); !hasURL(urls, "https://hidden.example/report") {
		t.Fatalf("expanded details' link is missing: %q", urls)
	}
}

func TestSystemMessageIsADiscreetLine(t *testing.T) {
	m, _ := withMail(t)
	lines := paneText(t, m)
	idx := -1
	for i, l := range lines {
		if strings.Contains(l, "Context cleared") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("system message missing:\n%s", strings.Join(lines, "\n"))
	}
	if strings.TrimSpace(lines[idx]) != "· Context cleared" {
		t.Fatalf("system line = %q, want \"· Context cleared\"", lines[idx])
	}
	if prev := strings.TrimSpace(lines[idx-1]); prev != "" || strings.TrimSpace(lines[idx-2]) == "pluto" {
		t.Fatalf("the system message must not speak as the bot:\n%s", strings.Join(lines[max(idx-3, 0):idx+1], "\n"))
	}
}

func TestOwnerTextQuotingAMailStaysTheOwners(t *testing.T) {
	m, _ := withMail(t, orca.Entry{Kind: "message", Role: "user", Text: "look at this one:\n" + testMail})
	lines := paneText(t, m)
	text := strings.Join(lines, "\n")
	if countLines(lines, "you") != 2 {
		t.Fatalf("the owner's pasted mail is still theirs:\n%s", text)
	}
	if !strings.Contains(text, "look at this one:") || !strings.Contains(text, "──── From: STRUCTWORKER_") {
		t.Fatalf("the owner's text must show as written:\n%s", text)
	}
	_ = ansi.Strip
}

// B3: the details line says how many lines it hides, and that is what
// opening it shows.
func TestDetailsLineCountsWhatItHides(t *testing.T) {
	m, _ := withMail(t)
	text := strings.Join(paneText(t, m), "\n")
	mt := regexp.MustCompile(`▸ details · (\d+) lines?`).FindStringSubmatch(text)
	if mt == nil {
		t.Fatalf("no line count on the details line:\n%s", text)
	}
	want, _ := strconv.Atoi(mt[1])
	m = step(t, m, runes("d"))
	lines := paneText(t, m)
	got, in := 0, false
	for _, l := range lines {
		switch {
		case strings.Contains(l, "▾ details"):
			in = true
		case in && strings.HasPrefix(strings.TrimSpace(l), "│"):
			got++
		default:
			in = false
		}
	}
	if got != want {
		t.Fatalf("details line says %d lines, opening shows %d", want, got)
	}
}
