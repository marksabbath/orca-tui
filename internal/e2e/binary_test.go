package e2e

// End-to-end tests of the real binary: cmd/orca-tui is built (with the
// e2ehooks tag, which only adds crash triggers), run on a real PTY and its
// screen read back through the cvt emulator. Reads come from the fake
// runtime's socket; writes and the CLI fallback go through a fake `orca`
// executable on PATH (this test binary, forwarding to fakeorca.CLI), so
// orca.ExecRunner runs for real. HOME, config, state and PATH are
// temporary: nothing touches the owner's Orca, config or clipboard.

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/marksabbath/orca-tui/internal/fakeorca"
)

// The binary is built once per test process.
var (
	binOnce sync.Once
	binPath string
	binErr  error
	binDir  string
)

// coverDirEnv, when set to a directory, builds the binary with -cover and
// has every run write its coverage counters there (go tool covdata).
const coverDirEnv = "ORCA_TUI_E2E_COVERDIR"

// goTool is the go command: `go test` puts its own GOROOT/bin first on
// the test binary's PATH.
func goTool() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return "go"
}

// buildBinary gives the path of the binary under test, built once per
// test process (TestMain may have started the build already).
func buildBinary(t *testing.T) string {
	t.Helper()
	binOnce.Do(build)
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binPath
}

func build() {
	binDir, binErr = os.MkdirTemp("", "orca-tui-bin")
	if binErr != nil {
		return
	}
	binPath = filepath.Join(binDir, "orca-tui")
	args := []string{"build", "-tags", "e2ehooks", "-o", binPath}
	if raceOn {
		args = append(args, "-race")
	}
	if os.Getenv(coverDirEnv) != "" {
		args = append(args, "-cover", "-coverpkg=github.com/marksabbath/orca-tui/...")
	}
	cmd := exec.Command(goTool(), append(args, "github.com/marksabbath/orca-tui/cmd/orca-tui")...)
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		binErr = fmt.Errorf("go build: %v\n%s", err, out)
	}
}

// prebuild starts the build while the serial tests run, when the -run
// filter can select a binary test: the parallel binary tests only start
// once every serial test is done.
func prebuild() {
	run := flag.Lookup("test.run").Value.String()
	if re, err := regexp.Compile(run); run != "" && (err != nil || !re.MatchString("TestBinary")) {
		return
	}
	go binOnce.Do(build)
}

// slow stretches deadlines under the race detector.
func slow(d time.Duration) time.Duration {
	if raceOn {
		return 3 * d
	}
	return d
}

// tui is one run of the binary on a PTY.
type tui struct {
	t         *testing.T
	rt        *fakeorca.Runtime
	cli       *fakeorca.CLI
	cmd       *exec.Cmd
	ptmx, tty *os.File
	home      string
	workspace string
	before    unix.Termios

	mu      sync.Mutex
	emu     *cvt.Emulator
	raw     bytes.Buffer
	changed chan struct{}

	done   chan struct{} // the session's shell ended
	pid    int           // the binary
	procs  []int         // the binary's descendants, from snapshot()
	exited bool
}

type runOpts struct {
	cols, rows int
	env        []string // extra environment
	args       []string // extra flags
	config     string   // config.toml (default: amber, osc52, fast polls)
}

