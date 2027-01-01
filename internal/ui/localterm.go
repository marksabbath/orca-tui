package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"charm.land/cvt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/localterm"
	"github.com/marksabbath/orca-tui/internal/split"
)

// Local terminals: ctrl+b c runs the user's shell on a PTY inside the TUI
// (internal/localterm). A local terminal lives in exactly one leaf: when
// the leaf goes away (closed, or its content replaced), the shell and its
// session are stopped (reapLocals).

// localTerm is one running local terminal.
type localTerm struct {
	id     string
	term   *localterm.Term
	title  string
	dir    string
	exited bool
	code   int
}

type (
	localStartedMsg struct {
		leafID int // the leaf that asked; the new split goes next to it
		lt     *localTerm
		err    error
	}
	// localOutputMsg: the terminal's screen changed or its program exited.
	localOutputMsg struct{ id string }
)

// registry holds every started terminal, also those whose start message
// has not reached Update yet, so Shutdown can stop them all.
type registry struct {
	mu    sync.Mutex
	terms map[string]*localterm.Term
}

func (r *registry) add(id string, t *localterm.Term) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.terms == nil {
		r.terms = map[string]*localterm.Term{}
	}
	r.terms[id] = t
}

func (r *registry) remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.terms, id)
}

func (r *registry) all() []*localterm.Term {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*localterm.Term, 0, len(r.terms))
	for _, t := range r.terms {
		out = append(out, t)
	}
	return out
}

func (m *Model) shellArgv() []string {
	if len(m.opts.Shell) > 0 {
		return m.opts.Shell
	}
	return localterm.DefaultShell(os.Getenv)
}

// createTerminal is ctrl+b c: the user's shell on a local PTY, in the
// selected bot's workspace directory, in a new side-by-side split.
func (m *Model) createTerminal() tea.Cmd {
	b := m.bot(m.homeBotID())
	if b == nil {
		m.setStatus("no bot selected", true)
		return nil
	}
	sel := b.WorkspaceSelector()
	if sel == "" {
		m.setStatus(b.Name+" has no workspace: no terminal started", true)
		return nil
	}
	leafID := m.tree.Focused().ID
	m.localSeq++
	id := fmt.Sprintf("local:%d", m.localSeq)
	cols, rows := m.newSplitSize(leafID)
	reader, argv, send, onPanic, reg, name := m.opts.Reader, m.shellArgv(), m.opts.Send, m.opts.OnPanic, m.registry, b.Name
	m.setStatus("starting terminal…", false)
	return func() tea.Msg {
		c, cancel := ctx()
		dir, err := reader.WorktreePath(c, sel)
		cancel()
		if err != nil {
			return localStartedMsg{leafID: leafID, err: fmt.Errorf("workspace path: %w", err)}
		}
		t, err := localterm.Start(localterm.Options{
			Argv: argv, Dir: dir, Cols: cols, Rows: rows,
			Notify: func() {
				if send != nil {
					send(localOutputMsg{id: id})
				}
			},
			OnPanic: onPanic,
		})
		if err != nil {
			return localStartedMsg{leafID: leafID, err: err}
		}
		reg.add(id, t)
		return localStartedMsg{leafID: leafID, lt: &localTerm{id: id, term: t, title: name + " · " + filepath.Base(dir), dir: dir}}
	}
}

// newSplitSize estimates the content size of the leaf a side-by-side split
// of leafID would create, so the shell starts at about the right size.
func (m *Model) newSplitSize(leafID int) (int, int) {
	r, ok := m.tree.Layout(m.centerRect())[leafID]
	if !ok || r.W <= 0 {
		return 80, 24
	}
	cw, ih := boxInner(r.W-r.W/2, r.H, true)
	return max(cw, 10), max(ih, 3)
}

func (m *Model) onLocalStarted(msg localStartedMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus("terminal: "+shortErr(msg.err), true)
		return nil
	}
	lt := msg.lt
	m.locals[lt.id] = lt
	m.tree.FocusID(msg.leafID) // stays on the current leaf if it was closed
	m.focus = layout.PaneCenter
	m.tree.Split(split.SideBySide)
	leaf := m.tree.Focused()
	leaf.Content = split.Content{Kind: split.KindLocal, ID: lt.id, Title: lt.title}
	m.scroll[leaf.ID] = 0
	m.mode = modeNormal
	m.setStatus("terminal started: keys go to the shell, ctrl+b is the prefix", false)
	return nil
}

