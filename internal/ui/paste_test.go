package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// drive runs cmd and every command the resulting messages lead to, the
// way tea.Program would, until nothing is left (ticks are off in tests
// that call noTicks). limit guards against a runaway chain.
func drive(t *testing.T, m *Model, cmd tea.Cmd, limit int) *Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for n := 0; len(queue) > 0; n++ {
		if n > limit {
			t.Fatalf("command chain did not settle after %d steps", limit)
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			var next tea.Cmd
			m, next = stepCmd(t, m, msg)
			queue = append(queue, next)
		}
	}
	return m
}

// noTicks turns timers into no-ops so drive terminates.
func noTicks(m *Model) {
	m.opts.Tick = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }
}

func numberedLines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "echo line %d\n", i)
	}
	return b.String()
}

// pastedLines rebuilds what reached the terminal from the recorded sends:
// each chunk is lines ended by a carriage return, written verbatim.
func pastedLines(t *testing.T, w *fakeWriter) []string {
	t.Helper()
	var out []string
	for _, s := range w.termSent {
		_, rest, _ := strings.Cut(s, "|") // handle|text|enter
		i := strings.LastIndex(rest, "|")
		text, enter := rest[:i], rest[i+1:]
		if enter != "false" {
			t.Fatalf("a pasted chunk must go verbatim (no --enter): %q", s)
		}
		if !strings.HasSuffix(text, "\r") {
			t.Fatalf("chunk does not end with Enter: %q", text)
		}
		out = append(out, strings.Split(strings.TrimSuffix(text, "\r"), "\r")...)
	}
	return out
}

func startPaste(t *testing.T, text string) (*Model, *fakeWriter, tea.Cmd) {
	t.Helper()
	m, w := withNewTerminal(t)
	noTicks(m)
	w.termSent = nil
	m = step(t, m, pasteKey(text))
	if m.confirm == nil {
		t.Fatal("a multi-line paste asks first")
	}
	m, cmd := stepCmd(t, m, runes("y"))
	return m, w, cmd
}

func TestPasteOf500LinesArrivesCompleteAndInOrder(t *testing.T) {
	m, w, cmd := startPaste(t, numberedLines(500))
	m = drive(t, m, cmd, 10_000)
	got := pastedLines(t, w)
	if len(got) != 500 {
		t.Fatalf("%d lines arrived, want 500", len(got))
	}
	for i, l := range got {
		if want := fmt.Sprintf("echo line %d", i+1); l != want {
			t.Fatalf("line %d = %q, want %q", i+1, l, want)
		}
	}
	if calls := len(w.termSent); calls > 500/pasteChunkLines+1 {
		t.Fatalf("%d CLI calls for 500 lines: should be sent in chunks", calls)
	}
	if !strings.Contains(m.status, "500 lines") || m.statusBad {
		t.Fatalf("status %q", m.status)
	}
	if m.paste != nil {
		t.Fatal("the paste should be over")
	}
}

func TestEachPasteChunkGetsItsOwnTimeout(t *testing.T) {
	m, w, cmd := startPaste(t, numberedLines(200))
	drive(t, m, cmd, 10_000)
	if len(w.deadlines) < 2 {
		t.Fatalf("expected several chunks, got %d", len(w.deadlines))
	}
	for i, d := range w.deadlines {
		if d < writeTimeout-2*time.Second {
			t.Fatalf("chunk %d had only %v left: the timeout must be per chunk", i, d)
		}
	}
}

func TestPasteBlankLinesSendEnterAndChunksStaySmall(t *testing.T) {
	long := strings.Repeat("x", 3000)
	m, w, cmd := startPaste(t, "a\n\nb\n"+long+"\n"+long+"\nc")
	drive(t, m, cmd, 1000)
	got := pastedLines(t, w)
	if strings.Join(got, ",") != "a,,b,"+long+","+long+",c" {
		t.Fatalf("lines %q", got)
	}
	for _, s := range w.termSent {
		if len(s) > pasteChunkBytes+len(long)+64 {
			t.Fatalf("chunk of %d bytes", len(s))
		}
	}
}