func startTUI(t *testing.T, o runOpts) *tui {
	t.Helper()
	bin := buildBinary(t)
	if o.cols == 0 {
		o.cols, o.rows = 140, 36
	}
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	workspace := filepath.Join(home, "workspace")
	binDir := filepath.Join(home, "bin")
	cfgDir := filepath.Join(home, ".config", "orca-tui")
	for _, d := range []string{workspace, binDir, cfgDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fx := fixture()
	fx.Paths = map[string]string{}
	for _, b := range fx.Bots {
		if sel := b.WorkspaceSelector(); sel != "" {
			fx.Paths[sel] = workspace
		}
	}
	rt := fakeorca.Start(t, fx)
	cli := fakeorca.NewCLI(rt)
	sock := cli.Serve(t)

	// The fake `orca` is this test binary under that name (see TestMain).
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(binDir, "orca")); err != nil {
		t.Fatal(err)
	}
	// Clipboard and link openers that do nothing: the owner's clipboard and
	// browser stay out of reach even if a test copied or clicked a link.
	for _, name := range []string{"pbcopy", "pbpaste", "open", "xdg-open", "xclip", "xsel", "wl-copy", "wl-paste"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "theme = \"amber\"\nclipboard = \"osc52\"\nhyperlinks = \"off\"\n" +
		"[poll]\nchat_ms = 100\nbots_ms = 300\npanes_ms = 300\nterminal_ms = 200\n"
	if o.config != "" {
		cfg = o.config
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(o.cols), Rows: uint16(o.rows)}); err != nil {
		t.Fatal("size:", err)
	}
	h := &tui{t: t, rt: rt, cli: cli, ptmx: ptmx, tty: tty, home: home, workspace: workspace,
		emu: cvt.NewEmulator(o.cols, o.rows), changed: make(chan struct{}, 1), done: make(chan struct{})}
	before, err := unix.IoctlGetTermios(int(tty.Fd()), ioctlGetTermios)
	if err != nil {
		t.Fatal("termios before:", err)
	}
	h.before = *before

	// A clean environment: nothing of the owner's (no Orca session or
	// pairing variables, no ORCA_CLI_COMMAND, no real orca on PATH).
	env := []string{
		"HOME=" + home,
		"PATH=" + binDir + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"TERM=xterm-256color",
		"LANG=en_US.UTF-8",
		"SHELL=/bin/sh",
		"TMPDIR=" + os.TempDir(),
		"USER=e2e",
		fakeorca.BridgeEnv + "=" + sock,
	}
	if d := os.Getenv(coverDirEnv); d != "" {
		env = append(env, "GOCOVERDIR="+d)
	}
	if raceOn {
		// A race makes the exit code 66 (every test checks the code); the
		// program goes on so its own report still reaches the screen.
		env = append(env, "GORACE=exitcode=66")
	}
	env = append(env, o.env...)
	// A shell holds the session, as in a real terminal: the binary runs in
	// the foreground under it and the PTY outlives it, so its termios can be
	// checked afterwards. The shell then prints the exit code and waits.
	script := `"$@"; echo "` + exitMark + `$?"; exec sleep 600`
	args := append([]string{"-c", script, "sh", bin, "--runtime", rt.MetaPath}, o.args...)
	cmd := exec.Command("/bin/sh", args...)
	cmd.Env, cmd.Dir = env, home
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h.cmd = cmd
	go func() {
		_ = cmd.Wait()
		close(h.done)
	}()
	go h.readLoop()
	go h.answerLoop()
	t.Cleanup(h.cleanup)
	h.waitUntil("the binary to start under the shell", 10*time.Second, func() bool {
		kids := children(cmd.Process.Pid)
		if len(kids) == 1 {
			h.pid = kids[0]
		}
		return h.pid != 0
	})
	return h
}

// exitMark precedes the binary's exit code in the output.
const exitMark = "e2e-exit="

var exitCode = regexp.MustCompile(exitMark + `(\d+)`)

func (h *tui) readLoop() {
	buf := make([]byte, 32<<10)
	for {
		n, err := h.ptmx.Read(buf)
		if n > 0 {
			h.mu.Lock()
			h.raw.Write(buf[:n])
			_, _ = h.emu.Write(buf[:n])
			h.mu.Unlock()
			select {
			case h.changed <- struct{}{}:
			default:
			}
		}
		if err != nil {
			return
		}
	}
}

// answerLoop sends the emulator's replies to terminal queries back to the
// program, as a real terminal would.
func (h *tui) answerLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := h.emu.Read(buf)
		if n > 0 {
			_, _ = h.ptmx.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (h *tui) cleanup() {
	if h.pid != 0 && alive(h.pid) {
		_ = syscall.Kill(h.pid, syscall.SIGKILL)
	}
	_ = h.cmd.Process.Kill()
	<-h.done
	_ = h.tty.Close()
	_ = h.emu.Close()
	_ = h.ptmx.Close()
	for _, pid := range h.procs {
		_ = syscall.Kill(pid, syscall.SIGKILL) // never leave anything behind, even on failure
	}
}

// screen is the emulator's text, one string per row.
func (h *tui) screen() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.emu.String()
}

