package ui

import (
	"fmt"
	"github.com/marksabbath/orca-tui/internal/orca"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/split"
)

// paneView is what the last frame drew in a leaf: the content origin on
// screen, its size, which line sits on the first row (negative when the
// chat is shorter than the pane and padded at the top), and the lines.
type paneView struct {
	x, y, w, rows int
	top           int
	lines         []textLine
	raws          []string // message texts as written, by entry
	links         []paneLink
}

// lineAt maps a screen cell to a pane position, clamped to the rows and
// columns the pane shows: a drag never leaves the pane it started in.
func (pv *paneView) lineAt(x, y int) pos {
	first := max(pv.top, 0)
	last := min(pv.top+pv.rows-1, len(pv.lines)-1)
	line := max(first, min(pv.top+(y-pv.y), last))
	col := max(0, min(x-pv.x, pv.w-1))
	return pos{line, col}
}

func (pv *paneView) inside(x, y int) bool {
	return x >= pv.x && x < pv.x+pv.w && y >= pv.y && y < pv.y+pv.rows
}

type clickState struct {
	at   time.Time
	x, y int
	n    int
}

type copyModeState struct {
	on   bool
	leaf int
	cur  pos
}

// multiClick is the window for double and triple clicks.
const multiClick = 400 * time.Millisecond

type (
	copiedMsg struct {
		n   int
		err error
	}
	clipPasteMsg struct {
		text string
		err  error
	}
)

// decorate draws a content line with the selection highlight and the copy
// mode cursor.
func (m *Model) decorate(leafID, i int, l textLine, ls []lineLink) string {
	s := l.styled
	for _, k := range ls { // right to left, so earlier columns stay put
		s = m.styleLink(s, k.from, k.to, k.url)
	}
	if m.sel != nil && m.sel.leaf == leafID {
		if from, to, ok := m.sel.lineSpan(i, l); ok && to > from {
			s = m.highlight(s, from, to, m.theme.Fg, m.theme.Sel)
		}
	}
	if f := m.flash; f != nil && f.leaf == leafID && f.entry == l.entry && m.opts.Now().Before(f.until) {
		s = m.highlight(s, 0, max(ansi.StringWidth(l.plain), 1), m.theme.Bg, m.theme.Acc)
	}
	if m.copyMode.on && m.copyMode.leaf == leafID && m.copyMode.cur.line == i {
		c := m.copyMode.cur.col
		s = m.highlight(s, c, c+1, m.theme.Bg, m.theme.Acc)
	}
	return s
}

// highlight repaints cells [from, to) of a styled line, padding past its end.
func (m *Model) highlight(styled string, from, to int, fg, bg string) string {
	plain := ansi.Strip(styled)
	w := ansi.StringWidth(plain)
	left := ansi.Truncate(styled, from, "")
	if lw := ansi.StringWidth(left); lw < from {
		left += m.spaces(from-lw, m.theme.Bg)
	}
	mid := ""
	if from < w {
		mid = ansi.Cut(plain, from, min(to, w))
	}
	if to > w {
		mid += strings.Repeat(" ", to-max(from, w))
	}
	right := ""
	if to < w {
		right = ansi.TruncateLeft(styled, to, "")
	}
	return left + m.paintOn(fg, bg).Render(mid) + right
}

// --- mouse selection -------------------------------------------------------

func (m *Model) selectionPress(leaf *split.Node, x, y int) {
	if !hasText(leaf.Content.Kind) {
		return
	}
	pv := m.panes[leaf.ID]
	if pv == nil || !pv.inside(x, y) || len(pv.lines) == 0 {
		return
	}
	now := m.opts.Now()
	if m.clicks.n > 0 && now.Sub(m.clicks.at) < multiClick && m.clicks.x == x && m.clicks.y == y {
		m.clicks.n++
	} else {
		m.clicks.n = 1
	}
	m.clicks.at, m.clicks.x, m.clicks.y = now, x, y
	p := pv.lineAt(x, y)
	m.selecting = true
	switch {
	case m.clicks.n == 1:
		m.sel = &selection{leaf: leaf.ID, anchor: p, head: p}
		m.selMoved = false
	case m.clicks.n == 2:
		from, to := wordAt(pv.lines[p.line].plain, p.col)
		m.sel = &selection{leaf: leaf.ID, anchor: pos{p.line, from}, head: pos{p.line, max(to-1, from)}}
		m.selMoved = true
	default:
		m.sel = &selection{leaf: leaf.ID, anchor: p, head: p, lineWise: true}
		m.selMoved = true
	}
}

