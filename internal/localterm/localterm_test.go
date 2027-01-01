package localterm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/muesli/termenv"
)

var truecolor = Palette{Fg: "#eeeeee", Bg: "#101010", Profile: termenv.TrueColor}

// start runs argv on a real PTY and closes it when the test ends.
func start(t *testing.T, o Options) *Term {
	t.Helper()
	if o.Cols == 0 {
		o.Cols, o.Rows = 80, 24
	}
	if o.Env == nil {
		o.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + t.TempDir(), "PS1=$ ", "ENV=/dev/null"}
	}
	term, err := Start(o)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		term.Close()
		term.Wait(5 * time.Second)
	})
	return term
}

func sh(script string) []string { return []string{"/bin/sh", "-c", script} }

func plain(t *Term, offset int) string {
	r := t.Render(View{Offset: offset, Palette: truecolor})
	return strings.Join(r.Plain, "\n")
}

// waitFor polls until cond holds or fails the test after d.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitText(t *testing.T, term *Term, s string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(plain(term, 0), s) {
		if time.Now().After(deadline) {
			t.Fatalf("%q never showed up; screen:\n%s", s, plain(term, 0))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartRunsInDirAndKeepsColors(t *testing.T) {
	dir := t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	term := start(t, Options{Argv: sh(`pwd; printf '\033[31mred\033[0m plain\n'; sleep 30`), Dir: dir, Cols: 300, Rows: 10})
	waitText(t, term, "red plain")
	waitText(t, term, dir)
	r := term.Render(View{Palette: truecolor})
	found := false
	for _, l := range r.Lines {
		if strings.Contains(l, "red") && regexp.MustCompile(`\x1b\[[0-9;]*\b31\b[0-9;]*mred`).MatchString(l) {
			found = true
		}
	}
	if !found {
		t.Fatalf("red text lost its color: %q", r.Lines)
	}
}

func TestStartFailsForMissingDirOrProgram(t *testing.T) {
	if _, err := Start(Options{Argv: sh("true"), Dir: filepath.Join(t.TempDir(), "nope"), Cols: 80, Rows: 24}); err == nil {
		t.Fatal("a missing directory should fail")
	}
	if _, err := Start(Options{Argv: []string{"/nonexistent/shell"}, Cols: 80, Rows: 24}); err == nil {
		t.Fatal("a missing program should fail")
	}
	if _, err := Start(Options{Cols: 80, Rows: 24}); err == nil {
		t.Fatal("an empty argv should fail")
	}
}

// rawDump runs a program that prints, in hex, the first n bytes it reads.
func rawDump(n int, pre string) []string {
	return sh(fmt.Sprintf(`%s stty raw -echo; echo READY; v=$(head -c %d | od -An -tx1 | tr -s ' \n' '  '); echo; echo "GOT:$v:END"; sleep 30`, pre, n))
}

var gotRE = regexp.MustCompile(`GOT:\s*([0-9a-f ]*?)\s*:END`)

func got(t *testing.T, term *Term) string {
	t.Helper()
	var m []string
	waitFor(t, 5*time.Second, "the program's dump", func() bool {
		m = gotRE.FindStringSubmatch(strings.ReplaceAll(plain(term, 0), "\n", ""))
		return m != nil
	})
	return m[1]
}

func TestKeysReachTheProgramEncoded(t *testing.T) {
	term := start(t, Options{Argv: rawDump(13, "")})
	waitText(t, term, "READY")
	term.SendKey(cvt.KeyPressEvent{Code: cvt.KeyUp})                       // 1b 5b 41
	term.SendKey(cvt.KeyPressEvent{Code: 'c', Mod: cvt.ModCtrl})           // 03
	term.SendText("\x02")                                                  // 02
	term.SendKey(cvt.KeyPressEvent{Code: cvt.KeyF5})                       // 1b 5b 31 35 7e
	term.SendKey(cvt.KeyPressEvent{Code: 'x', Text: "x", Mod: cvt.ModAlt}) // 1b 78
	term.SendKey(cvt.KeyPressEvent{Code: cvt.KeyTab})                      // 09
	if g, want := got(t, term), "1b 5b 41 03 02 1b 5b 31 35 7e 1b 78 09"; g != want {
		t.Fatalf("bytes = %q, want %q", g, want)
	}
}

func TestApplicationCursorKeysFollowTheMode(t *testing.T) {
	term := start(t, Options{Argv: rawDump(3, `printf '\033[?1h';`)})
	waitText(t, term, "READY")
	term.SendKey(cvt.KeyPressEvent{Code: cvt.KeyUp})
	if g := got(t, term); g != "1b 4f 41" {
		t.Fatalf("up in application cursor mode = %q, want 1b 4f 41", g)
	}
}

func TestPasteIsBracketedAndCannotBreakOut(t *testing.T) {
	// a ESC[201~ b LF → the ESC is dropped and LF becomes CR (what a
	// terminal sends for Enter), all inside one bracket.
	term := start(t, Options{Argv: rawDump(20, `printf '\033[?2004h';`)})
	waitText(t, term, "READY")
	term.Paste("a\x1b[201~b\n")
	want := "1b 5b 32 30 30 7e 61 5b 32 30 31 7e 62 0d 1b 5b 32 30 31 7e"
	if g := got(t, term); g != want {
		t.Fatalf("paste bytes = %q, want %q", g, want)
	}
}

func TestPasteWithoutBracketsIsPlain(t *testing.T) {
	term := start(t, Options{Argv: rawDump(3, "")})
	waitText(t, term, "READY")
	term.Paste("a\tb")
	if g := got(t, term); g != "61 09 62" {
		t.Fatalf("paste bytes = %q", g)
	}
}

func TestResizeReachesTheProgram(t *testing.T) {
	term := start(t, Options{Argv: sh(`stty size; read x; stty size; sleep 30`), Cols: 80, Rows: 24})
	waitText(t, term, "24 80")
	term.Resize(100, 30)
	if c, r := term.Size(); c != 100 || r != 30 {
		t.Fatalf("Size = %d×%d", c, r)
	}
	term.SendText("\r")
	waitText(t, term, "30 100")
}

func TestExitReportsTheCodeAndNotifies(t *testing.T) {
	var notified atomic.Int32
	term := start(t, Options{Argv: sh(`echo bye; exit 3`), Notify: func() { notified.Add(1) }})
	select {
	case <-term.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("exit never reported")
	}
	code, done := term.Exited()
	if !done || code != 3 {
		t.Fatalf("Exited = %d, %v", code, done)
	}
	waitFor(t, 2*time.Second, "a notification", func() bool { return notified.Load() > 0 })
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func pidOnScreen(t *testing.T, term *Term) int {
	t.Helper()
	re := regexp.MustCompile(`PID=(\d+)`)
	var m []string
	waitFor(t, 5*time.Second, "PID=", func() bool { m = re.FindStringSubmatch(plain(term, 0)); return m != nil })
	pid, _ := strconv.Atoi(m[1])
	return pid
}

func TestCloseKillsTheShellAndItsJobs(t *testing.T) {
	// set -m: the background job gets its own process group, like a job
	// started from an interactive shell.
	term := start(t, Options{Argv: sh(`set -m; sleep 1000 & echo "PID=$!"; sleep 1000`)})
	job := pidOnScreen(t, term)
	shell := term.Pid()
	term.Close()
	if !term.Wait(5 * time.Second) {
		t.Fatal("the shell outlived Close")
	}
	waitFor(t, 5*time.Second, "the background job to die", func() bool { return !alive(job) })
	if alive(shell) {
		t.Fatal("shell still alive")
	}
}

func TestCloseKillsProcessesThatIgnoreHangup(t *testing.T) {
	old := KillGrace
	KillGrace = 200 * time.Millisecond
	t.Cleanup(func() { KillGrace = old })
	term := start(t, Options{Argv: sh(`trap '' HUP TERM; sleep 1000 & echo "PID=$!"; wait`)})
	job := pidOnScreen(t, term)
	term.Close()
	waitFor(t, 5*time.Second, "the HUP-proof job to die", func() bool { return !alive(job) })
	if !term.Wait(5 * time.Second) {
		t.Fatal("the shell outlived Close")
	}
}

func TestBusyReportsTheForegroundProgram(t *testing.T) {
	term := start(t, Options{Argv: []string{"/bin/sh", "-i"}})
	waitText(t, term, "$")
	if name, busy := term.Busy(); busy {
		t.Fatalf("an idle shell is not busy (got %q)", name)
	}
	term.SendText("sleep 30\r")
	var name string
	waitFor(t, 5*time.Second, "sleep in the foreground", func() bool {
		var busy bool
		name, busy = term.Busy()
		return busy
	})
	if name != "sleep" {
		t.Fatalf("busy name = %q, want sleep", name)
	}
	term.SendKey(cvt.KeyPressEvent{Code: 'c', Mod: cvt.ModCtrl})
	waitFor(t, 5*time.Second, "the shell back in the foreground", func() bool { _, busy := term.Busy(); return !busy })
}

func TestHeavyOutputStaysResponsiveAndBounded(t *testing.T) {
	var notified atomic.Int32
	term := start(t, Options{
		Argv:       sh(`yes 'a fairly long line of output text, again and again' | head -n 200000; echo DONE-OUTPUT; sleep 30`),
		Scrollback: 500,
		Notify:     func() { notified.Add(1) },
	})
	began := time.Now()
	var worst time.Duration
	for !strings.Contains(plain(term, 0), "DONE-OUTPUT") {
		if time.Since(began) > 60*time.Second {
			t.Fatal("output never finished")
		}
		t0 := time.Now()
		term.Render(View{Palette: truecolor})
		worst = max(worst, time.Since(t0))
		time.Sleep(5 * time.Millisecond)
	}
	elapsed := time.Since(began)
	if worst > 250*time.Millisecond {
		t.Fatalf("a render took %v while output was flowing", worst)
	}
	if n := term.ScrollbackLen(); n > 500 {
		t.Fatalf("scrollback grew to %d lines (limit 500)", n)
	}
	// Notifications are coalesced to about one per frame.
	if maxN := int32(elapsed/FrameInterval) + 10; notified.Load() > maxN {
		t.Fatalf("%d notifications in %v (want at most %d)", notified.Load(), elapsed, maxN)
	}
}

var onlySGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestHostileSequencesNeverReachTheRender(t *testing.T) {
	script := `printf '\033]52;c;aGVsbG8=\007'` + // OSC 52 clipboard
		`; printf '\033]8;;https://evil.example\033\\link\033]8;;\033\\\n'` + // OSC 8
		`; printf '\033]0;pwned title\007\033]2;t2\033\\'` + // titles
		`; printf '\033]1337;File=x\007\033P+q544e\033\\\033_apc\033\\'` + // iTerm, DCS, APC
		`; printf 'bidi \342\200\256evil\342\200\254 c1 \302\233 bell \007 SAFE\n'` +
		`; sleep 30`
	term := start(t, Options{Argv: sh(script)})
	waitText(t, term, "SAFE")
	r := term.Render(View{Palette: truecolor, Cursor: true})
	for _, l := range r.Lines {
		rest := onlySGR.ReplaceAllString(l, "")
		for _, bad := range []string{"\x1b", "\x07", "\u202e", "\u202c", "\u009b", "\u009d"} {
			if strings.Contains(rest, bad) {
				t.Fatalf("line carries %q: %q", bad, l)
			}
		}
	}
	text := strings.Join(r.Plain, "\n")
	if strings.Contains(text, "evil.example") || strings.Contains(text, "aGVsbG8") || strings.Contains(text, "pwned") {
		t.Fatalf("control sequence payload shown as text:\n%s", text)
	}
	if !strings.Contains(text, "link") {
		t.Fatalf("the link's text should stay:\n%s", text)
	}
}

func TestEnvironDropsHostTerminalAndOrcaSessionVars(t *testing.T) {
	env := Environ([]string{
		"PATH=/bin", "TERM=xterm-kitty", "TERM_PROGRAM=iTerm.app", "TERM_PROGRAM_VERSION=3",
		"ORCA_TERMINAL_HANDLE=term_1", "ORCA_AGENT_SESSION_ID=s", "ORCA_CLI_COMMAND=/x/orca",
		"TMUX=/tmp/t", "COLUMNS=80", "LINES=24", "HOME=/h",
	})
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	for k, want := range map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "orca-tui", "PATH": "/bin", "HOME": "/h", "ORCA_CLI_COMMAND": "/x/orca"} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, k := range []string{"TERM_PROGRAM_VERSION", "ORCA_TERMINAL_HANDLE", "ORCA_AGENT_SESSION_ID", "TMUX", "COLUMNS", "LINES"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s should be dropped", k)
		}
	}
}