func (h *tui) rawOutput() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.raw.String()
}

// waitUntil waits for cond, waking on new output and every 25ms (for
// conditions outside the screen), up to a deadline.
func (h *tui) waitUntil(what string, d time.Duration, cond func() bool) {
	h.t.Helper()
	deadline := time.NewTimer(slow(d))
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case <-h.changed:
		case <-tick.C:
		case <-deadline.C:
			h.t.Fatalf("timed out waiting for %s; screen:\n%s", what, h.screen())
		}
	}
}

func (h *tui) waitText(s string) {
	h.t.Helper()
	h.waitUntil(fmt.Sprintf("%q on screen", s), 10*time.Second, func() bool { return strings.Contains(h.screen(), s) })
}

func (h *tui) typeKeys(s string) {
	h.t.Helper()
	if _, err := h.ptmx.Write([]byte(s)); err != nil {
		h.t.Fatal(err)
	}
}

// click presses and releases the left button on the first cell of s, as
// SGR mouse reports (the TUI turns on mouse mode 1006).
func (h *tui) click(s string) {
	h.t.Helper()
	x, y, ok := findCell(strings.Split(h.screen(), "\n"), s)
	if !ok {
		h.t.Fatalf("%q not on screen:\n%s", s, h.screen())
	}
	// SGR mouse reports count from 1.
	h.typeKeys(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1))
}

// insert types text into the focused chat's input. Bubble Tea reads a run
// of printable characters as one key event, so `i` goes alone first.
func (h *tui) insert(text string) {
	h.t.Helper()
	h.typeKeys("i")
	h.waitText("INSERT")
	h.typeKeys(text)
	h.waitText("› " + text)
}

func (h *tui) resize(cols, rows int) {
	h.t.Helper()
	h.mu.Lock()
	h.emu.Resize(cols, rows)
	h.mu.Unlock()
	// The kernel sends SIGWINCH to the program for the new size.
	if err := pty.Setsize(h.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
		h.t.Fatal("resize:", err)
	}
}

// waitExit waits for the binary to end and returns its exit code (128+n
// when a signal killed it).
func (h *tui) waitExit() int {
	h.t.Helper()
	var m []string
	h.waitUntil("the binary to exit", 10*time.Second, func() bool {
		m = exitCode.FindStringSubmatch(ansi.Strip(h.rawOutput()))
		return m != nil
	})
	code, _ := strconv.Atoi(m[1])
	h.exited = true
	return code
}

// snapshot records the binary's descendants (shells and their jobs), which
// must all be gone after it exits.
func (h *tui) snapshot() []int {
	h.t.Helper()
	var all []int
	queue := []int{h.pid}
	tree := processTree(h.t)
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, k := range tree[p] {
			all = append(all, k)
			queue = append(queue, k)
		}
	}
	h.procs = all
	return all
}

// processTree maps each pid to its children.
func processTree(t testing.TB) map[int][]int {
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		t.Fatal(err)
	}
	kids := map[int][]int{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		kids[ppid] = append(kids[ppid], pid)
	}
	return kids
}

func children(pid int) []int {
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if n, err := strconv.Atoi(f); err == nil {
			pids = append(pids, n)
		}
	}
	return pids
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

var decMode = regexp.MustCompile(`\x1b\[\?([0-9;]+)([hl])`)

// modes is the last state the program set for each DEC private mode.
func modes(raw string) map[int]byte {
	out := map[int]byte{}
	for _, m := range decMode.FindAllStringSubmatch(raw, -1) {
		for _, n := range strings.Split(m[1], ";") {
			v, _ := strconv.Atoi(n)
			out[v] = m[2][0]
		}
	}
	return out
}