func (m *Model) selectionDrag(x, y int) {
	if m.sel == nil {
		return
	}
	pv := m.panes[m.sel.leaf]
	if pv == nil {
		return
	}
	if p := pv.lineAt(x, y); p != m.sel.head {
		if m.clicks.n == 1 {
			m.sel.head = p
		} else {
			m.sel.head.line = p.line // a word/line selection grows by lines
		}
		m.selMoved = true
	}
}

// selectionRelease copies what was selected, as tmux and iTerm2 do. A
// click that did not move clears the selection.
func (m *Model) selectionRelease(x, y int) tea.Cmd {
	m.selecting = false
	if m.sel == nil {
		return nil
	}
	m.selectionDrag(x, y)
	if !m.selMoved {
		sel := m.sel
		m.sel = nil
		// A plain click on a link opens it.
		if pv := m.panes[sel.leaf]; pv != nil && m.clicks.n == 1 {
			if u := linkAt(pv.links, sel.anchor); u != "" {
				return m.openLink(u)
			}
			if l := sel.anchor.line; l >= 0 && l < len(pv.lines) && pv.lines[l].toggle != "" {
				m.toggleMail(pv.lines[l].toggle)
			}
		}
		return nil
	}
	return m.copySelection()
}

func (m *Model) copySelection() tea.Cmd {
	if m.sel == nil {
		return nil
	}
	pv := m.panes[m.sel.leaf]
	if pv == nil {
		return nil
	}
	text := extractText(pv.lines, pv.raws, *m.sel)
	if text == "" {
		m.setStatus("nothing to copy", false)
		return nil
	}
	return m.copyText(text)
}

func (m *Model) copyText(text string) tea.Cmd {
	clip := m.opts.Clipboard
	if clip == nil {
		m.setStatus("no clipboard configured", true)
		return nil
	}
	return func() tea.Msg {
		return copiedMsg{n: utf8.RuneCountInString(text), err: clip.Copy(text)}
	}
}

// --- copy mode ---------------------------------------------------------------

func (m *Model) enterCopyMode() {
	leaf := m.tree.Focused()
	if !hasText(leaf.Content.Kind) {
		m.setStatus("copy mode needs a chat, terminal or worker pane", false)
		return
	}
	pv := m.panes[leaf.ID]
	if pv == nil {
		m.View()
		pv = m.panes[leaf.ID]
	}
	if pv == nil || len(pv.lines) == 0 {
		m.setStatus("nothing to copy yet", false)
		return
	}
	m.focus = layout.PaneCenter
	m.sel = nil
	line := max(0, min(pv.top+pv.rows-1, len(pv.lines)-1))
	m.copyMode = copyModeState{on: true, leaf: leaf.ID, cur: pos{line, pv.lines[line].gutter}}
}