func TestDefaultShell(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	// /bin/sh exists on every Unix; zsh is not installed on every Linux.
	if got := DefaultShell(env(map[string]string{"SHELL": "/bin/sh"})); strings.Join(got, " ") != "/bin/sh -l -i" {
		t.Fatalf("got %q", got)
	}
	got := DefaultShell(env(nil))
	if len(got) == 0 || !filepath.IsAbs(got[0]) {
		t.Fatalf("fallback = %q", got)
	}
	if _, err := os.Stat(got[0]); err != nil {
		t.Fatalf("fallback shell %q does not exist", got[0])
	}
	if got := DefaultShell(env(map[string]string{"SHELL": "zsh"})); got[0] == "zsh" {
		t.Fatalf("a relative $SHELL is not trusted: %q", got)
	}
}

func TestWheelGoesToProgramsThatAskForTheMouse(t *testing.T) {
	term := start(t, Options{Argv: rawDump(6, `printf '\033[?1000h\033[?1006h';`)})
	waitText(t, term, "READY")
	waitFor(t, 2*time.Second, "mouse mode", term.MouseEnabled)
	if !term.SendWheel(2, 3, true) {
		t.Fatal("wheel not sent")
	}
	// SGR: ESC [ < 64 ; 3 ; 4 M
	if g := got(t, term); !strings.HasPrefix(g, "1b 5b 3c 36 34 3b") {
		t.Fatalf("wheel bytes = %q", g)
	}
}

func TestWheelIsNotSentWithoutMouseMode(t *testing.T) {
	term := start(t, Options{Argv: sh(`echo READY; sleep 30`)})
	waitText(t, term, "READY")
	if term.MouseEnabled() || term.SendWheel(1, 1, true) {
		t.Fatal("no mouse mode: the wheel stays with the UI")
	}
}
