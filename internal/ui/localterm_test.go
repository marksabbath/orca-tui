package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/localterm"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// localModel is a test model whose ctrl+b c runs shell, with output
// notifications collected in a channel (the real program's Send).
type localModel struct {
	t    *testing.T
	m    *Model
	w    *fakeWriter
	msgs chan tea.Msg
}

func newLocalModel(t *testing.T, shell ...string) *localModel {
	t.Helper()
	return newLocalModelWith(t, fakeReader{}, shell...)
}

func newLocalModelWith(t *testing.T, reader orca.Reader, shell ...string) *localModel {
	t.Helper()
	dir := t.TempDir()
	lm := &localModel{t: t, w: &fakeWriter{}, msgs: make(chan tea.Msg, 4096)}
	opts := Options{
		Reader:     reader,
		Writer:     lm.w,
		Config:     config.Config{Theme: "amber"},
		ConfigPath: filepath.Join(dir, "config.toml"),
		StatePath:  filepath.Join(dir, "state.json"),
		Now:        testClock,
		Shell:      shell,
		Send: func(msg tea.Msg) {
			select {
			case lm.msgs <- msg:
			default:
			}
		},
	}
	m := New(opts)
	m = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 45})
	m = step(t, m, botsMsg{res: testBots()})
	for id, chats := range testChats() {
		m = step(t, m, chatsMsg{botID: id, chats: chats})
	}
	m = step(t, m, convMsg{id: "c-pluto-home", conv: testConversation("c-pluto-home")})
	lm.m = m
	t.Cleanup(func() { m.Shutdown(5 * time.Second) })
	return lm
}

// pathReader overrides where workspaces are.
type pathReader struct {
	fakeReader
	dir string
	err error
}

func (p pathReader) WorktreePath(context.Context, string) (string, error) { return p.dir, p.err }

func (lm *localModel) send(msgs ...tea.Msg) tea.Cmd {
	lm.t.Helper()
	var last tea.Cmd
	for _, msg := range msgs {
		next, cmd := lm.m.Update(msg)
		lm.m = next.(*Model)
		last = cmd
	}
	return last
}

func (lm *localModel) keys(ks ...tea.KeyMsg) {
	lm.t.Helper()
	for _, k := range ks {
		if cmd := lm.send(k); cmd != nil {
			if msg := cmd(); msg != nil {
				if _, quit := msg.(tea.QuitMsg); quit {
					lm.t.Fatalf("key %q quit the TUI", k.String())
				}
			}
		}
	}
}

func (lm *localModel) typeText(s string) {
	lm.t.Helper()
	for _, r := range s {
		lm.keys(runes(string(r)))
	}
}

// start runs ctrl+b c to the end.
func (lm *localModel) start() *localTerm {
	lm.t.Helper()
	lm.send(ctrlB)
	cmd := lm.send(runes("c"))
	lm.m = runCmd(lm.t, lm.m, cmd)
	lt := lm.m.focusedLocal()
	if lt == nil {
		lm.t.Fatalf("no local terminal focused; status %q", lm.m.status)
	}
	return lt
}

func (lm *localModel) view() string { return ansi.Strip(lm.m.View()) }

