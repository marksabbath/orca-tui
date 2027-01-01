package e2e

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/fakeorca"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/ui"
)

func TestMain(m *testing.M) {
	// Run as `orca` by the binary under test (binary_test.go): be the fake
	// CLI, forwarding to the test's fakeorca.CLI.
	if sock := os.Getenv(fakeorca.BridgeEnv); sock != "" && filepath.Base(os.Args[0]) == "orca" {
		os.Exit(fakeorca.RunBridge(sock, os.Args[1:], os.Stdout, os.Stderr))
	}
	// Colors on, so frames carry real escape sequences to check.
	lipgloss.SetColorProfile(termenv.TrueColor)
	flag.Parse()
	prebuild()
	code := m.Run()
	binOnce.Do(func() {}) // waits for a build still running
	if binDir != "" {
		os.RemoveAll(binDir)
	}
	os.Exit(code)
}

var now = time.Date(2027, 2, 10, 10, 0, 0, 0, time.Local)

// fakeClip is an in-memory clipboard.
type fakeClip struct {
	mu   sync.Mutex
	text string
}

func (c *fakeClip) Copy(s string) error { c.mu.Lock(); c.text = s; c.mu.Unlock(); return nil }
func (c *fakeClip) Paste() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}

type fakeOpener struct{ opened []string }

func (o *fakeOpener) Open(u string) error { o.opened = append(o.opened, u); return nil }

// harness drives the real model: messages in, frames out. Commands run
// synchronously; timers are held until poll() fires them.
type harness struct {
	t        *testing.T
	rt       *fakeorca.Runtime
	cli      *fakeorca.CLI
	client   *orca.Client
	fallback *orca.FallbackReader
	clip     *fakeClip
	opener   *fakeOpener
	dir      string
	m        tea.Model
	ticks    []func(time.Time) tea.Msg
	quit     bool
	w, h     int
	// msgs: what background goroutines (local terminals) send the program.
	msgs chan tea.Msg
	// workspace is the directory every bot's folder workspace points at.
	workspace string
}

type setup struct {
	theme  string
	width  int
	height int
	shell  []string // what ctrl+b c runs (default: /bin/sh -i)
}

func newHarness(t *testing.T, fx fakeorca.Fixture, s setup) *harness {
	t.Helper()
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	workspace, _ = filepath.EvalSymlinks(workspace)
	if fx.Paths == nil {
		fx.Paths = map[string]string{}
		for _, b := range fx.Bots {
			if sel := b.WorkspaceSelector(); sel != "" {
				fx.Paths[sel] = workspace
			}
		}
	}
	rt := fakeorca.Start(t, fx)
	h := &harness{t: t, rt: rt, cli: fakeorca.NewCLI(rt), clip: &fakeClip{}, opener: &fakeOpener{}, dir: dir,
		w: 150, h: 40, msgs: make(chan tea.Msg, 1<<14), workspace: workspace}
	if s.width > 0 {
		h.w = s.width
	}
	if s.height > 0 {
		h.h = s.height
	}
	h.client = orca.NewClient(rt.MetaPath)
	h.client.Timeout = 2 * time.Second
	h.fallback = &orca.FallbackReader{Primary: &orca.SocketReader{Client: h.client}, Secondary: &orca.CLIReader{Runner: h.cli}}
	shell := s.shell
	if shell == nil {
		shell = []string{"/bin/sh", "-i"}
	}
	theme := s.theme
	if theme == "" {
		theme = "amber"
	}
	cfgPath := filepath.Join(h.dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(fmt.Sprintf("theme = %q\n", theme)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	h.m = ui.New(ui.Options{
		Reader:     h.fallback,
		Writer:     &orca.CLIWriter{Runner: h.cli, Socket: h.client},
		Config:     cfg,
		ConfigPath: cfgPath,
		StatePath:  filepath.Join(h.dir, "state.json"),
		Fallback:   h.fallback.UsingFallback,
		Clipboard:  h.clip,
		Opener:     h.opener,
		Now:        func() time.Time { return now },
		Tick: func(_ time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
			h.ticks = append(h.ticks, fn)
			return nil
		},
		Shell: shell,
		Send: func(msg tea.Msg) {
			select {
			case h.msgs <- msg:
			default: // a full queue only drops repaint hints
			}
		},
	})
	t.Cleanup(func() { h.model().Shutdown(5 * time.Second) })
	h.send(tea.WindowSizeMsg{Width: h.w, Height: h.h})
	h.run(h.m.Init())
	return h
}

// run executes cmd and everything its messages lead to.
func (h *harness) run(cmd tea.Cmd) {
	h.t.Helper()
	queue := []tea.Cmd{cmd}
	for n := 0; len(queue) > 0; n++ {
		if n > 20000 {
			h.t.Fatal("command chain never settled")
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
		case tea.QuitMsg:
			h.quit = true
		default:
			var next tea.Cmd
			h.m, next = h.m.Update(msg)
			queue = append(queue, next)
		}
	}
}

func (h *harness) model() *ui.Model { return h.m.(*ui.Model) }

// waitFor delivers what local terminals send until cond holds (or fails
// the test after 15 s). It returns the longest Update+View it saw.
func (h *harness) waitFor(what string, cond func() bool) time.Duration {
	h.t.Helper()
	var worst time.Duration
	deadline := time.Now().Add(slow(15 * time.Second))
	for !cond() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s; frame:\n%s", what, h.text())
		}
		select {
		case msg := <-h.msgs:
			t0 := time.Now()
			h.send(msg)
			h.raw()
			worst = max(worst, time.Since(t0))
		case <-time.After(20 * time.Millisecond):
		}
	}
	return worst
}