func (m *Model) onLocalOutput(msg localOutputMsg) tea.Cmd {
	lt := m.locals[msg.id]
	if lt == nil || lt.exited {
		return nil
	}
	code, done := lt.term.Exited()
	if !done {
		return nil
	}
	lt.exited, lt.code = true, code
	if code == 0 && len(m.tree.Leaves()) > 1 {
		if leaf := m.leafShowing(split.KindLocal, lt.id); leaf != nil {
			focused := m.tree.Focused().ID
			m.tree.FocusID(leaf.ID)
			m.tree.Close()
			if focused != leaf.ID {
				m.tree.FocusID(focused)
			}
			m.setStatus("the shell exited; its pane is closed", false)
			return nil
		}
	}
	m.setStatus(fmt.Sprintf("the shell exited with code %d: ctrl+b x or ctrl+b o replaces the pane", code), code != 0)
	return nil
}

func (m *Model) leafShowing(k split.Kind, id string) *split.Node {
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == k && l.Content.ID == id {
			return l
		}
	}
	return nil
}

// reapLocals stops every local terminal no leaf shows any more.
func (m *Model) reapLocals() {
	for id, lt := range m.locals {
		if m.leafShowing(split.KindLocal, id) == nil {
			lt.term.Close()
			delete(m.locals, id)
			m.registry.remove(id)
		}
	}
}

// focusedLocal is the local terminal keys go to: the focused center leaf.
func (m *Model) focusedLocal() *localTerm {
	if m.focus != layout.PaneCenter {
		return nil
	}
	if c := m.tree.Focused().Content; c.Kind == split.KindLocal {
		return m.locals[c.ID]
	}
	return nil
}

// keyLocal sends a key to the focused local terminal.
func (m *Model) keyLocal(lt *localTerm, k tea.KeyMsg) {
	if lt.exited {
		m.setStatus("the shell has exited: ctrl+b x closes the pane", false)
		return
	}
	leaf := m.tree.Focused().ID
	// Typing goes back to the bottom. Otherwise the key changes nothing on
	// screen until the program answers, and its output redraws: the frame
	// is kept, so a burst of keys costs no rendering.
	m.keepFrame = m.scroll[leaf] == 0
	m.scroll[leaf] = 0
	if k.Paste {
		lt.term.Paste(string(k.Runes))
		return
	}
	raw, ev, ok := keyInput(k)
	switch {
	case !ok:
	case raw != "":
		lt.term.SendText(raw)
	default:
		lt.term.SendKey(ev)
	}
}

// keyInput translates a Bubble Tea key into what a terminal sends: raw
// bytes for characters and control keys, or a key event the emulator
// encodes for the program's modes (cursor keys, function keys).
func keyInput(k tea.KeyMsg) (raw string, ev cvt.KeyPressEvent, ok bool) {
	esc := ""
	var mod cvt.KeyMod
	if k.Alt {
		esc, mod = "\x1b", cvt.ModAlt
	}
	t := k.Type
	switch {
	case t >= 0 && t <= 31 || t == 127:
		return esc + string(rune(t)), ev, true
	case t == tea.KeyRunes:
		if len(k.Runes) == 0 {
			return "", ev, false
		}
		return esc + string(k.Runes), ev, true
	case t == tea.KeySpace:
		return esc + " ", ev, true
	}
	code, extra, found := specialKey(t)
	if !found {
		return "", ev, false
	}
	return "", cvt.KeyPressEvent{Code: code, Mod: mod | extra}, true
}