// waitView pumps notifications until cond holds on the plain frame.
func (lm *localModel) waitView(what string, cond func(string) bool) {
	lm.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		v := lm.view()
		if cond(v) {
			return
		}
		if time.Now().After(deadline) {
			lm.t.Fatalf("timed out waiting for %s; frame:\n%s", what, v)
		}
		select {
		case msg := <-lm.msgs:
			lm.send(msg)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (lm *localModel) waitText(s string) {
	lm.t.Helper()
	lm.waitView(fmt.Sprintf("%q", s), func(v string) bool { return strings.Contains(v, s) })
}

func (lm *localModel) waitUntil(what string, cond func() bool) {
	lm.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			lm.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case msg := <-lm.msgs:
			lm.send(msg)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func sh(script string) []string { return []string{"/bin/sh", "-c", script} }

var interactiveSh = []string{"/bin/sh", "-i"}

func TestCtrlBCStartsTheShellInTheBotWorkspaceInANewSplit(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lt := lm.start()
	m := lm.m
	if len(m.tree.Leaves()) != 2 {
		t.Fatalf("want a new split, got %d leaves", len(m.tree.Leaves()))
	}
	f := m.tree.Focused()
	if f.Content.Kind != split.KindLocal || m.focus != layout.PaneCenter || m.mode != modeNormal {
		t.Fatalf("focused %+v focus %v mode %v", f.Content, m.focus, m.mode)
	}
	rects := m.tree.Layout(m.centerRect())
	for _, l := range m.tree.Leaves() {
		if l != f && (l.Content.Kind != split.KindChat || rects[f.ID].X <= rects[l.ID].X) {
			t.Fatalf("want the chat left and the terminal right: %+v", l.Content)
		}
	}
	if len(lm.w.termSent)+len(lm.w.sent) != 0 {
		t.Fatal("no Orca write for a local terminal")
	}
	want, _ := filepath.EvalSymlinks(os.TempDir())
	if got, _ := filepath.EvalSymlinks(lt.dir); got != want {
		t.Fatalf("dir = %q, want the workspace %q", lt.dir, want)
	}
	lm.waitText("$")
	lm.typeText("pwd")
	lm.keys(keyEnter)
	lm.waitView("pwd output", func(v string) bool {
		return strings.Contains(strings.ReplaceAll(v, " ", ""), filepath.Base(want))
	})
	if !strings.Contains(lm.view(), "TERM · PLUTO · ") {
		t.Fatalf("title missing:\n%s", lm.view())
	}
}

func TestCtrlBCWithoutWorkspaceStartsNothing(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lm.m = runCmd(t, lm.m, lm.m.open(lm.m.chatContent("mercury", "c-mercury-home")))
	lm.send(ctrlB)
	if cmd := lm.send(runes("c")); cmd != nil {
		t.Fatal("nothing to run without a workspace")
	}
	if len(lm.m.tree.Leaves()) != 1 || len(lm.m.locals) != 0 || !lm.m.statusBad || !strings.Contains(lm.m.status, "workspace") {
		t.Fatalf("leaves %d locals %d status %q", len(lm.m.tree.Leaves()), len(lm.m.locals), lm.m.status)
	}
}

func TestCtrlBCWorkspaceErrorsLeaveTheLayoutAlone(t *testing.T) {
	for name, r := range map[string]pathReader{
		"runtime error": {err: errors.New("runtime unavailable")},
		"missing dir":   {dir: filepath.Join(t.TempDir(), "gone")},
	} {
		t.Run(name, func(t *testing.T) {
			lm := newLocalModelWith(t, r, interactiveSh...)
			lm.send(ctrlB)
			lm.m = runCmd(t, lm.m, lm.send(runes("c")))
			if len(lm.m.tree.Leaves()) != 1 || len(lm.m.locals) != 0 || len(lm.m.registry.all()) != 0 {
				t.Fatal("a failed start must not split or leave a process")
			}
			if !lm.m.statusBad || !strings.HasPrefix(lm.m.status, "terminal:") {
				t.Fatalf("status = %q", lm.m.status)
			}
		})
	}
}

// dump: a program that prints, in hex, the first n bytes it reads.
func dump(n int, pre string) []string {
	return sh(fmt.Sprintf(`%s stty raw -echo; echo READY; v=$(head -c %d | od -An -tx1 | tr -s ' \n' '  '); echo; echo "GOT:$v:END"; sleep 30`, pre, n))
}

var gotRE = regexp.MustCompile(`GOT:\s*([0-9a-f ]*?)\s*:END`)

func (lm *localModel) got() string {
	lm.t.Helper()
	var m []string
	lm.waitUntil("the dump", func() bool {
		lt := lm.m.focusedLocal()
		if lt == nil {
			return false
		}
		// The terminal's own rows: a wrapped line reads on without breaks.
		m = gotRE.FindStringSubmatch(strings.Join(lt.term.Render(localterm.View{}).Plain, ""))
		return m != nil
	})
	return m[1]
}

func TestEveryKeyGoesToTheTerminal(t *testing.T) {
	lm := newLocalModel(t, dump(20, "")...)
	lm.start()
	lm.waitText("READY")
	lm.keys(
		runes("q"),                     // 71: not quit
		keyCtrlC,                       // 03: not quit
		tea.KeyMsg{Type: tea.KeyCtrlD}, // 04
		tea.KeyMsg{Type: tea.KeyCtrlZ}, // 1a
		tea.KeyMsg{Type: tea.KeyTab},   // 09: not focus cycling
		keyUp,                          // 1b 5b 41
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Alt: true}, // 1b 78
		tea.KeyMsg{Type: tea.KeyF1},                                   // 1b 4f 50
		ctrlB, ctrlB,                                                  // 02: literal prefix
		keyEsc, // 1b: not NORMAL
		tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}, // 20
		runes("é"),                         // c3 a9
		keyEnter,                           // 0d
		tea.KeyMsg{Type: tea.KeyBackspace}, // 7f
	)
	want := "71 03 04 1a 09 1b 5b 41 1b 78 1b 4f 50 02 1b 20 c3 a9 0d 7f"
	if g := lm.got(); g != want {
		t.Fatalf("bytes = %q\nwant    %q", g, want)
	}
	if len(lm.m.tree.Leaves()) != 2 || lm.m.focusedLocal() == nil {
		t.Fatal("focus stays on the terminal")
	}
}

func TestPasteGoesToTheTerminalBracketed(t *testing.T) {
	lm := newLocalModel(t, dump(15, `printf '\033[?2004h';`)...)
	lm.start()
	lm.waitText("READY")
	lm.keys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a\nb"), Paste: true})
	if g := lm.got(); g != "1b 5b 32 30 30 7e 61 0d 62 1b 5b 32 30 31 7e" {
		t.Fatalf("paste bytes = %q", g)
	}
}

func TestPrefixKeysStillDriveTheTUI(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lm.start()
	lm.keys(ctrlB, keyLeftArrow())
	if lm.m.tree.Focused().Content.Kind != split.KindChat {
		t.Fatal("ctrl+b ← moves focus to the chat")
	}
	if !strings.Contains(lm.view(), "TERM · PLUTO") {
		t.Fatal("the terminal stays on screen")
	}
}

func keyLeftArrow() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyLeft} }

