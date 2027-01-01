// Package localterm runs a program (the user's shell) on a local
// pseudo-terminal and keeps its screen in a VT emulator (charm.land/cvt).
//
// The host terminal never sees the program's bytes: Render draws the
// emulator's cells, so only SGR color/attribute sequences built here reach
// the screen. Titles, OSC 52 clipboard writes, OSC 8 links and every other
// control sequence stop at the emulator.
//
// Plumbing, per terminal:
//
//	PTY master ──read──▶ emulator (under mu) ──▶ Notify (coalesced, one per frame)
//	keys/paste ──▶ emulator encodes ──▶ pipe ──copier──▶ input queue ──writer──▶ PTY master
//
// The copier always drains the emulator's pipe into a bounded in-memory
// queue, so encoding a key (or answering a query while parsing output)
// never waits on the program reading its input.
package localterm

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

// DefaultScrollback is how many lines scrolled off the top are kept per
// terminal when Options.Scrollback is 0.
const DefaultScrollback = 2000

// maxInput bounds the bytes waiting to be written to the program (a huge
// paste into a program that is not reading). Past it, input is dropped.
const maxInput = 8 << 20

var (
	// FrameInterval is the shortest time between two Notify calls.
	FrameInterval = 16 * time.Millisecond
	// KillGrace is how long Close waits after SIGHUP before SIGKILL.
	KillGrace = time.Second
)

// Options describes the program to start.
type Options struct {
	Argv       []string
	Dir        string
	Env        []string // nil: Environ(os.Environ())
	Cols, Rows int
	Scrollback int // lines; 0: DefaultScrollback
	// Notify is called from a background goroutine after the screen
	// changed (at most once per FrameInterval) and once after the program
	// exits. It must not block for long.
	Notify func()
	// OnPanic receives a panic (value and stack) raised in one of the
	// terminal's goroutines, Notify included, which would otherwise end the
	// process without the caller restoring the host terminal or stopping
	// its shells. It is called from that goroutine, which then ends. Nil:
	// the panic propagates and ends the process.
	OnPanic func(v any, stack []byte)
}

// Term is one running program on a PTY.
type Term struct {
	mu         sync.Mutex
	emu        *cvt.Emulator
	cols, rows int
	mouse      uint8 // bit set of the mouse tracking modes turned on
	gen        uint64
	cache      *cached
	closed     bool

	ptmx *os.File
	dev  uint64 // the PTY's terminal side, to find the session's processes
	cmd  *exec.Cmd
	pid  int
	in   *inputQueue

	dirty    chan struct{}
	done     chan struct{} // closed when the program exits
	reaped   chan struct{} // closed when Close has finished killing
	exitCode int

	closeOnce sync.Once
	onPanic   func(v any, stack []byte)
}

type cached struct {
	gen  uint64
	view View
	r    Rendered
}

// Start runs o.Argv on a new PTY of o.Cols × o.Rows in o.Dir, as the
// leader of a new session with the PTY as its controlling terminal.
func Start(o Options) (*Term, error) {
	if len(o.Argv) == 0 || o.Argv[0] == "" {
		return nil, errors.New("no program to run")
	}
	if o.Dir != "" {
		fi, err := os.Stat(o.Dir)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", o.Dir)
		}
	}
	cols, rows := max(o.Cols, 1), max(o.Rows, 1)
	env := o.Env
	if env == nil {
		env = Environ(os.Environ())
	}
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, fmt.Errorf("open pty: %w", err)
	}
	if ptmx, err = nonBlocking(ptmx); err != nil {
		_ = tty.Close()
		return nil, fmt.Errorf("open pty: %w", err)
	}
	if err := setSize(ptmx, cols, rows); err != nil {
		_ = ptmx.Close()
		_ = tty.Close()
		return nil, fmt.Errorf("pty size: %w", err)
	}
	cmd := exec.Command(o.Argv[0], o.Argv[1:]...)
	cmd.Dir, cmd.Env = o.Dir, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = ptmx.Close()
		_ = tty.Close()
		return nil, err
	}
	dev := ttyDevice(tty)
	_ = tty.Close() // the child has its own copy

	sb := o.Scrollback
	if sb <= 0 {
		sb = DefaultScrollback
	}
	t := &Term{
		emu:     cvt.NewEmulator(cols, rows),
		cols:    cols,
		rows:    rows,
		ptmx:    ptmx,
		dev:     dev,
		cmd:     cmd,
		pid:     cmd.Process.Pid,
		in:      newInputQueue(),
		dirty:   make(chan struct{}, 1),
		done:    make(chan struct{}),
		reaped:  make(chan struct{}),
		onPanic: o.OnPanic,
	}
	t.emu.SetScrollbackSize(sb)
	t.emu.SetCallbacks(cvt.Callbacks{
		// Called while parsing output, under mu.
		EnableMode:  func(m ansi.Mode) { t.mouse |= mouseBit(m) },
		DisableMode: func(m ansi.Mode) { t.mouse &^= mouseBit(m) },
	})
	go t.readLoop()
	go t.copyInput()
	go t.writeLoop()
	go t.waitLoop()
	if o.Notify != nil {
		go t.notifier(o.Notify)
	}
	return t, nil
}