func specialKey(t tea.KeyType) (rune, cvt.KeyMod, bool) {
	switch t {
	case tea.KeyUp:
		return cvt.KeyUp, 0, true
	case tea.KeyDown:
		return cvt.KeyDown, 0, true
	case tea.KeyRight:
		return cvt.KeyRight, 0, true
	case tea.KeyLeft:
		return cvt.KeyLeft, 0, true
	case tea.KeyShiftTab:
		return cvt.KeyTab, cvt.ModShift, true
	case tea.KeyHome:
		return cvt.KeyHome, 0, true
	case tea.KeyEnd:
		return cvt.KeyEnd, 0, true
	case tea.KeyPgUp:
		return cvt.KeyPgUp, 0, true
	case tea.KeyPgDown:
		return cvt.KeyPgDown, 0, true
	case tea.KeyCtrlPgUp:
		return cvt.KeyPgUp, cvt.ModCtrl, true
	case tea.KeyCtrlPgDown:
		return cvt.KeyPgDown, cvt.ModCtrl, true
	case tea.KeyDelete:
		return cvt.KeyDelete, 0, true
	case tea.KeyInsert:
		return cvt.KeyInsert, 0, true
	case tea.KeyCtrlUp:
		return cvt.KeyUp, cvt.ModCtrl, true
	case tea.KeyCtrlDown:
		return cvt.KeyDown, cvt.ModCtrl, true
	case tea.KeyCtrlRight:
		return cvt.KeyRight, cvt.ModCtrl, true
	case tea.KeyCtrlLeft:
		return cvt.KeyLeft, cvt.ModCtrl, true
	case tea.KeyCtrlHome:
		return cvt.KeyHome, cvt.ModCtrl, true
	case tea.KeyCtrlEnd:
		return cvt.KeyEnd, cvt.ModCtrl, true
	case tea.KeyShiftUp:
		return cvt.KeyUp, cvt.ModShift, true
	case tea.KeyShiftDown:
		return cvt.KeyDown, cvt.ModShift, true
	case tea.KeyShiftRight:
		return cvt.KeyRight, cvt.ModShift, true
	case tea.KeyShiftLeft:
		return cvt.KeyLeft, cvt.ModShift, true
	case tea.KeyShiftHome:
		return cvt.KeyHome, cvt.ModShift, true
	case tea.KeyShiftEnd:
		return cvt.KeyEnd, cvt.ModShift, true
	case tea.KeyCtrlShiftUp:
		return cvt.KeyUp, cvt.ModCtrl | cvt.ModShift, true
	case tea.KeyCtrlShiftDown:
		return cvt.KeyDown, cvt.ModCtrl | cvt.ModShift, true
	case tea.KeyCtrlShiftLeft:
		return cvt.KeyLeft, cvt.ModCtrl | cvt.ModShift, true
	case tea.KeyCtrlShiftRight:
		return cvt.KeyRight, cvt.ModCtrl | cvt.ModShift, true
	case tea.KeyCtrlShiftHome:
		return cvt.KeyHome, cvt.ModCtrl | cvt.ModShift, true
	case tea.KeyCtrlShiftEnd:
		return cvt.KeyEnd, cvt.ModCtrl | cvt.ModShift, true
	}
	// Bubble Tea numbers its special keys downwards: F2 is F1-1.
	if t <= tea.KeyF1 && t >= tea.KeyF12 {
		return cvt.KeyF1 + rune(tea.KeyF1-t), 0, true
	}
	if t <= tea.KeyF13 && t >= tea.KeyF20 {
		// xterm: F13–F20 are Shift+F1–F8.
		return cvt.KeyF1 + rune(tea.KeyF13-t), cvt.ModShift, true
	}
	return 0, 0, false
}

// wheelLocal handles the wheel over a local terminal: to the program when
// it asked for the mouse, as arrow keys on the alternate screen (less, man),
// else scrolling back through the history.
func (m *Model) wheelLocal(leaf *split.Node, lt *localTerm, x, y, dir int) {
	if !lt.exited {
		if pv := m.panes[leaf.ID]; pv != nil && lt.term.SendWheel(x-pv.x, y-pv.y, dir < 0) {
			return
		}
		if lt.term.AltScreen() {
			code := cvt.KeyDown
			if dir < 0 {
				code = cvt.KeyUp
			}
			for range 3 {
				lt.term.SendKey(cvt.KeyPressEvent{Code: code})
			}
			return
		}
	}
	m.scroll[leaf.ID] = max(0, m.scroll[leaf.ID]-dir*3)
}

