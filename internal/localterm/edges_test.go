package localterm

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/muesli/termenv"
)

// Edge cases that mutation testing showed were unchecked: the filters'
// exact ranges, render attributes and colors at their boundaries, the
// input queue's limit, and a job that outlives its shell.

func TestCleanNameDropsControlsAndBidiOnly(t *testing.T) {
	keep := " a~\u00a0é日"
	if got := cleanName(keep); got != keep {
		t.Fatalf("cleanName(%q) = %q: printable text must stay", keep, got)
	}
	drop := "\x00\x1f\x7f\u0080\u009f\u202e\u2066\xff"
	if got := cleanName("x" + drop + "y"); got != "xy" {
		t.Fatalf("cleanName kept %q", got)
	}
}

func TestSafeContentRangeEdges(t *testing.T) {
	for in, want := range map[string]string{
		" ": " ", "~": "~", "\x1f": "", "\x7f": "", // one byte
		"\u0080": "", "\u009f": "", "\u00a0": "\u00a0", // C1 ends at U+009F
		"日 ": "日 ", "日\x1f": "", "日\x7f": "", // inside a longer cluster
	} {
		if got := safeContent(in); got != want {
			t.Errorf("safeContent(%q) = %q, want %q", in, got, want)
		}
	}
}

// Without theme colors the parameters are only the cell's own.
func TestRenderEveryAttributeExactly(t *testing.T) {
	out := "\x1b[1mA\x1b[0m\x1b[2mB\x1b[0m\x1b[5mC\x1b[0m\x1b[6mD\x1b[0m\x1b[8mE\x1b[0m" +
		"\x1b[90mF\x1b[0m\x1b[38;5;16mG\x1b[0m\x1b[38;5;15mH\x1b[0m\x1b[100mI\x1b[0m"
	e := emu(t, 12, 1, out)
	l := renderEmu(e, View{Palette: Palette{Profile: termenv.TrueColor}}).Lines[0]
	for text, want := range map[string]string{
		"A": "1", "B": "2", "C": "5", "D": "5", "E": "8",
		"F": "90", "G": "38;5;16", "H": "97", "I": "100",
	} {
		if got := paramsOf(t, l, text); got != want {
			t.Errorf("%s: params %q, want %q", text, got, want)
		}
	}
}

func TestInvalidThemeColorsLeaveTheHostDefault(t *testing.T) {
	e := emu(t, 4, 1, "ab")
	for _, fg := range []string{"", "#12345", "x123456", "#zzzzzz"} {
		l := renderEmu(e, View{Palette: Palette{Fg: fg, Profile: termenv.TrueColor}}).Lines[0]
		if strings.Contains(l, "\x1b[") {
			t.Errorf("fg %q: %q", fg, l)
		}
	}
}

func TestRenderFillsTheLastColumn(t *testing.T) {
	e := emu(t, 8, 2, "abcdefgh")
	if got := renderEmu(e, View{Palette: truecolor}).Plain[0]; got != "abcdefgh" {
		t.Fatalf("plain = %q", got)
	}
}

// The cached frame is reused only for the same view.
func TestRenderRedrawsForAnotherView(t *testing.T) {
	term := start(t, Options{Argv: sh(`printf READY; sleep 30`)})
	waitText(t, term, "READY")
	a := term.Render(View{Palette: Palette{Fg: "#111111", Profile: termenv.TrueColor}})
	b := term.Render(View{Palette: Palette{Fg: "#222222", Profile: termenv.TrueColor}})
	if a.Lines[0] == b.Lines[0] {
		t.Fatalf("a new palette drew the old frame: %q", b.Lines[0])
	}
}

func TestZeroScrollbackMeansTheDefault(t *testing.T) {
	term := start(t, Options{Argv: sh(`i=0; while [ $i -lt 40 ]; do echo line $i; i=$((i+1)); done; echo DONE; sleep 30`), Cols: 20, Rows: 5})
	waitText(t, term, "DONE")
	if term.ScrollbackLen() == 0 {
		t.Fatal("Scrollback 0 kept no history; it should use the default")
	}
}