// recoverPanic, deferred first in each of the terminal's goroutines, hands
// a panic to Options.OnPanic (or lets it go on when there is none).
func (t *Term) recoverPanic() {
	if t.onPanic == nil {
		return
	}
	if v := recover(); v != nil {
		t.onPanic(v, debug.Stack())
	}
}

func mouseBit(m ansi.Mode) uint8 {
	switch m {
	case ansi.ModeMouseX10:
		return 1
	case ansi.ModeMouseNormal:
		return 2
	case ansi.ModeMouseHighlight:
		return 4
	case ansi.ModeMouseButtonEvent:
		return 8
	case ansi.ModeMouseAnyEvent:
		return 16
	}
	return 0
}

// readLoop feeds the program's output to the emulator.
func (t *Term) readLoop() {
	defer t.recoverPanic()
	buf := make([]byte, 32<<10)
	for {
		n, err := t.ptmx.Read(buf)
		if n > 0 {
			t.feed(buf[:n])
			t.markDirty()
		}
		if err != nil {
			return
		}
	}
}

// feed parses output into the emulator. The deferred unlock keeps a panic
// while parsing (handed to OnPanic) from leaving mu locked, which would
// hang the Close that follows.
func (t *Term) feed(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = t.emu.Write(p)
	t.gen++
}

// copyInput moves what the emulator encodes (keys, pastes, replies to
// queries) into the input queue.
func (t *Term) copyInput() {
	defer t.recoverPanic()
	buf := make([]byte, 4096)
	for {
		n, err := t.emu.Read(buf)
		if n > 0 {
			t.in.push(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// writeLoop writes queued input to the program; it may block on a
// program that does not read, without holding anything else up.
func (t *Term) writeLoop() {
	defer t.recoverPanic()
	for {
		chunk, ok := t.in.pop()
		if !ok {
			return
		}
		for len(chunk) > 0 {
			n, err := t.ptmx.Write(chunk)
			if err != nil {
				return
			}
			chunk = chunk[n:]
		}
	}
}

func (t *Term) waitLoop() {
	defer t.recoverPanic()
	err := t.cmd.Wait()
	code := 0
	if err != nil {
		code = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				code = 128 + int(ws.Signal())
			} else {
				code = ee.ExitCode()
			}
		}
	}
	t.mu.Lock()
	t.exitCode = code
	t.mu.Unlock()
	close(t.done)
}

func (t *Term) markDirty() {
	select {
	case t.dirty <- struct{}{}:
	default:
	}
}

// notifier calls fn after output, at most once per FrameInterval, and once
// more after the program exits.
func (t *Term) notifier(fn func()) {
	defer t.recoverPanic()
	for {
		select {
		case <-t.dirty:
		case <-t.done:
			time.Sleep(FrameInterval) // let the last output land
			fn()
			return
		}
		fn()
		time.Sleep(FrameInterval)
	}
}

// Pid is the program's process id (the session and process group leader).
func (t *Term) Pid() int { return t.pid }

// Done is closed when the program exits.
func (t *Term) Done() <-chan struct{} { return t.done }

// Exited reports the exit code (128+signal when killed by a signal) once
// the program has exited.
func (t *Term) Exited() (code int, done bool) {
	select {
	case <-t.done:
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.exitCode, true
	default:
		return 0, false
	}
}

// Size is the current terminal size.
func (t *Term) Size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cols, t.rows
}

// Resize changes the emulator and PTY size; the kernel sends the program
// SIGWINCH.
func (t *Term) Resize(cols, rows int) {
	cols, rows = max(cols, 1), max(rows, 1)
	t.mu.Lock()
	defer t.mu.Unlock()
	if cols == t.cols && rows == t.rows {
		return
	}
	t.cols, t.rows = cols, rows
	t.emu.Resize(cols, rows)
	t.gen++
	if !t.closed {
		_ = setSize(t.ptmx, cols, rows)
	}
}

// SendKey sends a key, encoded for the program's current modes
// (application cursor keys, keypad).
func (t *Term) SendKey(k cvt.KeyPressEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.SendKey(k)
}

// SendText sends bytes as typed (control characters included).
func (t *Term) SendText(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.SendText(s)
}

// Paste sends pasted text: escape and other control characters are
// dropped (so the text cannot end a bracketed paste early or inject
// sequences), newlines become carriage returns, and the whole is wrapped
// in bracketed-paste markers when the program asked for them.
func (t *Term) Paste(s string) {
	s = cleanPaste(s)
	if s == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.Paste(s)
}

func cleanPaste(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\r")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteByte('\r')
		case r == '\t' || r == '\r':
			b.WriteRune(r)
		case unsafeRune(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MouseEnabled reports whether the program turned on mouse tracking.
func (t *Term) MouseEnabled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mouse != 0
}

// AltScreen reports whether the program is on the alternate screen.
func (t *Term) AltScreen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.IsAltScreen()
}

// SendWheel sends a wheel turn at cell (x, y) of the terminal when the
// program asked for mouse events, and reports whether it did.
func (t *Term) SendWheel(x, y int, up bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.mouse == 0 {
		return false
	}
	b := cvt.MouseWheelDown
	if up {
		b = cvt.MouseWheelUp
	}
	t.emu.SendMouse(cvt.MouseWheel{X: x, Y: y, Button: b})
	return true
}

// ScrollbackLen is how many lines are kept above the screen.
func (t *Term) ScrollbackLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.ScrollbackLen()
}