// waitText waits until s is on screen.
func (h *harness) waitText(s string) {
	h.t.Helper()
	h.waitFor(fmt.Sprintf("%q", s), func() bool { _, _, ok := h.find(s); return ok })
}

// typeLine types a command into the focused terminal and presses Enter.
func (h *harness) typeLine(s string) {
	h.t.Helper()
	h.keys(s, "enter")
}

// send delivers messages (keys, mouse, sizes) one by one.
func (h *harness) send(msgs ...tea.Msg) {
	h.t.Helper()
	for _, msg := range msgs {
		var cmd tea.Cmd
		h.m, cmd = h.m.Update(msg)
		h.run(cmd)
	}
}

// poll fires every pending timer once (each re-arms itself).
func (h *harness) poll() {
	h.t.Helper()
	pending := h.ticks
	h.ticks = nil
	for _, fn := range pending {
		msg := fn(now)
		h.run(func() tea.Msg { return msg })
	}
}

var named = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "backspace": tea.KeyBackspace,
	"left": tea.KeyLeft, "right": tea.KeyRight, "up": tea.KeyUp, "down": tea.KeyDown,
	"ctrl+b": tea.KeyCtrlB, "ctrl+c": tea.KeyCtrlC, "space": tea.KeySpace,
}

// keys sends each argument as one key: a named key ("enter", "ctrl+b")
// or literal characters, one key per rune.
func (h *harness) keys(ks ...string) {
	h.t.Helper()
	for _, k := range ks {
		if kt, ok := named[k]; ok {
			h.send(tea.KeyMsg{Type: kt})
			continue
		}
		for _, r := range k {
			h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
}

// paste sends a bracketed paste.
func (h *harness) paste(s string) {
	h.t.Helper()
	h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
}

func (h *harness) click(x, y int) {
	h.t.Helper()
	h.send(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft},
		tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonNone})
}

func (h *harness) drag(x1, y1, x2, y2 int) {
	h.t.Helper()
	h.send(tea.MouseMsg{X: x1, Y: y1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	h.send(tea.MouseMsg{X: x2, Y: y2, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	h.send(tea.MouseMsg{X: x2, Y: y2, Action: tea.MouseActionRelease, Button: tea.MouseButtonNone})
}

func (h *harness) raw() string { return h.m.View() }

// screen is the frame as plain text, one string per row.
func (h *harness) screen() []string { return strings.Split(ansi.Strip(h.raw()), "\n") }

func (h *harness) text() string { return strings.Join(h.screen(), "\n") }

// find returns the cell of the first occurrence of s on screen.
func (h *harness) find(s string) (int, int, bool) { return findCell(h.screen(), s) }

// findCell is the cell (0-based column and row) of the first occurrence of
// s in the plain rows of a frame.
func findCell(rows []string, s string) (x, y int, ok bool) {
	for y, row := range rows {
		if i := strings.Index(row, s); i >= 0 {
			return ansi.StringWidth(row[:i]), y, true
		}
	}
	return 0, 0, false
}

func (h *harness) mustFind(s string) (int, int) {
	h.t.Helper()
	x, y, ok := h.find(s)
	if !ok {
		h.t.Fatalf("%q not on screen:\n%s", s, h.text())
	}
	return x, y
}

func (h *harness) expect(s string) {
	h.t.Helper()
	h.mustFind(s)
}

func (h *harness) expectNot(s string) {
	h.t.Helper()
	if _, _, ok := h.find(s); ok {
		h.t.Fatalf("%q should not be on screen:\n%s", s, h.text())
	}
}

// row is the plain text of screen row y.
func (h *harness) row(y int) string {
	s := h.screen()
	if y < 0 || y >= len(s) {
		return ""
	}
	return s[y]
}

// lastWrite is the newest recorded CLI write, as one string.
func (h *harness) lastWrite() string {
	w := h.cli.Writes()
	if len(w) == 0 {
		return ""
	}
	return strings.Join(w[len(w)-1], " ")
}

var sgrOnly = regexp.MustCompile(`\x1b\[[0-9;:]*m`)