func TestKilledProgramExitsWith128PlusTheSignal(t *testing.T) {
	term := start(t, Options{Argv: sh(`kill -9 $$`)})
	if !term.Wait(5 * time.Second) {
		t.Fatal("never exited")
	}
	if code, done := term.Exited(); !done || code != 128+9 {
		t.Fatalf("Exited = %d, %v; want 137", code, done)
	}
}

func TestInputQueueLimitIsInclusive(t *testing.T) {
	q := newInputQueue()
	q.push(make([]byte, maxInput+1))
	if q.droppedBytes() != maxInput+1 {
		t.Fatalf("an oversized push was kept (dropped %d)", q.droppedBytes())
	}
	q.push(make([]byte, maxInput-1))
	q.push([]byte("x")) // exactly full
	q.push([]byte("y")) // one past
	if q.droppedBytes() != maxInput+2 {
		t.Fatalf("dropped %d, want only the byte past the limit", q.droppedBytes())
	}
	if b, ok := q.pop(); !ok || len(b) != maxInput || b[len(b)-1] != 'x' {
		t.Fatalf("pop = %d bytes, %v", len(b), ok)
	}
	// An empty queue waits for the next push.
	got := make(chan []byte, 1)
	go func() { b, _ := q.pop(); got <- b }()
	q.push([]byte("z"))
	if b := <-got; string(b) != "z" {
		t.Fatalf("pop on an empty queue gave %q", b)
	}
}

func TestDefaultShellIgnoresDirectoriesAndRelativePaths(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	dir := t.TempDir()
	if got := DefaultShell(env(dir)); got[0] == dir {
		t.Fatalf("a directory was taken as the shell: %q", got)
	}
	if err := os.WriteFile(dir+"/myshell", []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if got := DefaultShell(env("myshell")); got[0] == "myshell" {
		t.Fatalf("a relative $SHELL was trusted: %q", got)
	}
}

// A job that ignores hangup outlives its shell: Close must still find its
// process group and kill it when the grace period ends.
func TestCloseKillsAJobThatOutlivesItsShell(t *testing.T) {
	old := KillGrace
	KillGrace = 200 * time.Millisecond
	t.Cleanup(func() { KillGrace = old })
	term := start(t, Options{Argv: sh(`(trap '' HUP; exec sleep 120) & echo "PID=$!"; sleep 1000`)})
	job := pidOnScreen(t, term)
	t.Cleanup(func() { _ = syscall.Kill(job, syscall.SIGKILL) })
	term.Close()
	if !term.Wait(5 * time.Second) {
		t.Fatal("the terminal never finished closing")
	}
	// SIGKILL is asynchronous, and a killed job stays a zombie until
	// launchd reaps it: wait for it to go, with a deadline.
	waitFor(t, 5*time.Second, "the job that ignores hangup to die", func() bool { return !alive(job) })
}

// A change of one dimension alone still resizes.
func TestResizeOfOneDimensionReachesTheProgram(t *testing.T) {
	term := start(t, Options{Argv: sh(`stty size; read x; stty size; read x; stty size; sleep 30`), Cols: 80, Rows: 24})
	waitText(t, term, "24 80")
	term.Resize(100, 24) // width only
	term.SendText("\r")
	waitText(t, term, "24 100")
	term.Resize(100, 30) // height only
	term.SendText("\r")
	waitText(t, term, "30 100")
}

// pop on an empty queue waits; closing the queue ends the wait with false.
func TestInputQueuePopWaitsUntilClosed(t *testing.T) {
	q := newInputQueue()
	got := make(chan bool, 1)
	go func() { _, ok := q.pop(); got <- ok }()
	q.close()
	if ok := <-got; ok {
		t.Fatal("pop on an empty queue returned before anything was pushed")
	}
}