func TestTerminalFollowsThePaneSize(t *testing.T) {
	lm := newLocalModel(t, sh(`while :; do stty size; sleep 0.1; done`)...)
	lt := lm.start()
	lm.view()
	pv := lm.m.panes[lm.m.tree.Focused().ID]
	if c, r := lt.term.Size(); c != pv.w || r != pv.rows {
		t.Fatalf("terminal %d×%d, pane %d×%d", c, r, pv.w, pv.rows)
	}
	lm.waitText(fmt.Sprintf("%d %d", pv.rows, pv.w))
	lm.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	lm.view()
	pv = lm.m.panes[lm.m.tree.Focused().ID]
	if c, r := lt.term.Size(); c != pv.w || r != pv.rows {
		t.Fatalf("after resize: terminal %d×%d, pane %d×%d", c, r, pv.w, pv.rows)
	}
	lm.waitText(fmt.Sprintf("%d %d", pv.rows, pv.w))
}

func TestClosingThePaneStopsTheShell(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lt := lm.start()
	lm.waitText("$")
	lm.keys(ctrlB, runes("x"))
	if len(lm.m.tree.Leaves()) != 1 || len(lm.m.locals) != 0 {
		t.Fatal("the pane closes")
	}
	if !lt.term.Wait(5 * time.Second) {
		t.Fatal("the shell outlived its pane")
	}
	if lm.m.status != "terminal closed" {
		t.Fatalf("status = %q", lm.m.status)
	}
}

func TestReplacingTheTerminalLeafOpensBesideIt(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lt := lm.start()
	lm.m = runCmd(t, lm.m, lm.m.open(lm.m.chatContent("pluto", "c-pluto-home")))
	if len(lm.m.tree.Leaves()) != 3 || lm.m.leafShowing(split.KindLocal, lt.id) == nil {
		t.Fatal("opening something over a running terminal splits instead of stopping it")
	}
	if _, done := lt.term.Exited(); done {
		t.Fatal("the shell keeps running")
	}
}

func TestBusyTerminalAsksBeforeCloseAndQuit(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lt := lm.start()
	lm.waitText("$")
	lm.typeText("sleep 30")
	lm.keys(keyEnter)
	lm.waitUntil("sleep in the foreground", func() bool { _, busy := lt.term.Busy(); return busy })
	lm.waitText("● sleep")

	lm.keys(ctrlB, runes("x"))
	if lm.m.confirm == nil || !strings.Contains(lm.m.confirm.text, "sleep is running") {
		t.Fatalf("closing a busy terminal asks first: %+v", lm.m.confirm)
	}
	lm.keys(runes("n"))
	if len(lm.m.tree.Leaves()) != 2 {
		t.Fatal("n keeps the pane")
	}

	lm.keys(ctrlB, keyLeftArrow())
	if cmd := lm.send(runes("q")); cmd != nil {
		t.Fatal("q with a busy terminal asks instead of quitting")
	}
	if lm.m.confirm == nil || !strings.Contains(lm.m.confirm.text, "sleep still running in a terminal") {
		t.Fatalf("quit question: %+v", lm.m.confirm)
	}
	cmd := lm.send(runes("y"))
	if cmd == nil {
		t.Fatal("y quits")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("y quits")
	}
	// ctrl+c twice also quits.
	lm.send(keyCtrlC)
	if lm.m.confirm == nil || !lm.m.confirm.quit {
		t.Fatal("ctrl+c asks too")
	}
	if cmd := lm.send(keyCtrlC); cmd == nil {
		t.Fatal("a second ctrl+c quits")
	}
}