func TestPasteFailureReportsTheLineAndDoesNotRetry(t *testing.T) {
	old := pasteChunkLines
	pasteChunkLines = 1
	t.Cleanup(func() { pasteChunkLines = old })

	m, w, cmd := startPaste(t, numberedLines(500))
	w.sendHook = func(text string) error {
		if strings.Contains(text, "echo line 137\r") {
			return errors.New("terminal send: boom")
		}
		return nil
	}
	m = drive(t, m, cmd, 10_000)
	got := pastedLines(t, w)
	if len(got) != 137 || got[136] != "echo line 137" {
		t.Fatalf("%d sends, last %q: must stop at the failure and never retry", len(got), got[len(got)-1])
	}
	if !m.statusBad || !strings.Contains(m.status, "136 of 500") || !strings.Contains(m.status, "137") {
		t.Fatalf("status %q", m.status)
	}
}

func TestPasteFailureInAChunkNamesTheUncertainLines(t *testing.T) {
	m, w, cmd := startPaste(t, numberedLines(100))
	w.sendHook = func(text string) error {
		if strings.Contains(text, "echo line 40\r") {
			return errors.New("timeout")
		}
		return nil
	}
	m = drive(t, m, cmd, 10_000)
	from := (40-1)/pasteChunkLines*pasteChunkLines + 1
	want := fmt.Sprintf("%d of 100", from-1)
	if !m.statusBad || !strings.Contains(m.status, want) || !strings.Contains(m.status, fmt.Sprint(from)) {
		t.Fatalf("status %q, want %q and line %d", m.status, want, from)
	}
}

func TestEscCancelsWhatIsNotSentYet(t *testing.T) {
	m, w, cmd := startPaste(t, numberedLines(500))
	// Run only the first chunk, then press Esc before the next goes out.
	first := firstChunk(t, cmd)
	m = step(t, m, keyEsc)
	m, next := stepCmd(t, m, first)
	m = drive(t, m, next, 1000)
	if got := len(pastedLines(t, w)); got != pasteChunkLines {
		t.Fatalf("%d lines sent after Esc, want only the first chunk (%d)", got, pasteChunkLines)
	}
	if !strings.Contains(m.status, "cancelled") || !strings.Contains(m.status, fmt.Sprintf("%d of 500", pasteChunkLines)) {
		t.Fatalf("status %q", m.status)
	}
	if m.paste != nil {
		t.Fatal("paste state should be cleared")
	}
}

func TestPasteShowsProgress(t *testing.T) {
	m, _, cmd := startPaste(t, numberedLines(100))
	first := firstChunk(t, cmd)
	m = step(t, m, first)
	if !strings.Contains(m.status, fmt.Sprintf("%d/100", pasteChunkLines)) || !strings.Contains(m.status, "Esc") {
		t.Fatalf("progress status %q", m.status)
	}
	if !strings.Contains(m.View(), fmt.Sprintf("%d/100", pasteChunkLines)) {
		t.Fatal("progress not on screen")
	}
}

func TestASecondPasteWaitsForTheFirst(t *testing.T) {
	m, w, _ := startPaste(t, numberedLines(100))
	m = step(t, m, pasteKey("ls\npwd"))
	if m.confirm != nil || !strings.Contains(m.status, "still") {
		t.Fatalf("a second multi-line paste while one runs: confirm %v status %q", m.confirm != nil, m.status)
	}
	_ = w
}

// firstChunk runs a paste's first command and returns its chunk result.
func firstChunk(t *testing.T, cmd tea.Cmd) pasteChunkMsg {
	t.Helper()
	cmds := []tea.Cmd{cmd}
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			cmds = append(cmds, msg...)
		case pasteChunkMsg:
			return msg
		}
	}
	t.Fatal("no chunk was sent")
	return pasteChunkMsg{}
}

func TestEscClosesAnOverlayBeforeCancellingAPaste(t *testing.T) {
	m, _, _ := startPaste(t, numberedLines(100))
	m = step(t, m, keyEsc)
	if m.paste == nil || !m.paste.cancel {
		t.Fatal("with nothing open, Esc cancels the paste")
	}
	m.paste.cancel = false
	m.help = true
	m = step(t, m, keyEsc)
	if m.help || m.paste.cancel {
		t.Fatalf("Esc should close the help first (help %v, cancel %v)", m.help, m.paste.cancel)
	}
}