// Dropped is how many input bytes were dropped because the program was not
// reading and the queue was full.
func (t *Term) Dropped() int64 { return t.in.droppedBytes() }

// Render draws the screen (or, with v.Offset, a window scrolled back into
// the history). Unchanged output and view give the previous result back.
func (t *Term) Render(v View) Rendered {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.cache; c != nil && c.gen == t.gen && c.view == v {
		return c.r
	}
	r := renderEmu(t.emu, v)
	t.cache = &cached{gen: t.gen, view: v, r: r}
	return r
}

// Busy reports whether something other than the shell itself is in the
// foreground (a program running), and its name when known.
func (t *Term) Busy() (name string, busy bool) {
	select {
	case <-t.done:
		return "", false
	default:
	}
	// Under mu: Close marks the terminal closed (under mu) before it
	// closes the master.
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return "", false
	}
	fg, err := foregroundGroup(t.ptmx)
	t.mu.Unlock()
	if err != nil || fg <= 0 || fg == t.pid {
		return "", false
	}
	// A program's name is its file name, which may hold any byte; it is
	// drawn in the pane title and the quit question.
	name = cleanName(processName(fg))
	if name == "" {
		name = "a program"
	}
	return name, true
}

// cleanName drops control characters and bidi overrides from a name.
func cleanName(s string) string {
	return strings.Map(func(r rune) rune {
		if unsafeRune(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// Close ends the terminal: SIGHUP (and SIGCONT, for stopped jobs) to every
// process of the session, the PTY master closed, then SIGKILL after
// KillGrace for whatever is still there. It does not block; Wait does.
//
// Only the session's processes are reached. One that left it (setsid, a
// daemon that detaches itself, nohup plus setsid) is in no group known
// here and no longer has the PTY as its controlling terminal, so it keeps
// running after Close and after the TUI quits.
func (t *Term) Close() {
	t.closeOnce.Do(func() {
		groups := t.groups()
		for _, g := range groups {
			_ = syscall.Kill(-g, syscall.SIGHUP)
			_ = syscall.Kill(-g, syscall.SIGCONT)
		}
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		_ = t.ptmx.Close()
		t.in.close()
		_ = t.emu.Close()
		go func() {
			defer t.recoverPanic()
			t.reap(groups)
		}()
	})
}

// groups is every process group to signal: the shell's, the foreground
// one, and those of every process in the session.
func (t *Term) groups() []int {
	seen := map[int]bool{t.pid: true}
	out := []int{t.pid}
	add := func(g int) {
		if g > 1 && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	if fg, err := foregroundGroup(t.ptmx); err == nil {
		add(fg)
	}
	for _, p := range sessionMembers(t.pid, t.dev) {
		add(p.pgid)
	}
	return out
}

// reap waits for every known process group to empty, sending SIGKILL to
// what is left once KillGrace has passed. Groups are checked directly:
// once the shell is gone the others lose their controlling terminal and
// no longer show up as session members.
func (t *Term) reap(groups []int) {
	defer close(t.reaped)
	deadline := time.Now().Add(KillGrace)
	left := func() []int {
		var out []int
		for _, g := range groups {
			if groupAlive(g) {
				out = append(out, g)
			}
		}
		return out
	}
	for {
		alive := left()
		select {
		case <-t.done:
			if len(alive) == 0 {
				return
			}
		default:
		}
		if time.Now().After(deadline) {
			for _, g := range alive {
				_ = syscall.Kill(-g, syscall.SIGKILL)
			}
			for _, p := range sessionMembers(t.pid, t.dev) {
				_ = syscall.Kill(p.pid, syscall.SIGKILL)
			}
			select {
			case <-t.done:
			case <-time.After(2 * time.Second):
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Wait waits up to d for the program to exit (and, after Close, for the
// session to be killed) and reports whether it did.
func (t *Term) Wait(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-t.done:
	case <-timer.C:
		return false
	}
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if !closed {
		return true
	}
	select {
	case <-t.reaped:
		return true
	case <-timer.C:
		return false
	}
}

// --- input queue -------------------------------------------------------------

type inputQueue struct {
	mu      sync.Mutex
	buf     []byte
	closed  bool
	dropped int64
	wake    chan struct{}
}

func newInputQueue() *inputQueue { return &inputQueue{wake: make(chan struct{}, 1)} }

func (q *inputQueue) push(p []byte) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if len(q.buf)+len(p) > maxInput {
		q.dropped += int64(len(p))
		q.mu.Unlock()
		return
	}
	q.buf = append(q.buf, p...)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// pop waits for queued bytes; false once the queue is closed.
func (q *inputQueue) pop() ([]byte, bool) {
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return nil, false
		}
		if len(q.buf) > 0 {
			b := q.buf
			q.buf = nil
			q.mu.Unlock()
			return b, true
		}
		q.mu.Unlock()
		<-q.wake
	}
}

func (q *inputQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *inputQueue) droppedBytes() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

// --- environment -------------------------------------------------------------

// dropEnv: variables that describe the host terminal, the Orca or agent
// session the TUI itself runs in, or an Orca pairing, which a new shell is
// not part of. API keys, ORCA_ENVIRONMENT and the user's own settings stay.
var dropEnv = map[string]bool{
	"TERM_PROGRAM_VERSION": true, "LC_TERMINAL": true, "LC_TERMINAL_VERSION": true,
	"ITERM_SESSION_ID": true, "ITERM_PROFILE": true, "KITTY_WINDOW_ID": true, "KITTY_PID": true,
	"KITTY_LISTEN_ON": true, "WEZTERM_PANE": true, "WEZTERM_EXECUTABLE": true, "TMUX": true,
	"TMUX_PANE": true, "STY": true, "WINDOWID": true, "COLUMNS": true, "LINES": true,
	"ORCA_TERMINAL_HANDLE": true, "ORCA_AGENT_SESSION_ID": true, "ORCA_STRUCTURED_SESSION": true,
	"ORCA_AGENT_SESSION_SPAWN_TOKEN": true,
	// The agent session the TUI may run in (a Claude Code session's
	// identity and messaging channel) and Orca pairing codes: a shell the
	// owner opens is not that session and must not act as it.
	"CLAUDE_CODE_SESSION_ID": true, "CLAUDE_CODE_MESSAGING_TOKEN": true, "CLAUDE_CODE_MESSAGING_SOCKET": true,
	"ORCA_PAIRING_CODE": true, "ORCA_REMOTE_PAIRING": true,
}

// Environ is base with the terminal's own variables set (TERM,
// COLORTERM, TERM_PROGRAM) and the host terminal's and Orca session's
// removed.
func Environ(base []string) []string {
	out := make([]string, 0, len(base)+3)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case dropEnv[k], k == "TERM", k == "COLORTERM", k == "TERM_PROGRAM":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=orca-tui")
}

// DefaultShell is $SHELL as an interactive login shell, or the first of
// zsh, bash, sh that exists. A relative $SHELL is ignored.
func DefaultShell(getenv func(string) string) []string {
	exists := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && !fi.IsDir()
	}
	if s := getenv("SHELL"); filepath.IsAbs(s) && exists(s) {
		return []string{s, "-l", "-i"}
	}
	for _, s := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if exists(s) {
			return []string{s, "-l", "-i"}
		}
	}
	return []string{"/bin/sh", "-i"}
}