// assertRestored checks what every way out must leave behind: the PTY's
// termios as it was, the alternate screen, mouse reporting and bracketed
// paste off, the cursor visible, and no process left over.
func (h *tui) assertRestored() {
	h.t.Helper()
	if !h.exited {
		h.t.Fatal("assertRestored before the binary exited")
	}
	if alive(h.pid) {
		h.t.Fatal("the binary is still running")
	}
	after, err := unix.IoctlGetTermios(int(h.tty.Fd()), ioctlGetTermios)
	if err != nil {
		h.t.Fatal("termios after:", err)
	}
	if after.Iflag != h.before.Iflag || after.Oflag != h.before.Oflag || after.Lflag != h.before.Lflag ||
		after.Cflag != h.before.Cflag || after.Cc != h.before.Cc {
		h.t.Errorf("termios not restored:\nbefore %+v\nafter  %+v", h.before, *after)
	}
	raw := h.rawOutput()
	m := modes(raw)
	if m[1049] != 'h' && !strings.Contains(raw, "\x1b[?1049h") {
		h.t.Error("the program never entered the alternate screen: the check below proves nothing")
	}
	for _, mode := range []int{1049, 1000, 1002, 1003, 1006, 2004} {
		if m[mode] == 'h' {
			h.t.Errorf("DEC mode %d left on", mode)
		}
	}
	if m[25] == 'l' {
		h.t.Error("cursor left hidden")
	}
	h.mu.Lock()
	altScreen, hidden := h.emu.IsAltScreen(), h.emu.CursorHidden()
	h.mu.Unlock()
	if altScreen || hidden {
		h.t.Errorf("emulator: alt screen %v, cursor hidden %v", altScreen, hidden)
	}
	deadline := time.Now().Add(slow(5 * time.Second))
	for _, pid := range h.procs {
		for alive(pid) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if alive(pid) {
			h.t.Errorf("process %d (a descendant of the binary) is still running", pid)
		}
	}
}

func (h *tui) mustSnapshotAtLeast(n int) {
	h.t.Helper()
	if got := h.snapshot(); len(got) < n {
		h.t.Fatalf("expected at least %d descendants (shell and job), got %v", n, got)
	}
}

// openShell starts a local terminal (ctrl+b c) and waits for its prompt.
func (h *tui) openShell() {
	h.t.Helper()
	h.typeKeys("\x02c")
	h.waitText("TERM · ATLAS")
	h.typeKeys("echo ready-$((6*7))\r")
	h.waitText("ready-42")
}

// startJob runs two long sleeps in the focused local terminal and waits
// until both run: one in the background that ignores SIGHUP, and one in the
// foreground. The kernel's hangup when the PTY closes would end the second
// by itself, but only the TUI's shutdown (SIGKILL after the grace period)
// ends the first: if any way out skipped it, the job would be left over.
func (h *tui) startJob() {
	h.t.Helper()
	h.typeKeys("(trap '' HUP; exec sleep 300) & sleep 301\r")
	h.waitUntil("both sleeps running under the shell", 10*time.Second, func() bool { return len(h.snapshot()) >= 3 })
}