func (m *Model) keyCopy(key string) tea.Cmd {
	pv := m.panes[m.copyMode.leaf]
	if pv == nil || len(pv.lines) == 0 {
		m.copyMode.on = false
		return nil
	}
	c := &m.copyMode.cur
	lineEnd := func() int { return max(ansi.StringWidth(pv.lines[c.line].plain)-1, 0) }
	switch key {
	case "h", "left":
		c.col--
	case "l", "right":
		c.col++
	case "j", "down":
		c.line++
	case "k", "up":
		c.line--
	case "ctrl+d", "pgdown":
		c.line += max(pv.rows/2, 1)
	case "ctrl+u", "pgup":
		c.line -= max(pv.rows/2, 1)
	case "0", "home":
		c.col = 0
	case "$", "end":
		c.col = lineEnd()
	case "g":
		c.line = 0
	case "G":
		c.line = len(pv.lines) - 1
	case "v":
		if m.sel != nil && !m.sel.lineWise {
			m.sel = nil
		} else {
			m.sel = &selection{leaf: m.copyMode.leaf, anchor: *c, head: *c}
		}
		return nil
	case "V":
		if m.sel != nil && m.sel.lineWise {
			m.sel = nil
		} else {
			m.sel = &selection{leaf: m.copyMode.leaf, anchor: *c, head: *c, lineWise: true}
		}
		return nil
	case "y", "enter":
		if m.sel == nil {
			m.setStatus("nothing selected: v or V first", false)
			return nil
		}
		cmd := m.copySelection()
		m.copyMode.on, m.sel = false, nil
		return cmd
	case "esc", "q", "ctrl+c":
		m.copyMode.on, m.sel = false, nil
		return nil
	default:
		return nil
	}
	*c = clampPos(*c, len(pv.lines), pv.w)
	if m.sel != nil {
		m.sel.head = *c
	}
	m.scrollToLine(m.copyMode.leaf, c.line, pv)
	return nil
}

// scrollToLine adjusts the leaf's scroll (lines up from the bottom) so the
// line is on screen.
func (m *Model) scrollToLine(leafID, line int, pv *paneView) {
	n := len(pv.lines)
	end := n - m.scroll[leafID]
	start := end - pv.rows
	switch {
	case line < start:
		m.scroll[leafID] = n - (line + pv.rows)
	case line >= end:
		m.scroll[leafID] = n - line - 1
	}
	m.scroll[leafID] = max(m.scroll[leafID], 0)
}

// --- paste -------------------------------------------------------------------

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// pasteIntoTerminal adds pasted text to the terminal's line. Several lines
// would each run as a command, so they are only sent after a y/n.
// cleanPaste normalizes newlines and drops escape sequences and control
// characters, so pasted text can never smuggle an Escape or Ctrl+C into a
// terminal or a chat.
func cleanPaste(text string) string {
	return orca.CleanText(normalizeNewlines(text))
}

func (m *Model) pasteIntoTerminal(handle, text string) tea.Cmd {
	parts := strings.Split(m.termLine[handle]+cleanPaste(text), "\n")
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 1 {
		m.termLine[handle] = parts[0]
		return nil
	}
	if m.paste != nil {
		m.setStatus("a paste is still running (Esc cancels it)", true)
		return nil
	}
	m.confirm = &confirmState{
		text:  fmt.Sprintf("Send %d lines to the terminal? Each one runs as if you pressed Enter.", len(parts)),
		apply: func() tea.Cmd { return m.startPaste(handle, parts) },
	}
	return nil
}

// pasteClipboard is ctrl+b ]: the clipboard into the focused input.
func (m *Model) pasteClipboard() tea.Cmd {
	k := m.tree.Focused().Content.Kind
	if k != split.KindChat && k != split.KindTerminal && k != split.KindLocal {
		m.setStatus("focus a chat or terminal to paste", false)
		return nil
	}
	clip := m.opts.Clipboard
	if clip == nil {
		m.setStatus("no clipboard configured", true)
		return nil
	}
	return func() tea.Msg {
		text, err := clip.Paste()
		return clipPasteMsg{text: text, err: err}
	}
}

func (m *Model) onClipPaste(msg clipPasteMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus("paste: "+shortErr(msg.err), true)
		return nil
	}
	if lt := m.focusedLocal(); lt != nil {
		m.keyLocal(lt, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(msg.text), Paste: true})
		return nil
	}
	if m.enterInsert(); m.mode != modeInsert {
		return nil
	}
	if h := m.focusedTerminal(); h != "" {
		return m.pasteIntoTerminal(h, msg.text)
	}
	m.input += cleanPaste(msg.text)
	return nil
}

// hasText: the leaf shows text that can be selected, copied and searched
// for links.
func hasText(k split.Kind) bool {
	return k == split.KindChat || k == split.KindTerminal || k == split.KindWorker || k == split.KindLocal
}