func TestIdleShellQuitsWithoutAsking(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	lm.start()
	lm.waitText("$")
	lm.keys(ctrlB, keyLeftArrow())
	cmd := lm.send(runes("q"))
	if cmd == nil {
		t.Fatal("an idle shell does not block quitting")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q quits")
	}
}

func TestShellExitClosesOrMarksThePane(t *testing.T) {
	lm := newLocalModel(t, sh(`read x; exit 0`)...)
	lm.start()
	lm.keys(keyEnter)
	lm.waitUntil("the pane to close", func() bool { return len(lm.m.tree.Leaves()) == 1 })
	if len(lm.m.locals) != 0 || !strings.Contains(lm.m.status, "exited") {
		t.Fatalf("locals %d status %q", len(lm.m.locals), lm.m.status)
	}

	lm = newLocalModel(t, sh(`read x; echo failing; exit 3`)...)
	lm.start()
	lm.keys(keyEnter)
	lm.waitText("exited 3")
	if len(lm.m.tree.Leaves()) != 2 || !lm.m.statusBad {
		t.Fatal("a failing shell keeps its pane, marked")
	}
	lm.waitText("failing")
	lm.keys(runes("z"))
	if !strings.Contains(lm.m.status, "has exited") || !strings.Contains(lm.view(), "has exited") {
		t.Fatalf("keys on an exited terminal: %q", lm.m.status)
	}
}