// busyLocals names what runs in local terminals besides an idle shell.
func (m *Model) busyLocals() []string {
	var names []string
	for _, lt := range m.locals {
		if lt.exited {
			continue
		}
		if name, busy := lt.term.Busy(); busy {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// quit leaves the TUI, asking first when a terminal runs something. A
// second ctrl+c (or y) on that question quits.
func (m *Model) quit() tea.Cmd {
	if m.confirm != nil && m.confirm.quit {
		m.confirm = nil
		return tea.Quit
	}
	busy := m.busyLocals()
	if len(busy) == 0 {
		return tea.Quit
	}
	where := "a terminal"
	if len(busy) > 1 {
		where = fmt.Sprintf("%d terminals", len(busy))
	}
	m.confirm = &confirmState{
		text:   fmt.Sprintf("%s still running in %s. Quit and stop it?", strings.Join(busy, ", "), where),
		action: tea.Quit,
		yes:    "quit",
		quit:   true,
	}
	return nil
}

// closeLeaf is ctrl+b x. A local terminal running something asks first.
func (m *Model) closeLeaf() tea.Cmd {
	if lt := m.focusedLocal(); lt != nil && !lt.exited {
		if name, busy := lt.term.Busy(); busy {
			m.confirm = &confirmState{
				text:  fmt.Sprintf("%s is running in this terminal. Close the pane and stop it?", name),
				apply: func() tea.Cmd { m.closeFocusedLeaf(); return nil },
				yes:   "close",
			}
			return nil
		}
	}
	m.closeFocusedLeaf()
	return nil
}

func (m *Model) closeFocusedLeaf() {
	c := m.tree.Focused().Content
	if !m.tree.Close() {
		m.setStatus("cannot close the last pane", false)
		return
	}
	m.focus = layout.PaneCenter
	switch c.Kind {
	case split.KindTerminal:
		// Only the split goes away; the Orca terminal keeps running.
		m.setStatus("split closed; the terminal is still open in Orca", false)
	case split.KindLocal:
		m.setStatus("terminal closed", false)
	}
}

// termPalette draws the terminal's default colors in the theme's.
func (m *Model) termPalette() localterm.Palette {
	return localterm.Palette{Fg: m.theme.Fg, Bg: m.theme.Bg, Profile: lipgloss.ColorProfile()}
}

func (m *Model) renderLocalLeaf(l *split.Node, w, h int, focused bool) []string {
	t := m.theme
	lt := m.locals[l.Content.ID]
	cw, ih := boxInner(w, h, true)
	title := strings.ToUpper("TERM · " + l.Content.Title)
	if lt == nil {
		body := []string{m.paint(t.Dim).Render("terminal closed")}
		return m.box(w, h, title, "", focused, true, body)
	}
	lt.term.Resize(cw, ih)
	r := lt.term.Render(localterm.View{Offset: m.scroll[l.ID], Palette: m.termPalette(), Cursor: focused && !lt.exited})
	m.scroll[l.ID] = r.Offset
	lines := make([]textLine, len(r.Lines))
	for i := range r.Lines {
		lines[i] = textLine{styled: r.Lines[i], plain: r.Plain[i]}
	}
	plinks := layoutLinks(lines, nil, true)
	byLine := linksByLine(plinks)
	body := make([]string, 0, ih)
	for i := range lines {
		body = append(body, m.decorate(l.ID, i, lines[i], byLine[i]))
	}
	m.panes[l.ID] = &paneView{w: cw, rows: ih, lines: lines, links: plinks}
	var right string
	switch {
	case lt.exited:
		right = m.paint(t.Bad).Render(fmt.Sprintf("exited %d", lt.code))
	case r.Offset > 0:
		right = m.paint(t.Warn).Render(fmt.Sprintf("↑ %d/%d · type or wheel down", r.Offset, r.Scrollback))
	default:
		if name, busy := lt.term.Busy(); busy {
			right = m.paint(t.Ok).Render("● " + name)
		} else {
			right = m.paint(t.Dim).Render("shell")
		}
	}
	return m.box(w, h, title, right, focused, true, body)
}

// Shutdown stops every local terminal and waits up to d for them (and
// whatever they started) to exit. cmd/orca-tui calls it after the program
// ends, so quitting leaves no process behind.
func (m *Model) Shutdown(d time.Duration) {
	terms := m.registry.all()
	for _, t := range terms {
		t.Close()
	}
	var wg sync.WaitGroup
	for _, t := range terms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.Wait(d)
		}()
	}
	wg.Wait()
}