func TestBinaryFirstPaintNavigateSendAndQuit(t *testing.T) {
	t.Parallel()
	h := startTUI(t, runOpts{})
	for _, s := range []string{"BOTS", "Atlas", "Beacon", "ATLAS · HOME", "Morning summary is ready", "Pick a launch date"} {
		h.waitText(s)
	}
	if strings.Contains(h.rawOutput(), fakeorca.Token) {
		t.Fatal("the token reached the terminal")
	}
	// Navigate: pick Beacon's "Garden plan" in the sidebar and open it.
	// Click only once every bot's chats are listed: rows still arriving
	// would shift the sidebar under the click.
	h.waitUntil("the whole sidebar", 10*time.Second, func() bool {
		s := h.screen()
		return strings.Contains(s, "Release notes") && strings.Contains(s, "Garden plan") && strings.Count(s, "├ Home") == 2
	})
	h.click("Garden plan")
	h.typeKeys("\r")
	h.waitText("BEACON · GARDEN PLAN")
	h.waitText("Tomatoes go in the south bed.")

	// Send a message: the write goes through ExecRunner and the fake orca.
	h.insert("binary says hi")
	h.typeKeys("\r")
	h.waitUntil("agent send through the CLI", 10*time.Second, func() bool { return len(h.cli.Writes()) == 1 })
	want := []string{"agent", "send", "--id=c-beacon-garden", "--text=binary says hi", "--json"}
	if got := h.cli.Writes()[0]; !slices.Equal(got, want) {
		t.Fatalf("write = %q, want %q", got, want)
	}
	h.waitText("message sent")
	h.typeKeys("\x1b") // leave INSERT; alone, or Esc q would read as alt+q
	h.waitText("NORMAL")
	h.typeKeys("q")
	if code := h.waitExit(); code != 0 {
		t.Fatalf("exit code %d after q; output tail:\n%s", code, tail(h.rawOutput()))
	}
	h.assertRestored()
	if _, err := os.Stat(filepath.Join(h.home, ".config", "orca-tui", "state.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestBinaryFailedSendThroughTheRealRunner(t *testing.T) {
	t.Parallel()
	h := startTUI(t, runOpts{})
	h.waitText("ATLAS · HOME")
	h.cli.SetFail("agent send", errors.New("refused by the fake"))
	h.insert("not today")
	h.typeKeys("\r")
	h.waitText("write failed")
	h.waitText("› not today") // the text is back in the input
	h.typeKeys("\x03")        // ctrl+c quits
	if code := h.waitExit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	h.assertRestored()
}

func TestBinaryFollowsTheWindowSize(t *testing.T) {
	t.Parallel()
	h := startTUI(t, runOpts{cols: 100, rows: 30})
	h.waitText("ATLAS · HOME")
	widest := func() int {
		n := 0
		for _, l := range strings.Split(h.screen(), "\n") {
			n = max(n, ansi.StringWidth(strings.TrimRight(l, " ")))
		}
		return n
	}
	if w := widest(); w > 100 {
		t.Fatalf("frame %d cells wide on a 100-column terminal", w)
	}
	h.resize(150, 40)
	h.waitUntil("a frame drawn for 150 columns", 10*time.Second, func() bool { return widest() > 120 })
	h.resize(80, 24)
	h.waitUntil("a frame drawn for 80 columns", 10*time.Second, func() bool {
		rows := strings.Split(h.screen(), "\n")
		return widest() <= 80 && len(rows) == 24 && strings.TrimSpace(rows[23]) != ""
	})
	h.typeKeys("q")
	h.waitExit()
	h.assertRestored()
}

func TestBinaryLocalTerminalAndQuitWithAJobRunning(t *testing.T) {
	t.Parallel()
	h := startTUI(t, runOpts{})
	h.waitText("ATLAS · HOME")
	h.openShell()
	h.typeKeys(`echo "dir=$(basename "$PWD")"` + "\r") // the bot's workspace
	h.waitText("dir=workspace")
	h.startJob()
	h.mustSnapshotAtLeast(3)

	// Keys go to the shell: ctrl+b ← moves the focus to the chat, where q
	// quits, after asking because a program is running.
	h.typeKeys("\x02\x1b[D")
	h.typeKeys("q")
	h.waitText("Quit and stop it?")
	h.typeKeys("y")
	if code := h.waitExit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	h.assertRestored()
}

func TestBinarySignalsQuitCleanly(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			h := startTUI(t, runOpts{})
			h.waitText("ATLAS · HOME")
			h.openShell()
			h.startJob()
			if err := syscall.Kill(h.pid, sig); err != nil {
				t.Fatal(err)
			}
			if code := h.waitExit(); code != 0 {
				t.Fatalf("exit code %d after %v; output tail:\n%s", code, sig, tail(h.rawOutput()))
			}
			h.assertRestored()
		})
	}
}

func TestBinaryPanicsRestoreTheTerminal(t *testing.T) {
	t.Parallel()
	cases := []struct{ mode, want string }{
		{"update", "e2e: panic inside Update"},
		{"background", "e2e: panic in a background goroutine"},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			t.Parallel()
			h := startTUI(t, runOpts{env: []string{"ORCA_TUI_E2E_PANIC=" + c.mode}})
			h.waitText("ATLAS · HOME")
			h.openShell()
			h.startJob()
			h.typeKeys("\x02") // leave the shell's keys: the next key goes to the TUI
			h.typeKeys("\x1b[24~")
			code := h.waitExit()
			if code == 0 {
				t.Fatal("a panic must end with a non-zero exit code")
			}
			if !strings.Contains(h.rawOutput(), c.want) {
				t.Fatalf("the panic is not reported; output tail:\n%s", tail(h.rawOutput()))
			}
			checkRaces(t, h.rawOutput(), c.mode == "update")
			h.assertRestored()
		})
	}
}