func TestWheelScrollsBackAndTypingReturns(t *testing.T) {
	lm := newLocalModel(t, sh(`i=1; while [ $i -le 200 ]; do echo "row $i"; i=$((i+1)); done; read x; echo typed; sleep 30`)...)
	lm.start()
	lm.waitText("row 200")
	leaf := lm.m.tree.Focused()
	pv := lm.m.panes[leaf.ID]
	for range 10 {
		lm.send(tea.MouseMsg{X: pv.x + 2, Y: pv.y + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	}
	v := lm.view()
	if lm.m.scroll[leaf.ID] != 30 || strings.Contains(v, "row 200") || !strings.Contains(v, "↑ 30/") {
		t.Fatalf("scroll %d:\n%s", lm.m.scroll[leaf.ID], v)
	}
	lm.keys(keyEnter)
	if v := lm.view(); strings.Contains(v, "↑ 30/") || !strings.Contains(v, "row 200") {
		t.Fatalf("typing goes back to the bottom at once:\n%s", v)
	}
	lm.waitText("typed")
	if lm.m.scroll[leaf.ID] != 0 {
		t.Fatal("typing goes back to the bottom")
	}
}

// A key typed into the shell changes nothing on screen by itself: the
// shell's echo comes back as output, and output redraws. So it costs no
// frame. A line typed in one go reaches the TUI as a key per word and per
// space; a frame for each made the shell fall seconds behind the keyboard
// on a busy machine (an 18-key line took 5 s under load, and over 30 s on
// a CI runner).
func TestTypingIntoTheShellDrawsNoFrame(t *testing.T) {
	lm := newLocalModel(t, sh(`read x; echo "got:$x"; sleep 30`)...)
	lm.start()
	lm.view()
	drawn := lm.m.framesDrawn
	for _, k := range []tea.KeyMsg{runes("echo"), {Type: tea.KeySpace, Runes: []rune(" ")}, runes("hi"), keyEnter} {
		lm.send(k)
		lm.view()
	}
	if n := lm.m.framesDrawn - drawn; n != 0 {
		t.Fatalf("%d frames drawn for 4 keys typed into the shell, want 0", n)
	}
	lm.waitText("got:echo hi") // the shell's output still redraws
}

func TestWheelGoesToAProgramThatUsesTheMouse(t *testing.T) {
	lm := newLocalModel(t, dump(10, `printf '\033[?1049h\033[?1000h\033[?1006h';`)...)
	lm.start()
	lm.waitText("READY")
	leaf := lm.m.tree.Focused()
	pv := lm.m.panes[leaf.ID]
	lm.send(tea.MouseMsg{X: pv.x + 4, Y: pv.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	// SGR wheel down at (4,1) → ESC [ < 65 ; 5 ; 2 M
	if g := lm.got(); g != "1b 5b 3c 36 35 3b 35 3b 32 4d" {
		t.Fatalf("wheel bytes = %q", g)
	}
}

func TestSelectionCopiesTerminalText(t *testing.T) {
	clip := &memClip{}
	lm := newLocalModel(t, sh(`echo copy-me-please; sleep 30`)...)
	lm.m.opts.Clipboard = clip
	lm.start()
	lm.waitText("copy-me-please")
	x, y := findIn(t, lm.view(), "copy-me-please")
	lm.send(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	lm.send(tea.MouseMsg{X: x + 13, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	cmd := lm.send(tea.MouseMsg{X: x + 13, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonNone})
	lm.m = runCmd(t, lm.m, cmd)
	if clip.text != "copy-me-please" {
		t.Fatalf("copied %q", clip.text)
	}
}

type memClip struct{ text string }

func (c *memClip) Copy(s string) error    { c.text = s; return nil }
func (c *memClip) Paste() (string, error) { return c.text, nil }

func findIn(t *testing.T, frame, s string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(frame, "\n") {
		if i := strings.Index(line, s); i >= 0 {
			return ansi.StringWidth(line[:i]), y
		}
	}
	t.Fatalf("%q not in frame", s)
	return 0, 0
}

func TestShutdownStopsEveryTerminal(t *testing.T) {
	lm := newLocalModel(t, interactiveSh...)
	a := lm.start()
	lm.keys(ctrlB, keyLeftArrow())
	b := lm.start()
	lm.m.Shutdown(5 * time.Second)
	for _, lt := range []*localTerm{a, b} {
		if _, done := lt.term.Exited(); !done {
			t.Fatal("Shutdown leaves no shell running")
		}
	}
}

func TestKeyInput(t *testing.T) {
	for _, c := range []struct {
		k    tea.KeyMsg
		raw  string
		code rune
	}{
		{tea.KeyMsg{Type: tea.KeyCtrlA}, "\x01", 0},
		{tea.KeyMsg{Type: tea.KeyCtrlH}, "\x08", 0},
		{tea.KeyMsg{Type: tea.KeyBackspace, Alt: true}, "\x1b\x7f", 0},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("日")}, "日", 0},
		{tea.KeyMsg{Type: tea.KeyDelete}, "", 0x0},
	} {
		raw, ev, ok := keyInput(c.k)
		if !ok || raw != c.raw {
			t.Errorf("%q: raw %q ok %v", c.k.String(), raw, ok)
		}
		_ = ev
	}
	if _, ev, ok := keyInput(tea.KeyMsg{Type: tea.KeyCtrlShiftUp}); !ok || ev.Mod == 0 {
		t.Error("ctrl+shift+up keeps its modifiers")
	}
	if _, ev, ok := keyInput(tea.KeyMsg{Type: tea.KeyF13}); !ok || ev.Mod == 0 || ev.Code != cvt.KeyF1 {
		t.Error("F13 is shift+F1")
	}
	for i, k := range []tea.KeyType{tea.KeyF1, tea.KeyF2, tea.KeyF5, tea.KeyF12} {
		want := []rune{cvt.KeyF1, cvt.KeyF2, cvt.KeyF5, cvt.KeyF12}[i]
		if _, ev, ok := keyInput(tea.KeyMsg{Type: k}); !ok || ev.Code != want || ev.Mod != 0 {
			t.Errorf("%s → %v", tea.KeyMsg{Type: k}.String(), ev)
		}
	}
	if _, _, ok := keyInput(tea.KeyMsg{Type: tea.KeyRunes}); ok {
		t.Error("an empty key sends nothing")
	}
}

func TestHelpShowsTheLocalTerminalKeys(t *testing.T) {
	m, _ := newTestModel(t)
	m = step(t, m, runes("?"))
	plain := ansi.Strip(m.View())
	for _, want := range []string{"new terminal: your shell in the bot's workspace", "every key goes to the shell", "close pane (stops a local terminal)", "click home row"} {
		if !strings.Contains(plain, want) {
			t.Errorf("help misses %q:\n%s", want, plain)
		}
	}
}

// A panic in a local terminal's goroutine (here the Send callback) goes to
// Options.OnPanic, so main can restore the host terminal and stop the
// shells before reporting it.
func TestLocalTerminalPanicsGoToOnPanic(t *testing.T) {
	lm := newLocalModel(t, sh(`echo hi; sleep 30`)...)
	got := make(chan any, 4)
	lm.m.opts.Send = func(tea.Msg) { panic("send exploded") }
	lm.m.opts.OnPanic = func(v any, _ []byte) { got <- v }
	lm.start()
	select {
	case v := <-got:
		if v != "send exploded" {
			t.Fatalf("panic value = %v", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnPanic never called")
	}
}