// The command line: a bad flag exits 2 with one message, -h exits 0.
func TestBinaryCommandLine(t *testing.T) {
	t.Parallel()
	bin := buildBinary(t)
	run := func(args ...string) (int, string) {
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), string(out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, string(out)
	}
	code, out := run("--no-such-flag")
	if code != 2 || strings.Count(out, "no-such-flag") != 1 || strings.Contains(out, "orca-tui: ") {
		t.Fatalf("bad flag: exit %d, output %q", code, out)
	}
	if code, out := run("-h"); code != 0 || !strings.Contains(out, "-screen") {
		t.Fatalf("-h: exit %d, output %q", code, out)
	}
	if code, out := run("--screen", "--runtime", "/nonexistent/orca-runtime.json", "--width", "60", "--height", "8"); code != 0 || !strings.Contains(out, "BOTS") {
		t.Fatalf("--screen without Orca still draws: exit %d, output %q", code, out)
	}
}

// Without the runtime socket (and with a broken config), the binary warns
// about the config, starts on defaults and reads through the CLI: here the
// fake orca on PATH, with the real CLI's shapes (bot list without chat ids
// or needs-you counts). The startup check passes through the CLI too, so
// there is no "not reachable" warning.
func TestBinaryWithoutTheRuntimeReadsThroughTheCLI(t *testing.T) {
	t.Parallel()
	h := startTUI(t, runOpts{args: []string{"--runtime", "/nonexistent/orca-runtime.json"}, config: "theme = = broken\n"})
	h.waitText("ATLAS · HOME")
	h.waitText("Morning summary is ready") // the Home opens though the CLI's bot list has no chat id
	h.waitText("via cli")
	raw := ansi.Strip(h.rawOutput())
	for _, w := range []string{"orca-tui: config:", "(using defaults)"} {
		if !strings.Contains(raw, w) {
			t.Errorf("%q not printed before the TUI started", w)
		}
	}
	if len(h.cli.Reads()) == 0 {
		t.Fatal("no read went through the CLI")
	}
	if h.rt.Count("bots.list") != 0 {
		t.Fatal("the socket was used")
	}
	h.typeKeys("q")
	if code := h.waitExit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	h.assertRestored()
}

// checkRaces fails on any race the race-built binary reported, except the
// known one in Bubble Tea v1.3.11 itself when tolerated: after a panic in
// Update, its recovery (recoverFromPanic → shutdown(kill=true)) closes the
// input reader without waiting for its read loop (muesli/cancelreader).
// Our own stop after a background panic avoids it (stopProgram).
func checkRaces(t *testing.T, out string, tolerateUpstream bool) {
	t.Helper()
	reports := strings.Split(ansi.Strip(out), "WARNING: DATA RACE")[1:]
	for _, r := range reports {
		if tolerateUpstream && strings.Contains(r, "muesli/cancelreader") && strings.Contains(r, "recoverFromPanic") {
			t.Log("known Bubble Tea race after a panic in Update (upstream): tolerated")
			continue
		}
		t.Errorf("data race in the binary:\n%s", r)
	}
}

// The release binary has no crash trigger: F12 does nothing there.
func TestReleaseBuildHasNoCrashTrigger(t *testing.T) {
	t.Parallel()
	out, err := exec.Command(goTool(), "list", "-f", "{{.GoFiles}}", "github.com/marksabbath/orca-tui/cmd/orca-tui").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "e2ehooks.go") {
		t.Fatalf("e2ehooks.go is part of the default build: %s", out)
	}
}

func tail(s string) string {
	s = ansi.Strip(s)
	if len(s) > 4000 {
		s = s[len(s)-4000:]
	}
	return s
}
