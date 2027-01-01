package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/split"
)

// Orca terminal leaves (opened from the picker) are in line mode: INSERT
// builds a line locally and Enter sends it with `orca terminal send`.
// ctrl+b c opens a local terminal instead (localterm.go).

const (
	// fastTermInterval and fastTermWindow: after a send, that terminal is
	// read every 250 ms for a few seconds so the output shows up quickly.
	fastTermInterval = 250 * time.Millisecond
	fastTermWindow   = 3 * time.Second
	// termHistoryMax is how many sent lines each pane remembers.
	termHistoryMax = 50
)

type (
	termSentMsg struct {
		handle  string
		what    string
		err     error
		restore string
	}
)

// ctxT keeps the write closures short.
type ctxT = context.Context

// termState is one terminal's local line editor.
type termState struct {
	history []string
	pos     int    // index into history while browsing; len(history) = the draft
	draft   string // the line being typed before browsing history
}

func (m *Model) focusedTerminal() string {
	if c := m.tree.Focused().Content; c.Kind == split.KindTerminal {
		return c.ID
	}
	return ""
}

func (m *Model) term(handle string) *termState {
	s := m.termHist[handle]
	if s == nil {
		s = &termState{}
		m.termHist[handle] = s
	}
	return s
}

// keyTerminalInsert edits the focused terminal's line.
func (m *Model) keyTerminalInsert(handle string, k tea.KeyMsg) tea.Cmd {
	if k.Paste {
		return m.pasteIntoTerminal(handle, string(k.Runes))
	}
	line := m.termLine[handle]
	st := m.term(handle)
	switch k.String() {
	case "esc":
		m.mode = modeNormal
		return nil
	case "ctrl+c":
		return m.terminalWrite(handle, "interrupt sent", "", func(c ctxT) error {
			return m.opts.Writer.TerminalInterrupt(c, handle)
		})
	case "enter":
		m.termLine[handle] = ""
		st.draft, st.pos = "", len(st.history)
		if line == "" {
			// An empty --text is refused by the CLI; a bare CR is Enter.
			return m.terminalWrite(handle, "enter sent", "", func(c ctxT) error {
				return m.opts.Writer.TerminalSend(c, handle, "\r", false)
			})
		}
		if n := len(st.history); n == 0 || st.history[n-1] != line {
			st.history = append(st.history, line)
			if len(st.history) > termHistoryMax {
				st.history = st.history[len(st.history)-termHistoryMax:]
			}
		}
		st.pos = len(st.history)
		return m.terminalWrite(handle, "sent", line, func(c ctxT) error {
			return m.opts.Writer.TerminalSend(c, handle, line, true)
		})
	case "up":
		if st.pos == len(st.history) {
			st.draft = line
		}
		if st.pos > 0 {
			st.pos--
			m.termLine[handle] = st.history[st.pos]
		}
		return nil
	case "down":
		if st.pos < len(st.history) {
			st.pos++
			if st.pos == len(st.history) {
				m.termLine[handle] = st.draft
			} else {
				m.termLine[handle] = st.history[st.pos]
			}
		}
		return nil
	case "backspace":
		if r := []rune(line); len(r) > 0 {
			m.termLine[handle] = string(r[:len(r)-1])
		}
		return nil
	case "ctrl+u":
		m.termLine[handle] = ""
		return nil
	}
	switch k.Type {
	case tea.KeyRunes:
		m.termLine[handle] = line + string(k.Runes)
	case tea.KeySpace:
		m.termLine[handle] = line + " "
	}
	return nil
}

// terminalWrite runs a write and turns on fast polling for that terminal.
func (m *Model) terminalWrite(handle, what, restore string, write func(ctxT) error) tea.Cmd {
	send := func() tea.Msg {
		c, cancel := writeCtx()
		defer cancel()
		return termSentMsg{handle: handle, what: what, err: write(c), restore: restore}
	}
	return tea.Batch(send, m.boostTerminal(handle))
}

// boostTerminal polls a terminal every fastTermInterval for fastTermWindow.
func (m *Model) boostTerminal(handle string) tea.Cmd {
	m.fastTerm[handle] = m.opts.Now().Add(fastTermWindow)
	if m.fastTicking {
		return nil
	}
	m.fastTicking = true
	return m.tick(tickTermFast)
}

func (m *Model) onTermSent(msg termSentMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus("terminal: "+shortErr(msg.err), true)
		if msg.restore != "" && m.termLine[msg.handle] == "" {
			m.termLine[msg.handle] = msg.restore
		}
		return nil
	}
	m.setStatus(msg.what, false)
	return m.fetchScreen(msg.handle)
}

// onFastTermTick reads the boosted terminals still on screen; it stops
// re-arming once every window has passed.
func (m *Model) onFastTermTick() tea.Cmd {
	now := m.opts.Now()
	visible := map[string]bool{}
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == split.KindTerminal {
			visible[l.Content.ID] = true
		}
	}
	var cmds []tea.Cmd
	for h, until := range m.fastTerm {
		if !now.Before(until) || !visible[h] {
			delete(m.fastTerm, h)
			continue
		}
		cmds = append(cmds, m.fetchScreen(h))
	}
	if len(m.fastTerm) == 0 {
		m.fastTicking = false
		return tea.Batch(cmds...)
	}
	return tea.Batch(append(cmds, m.tick(tickTermFast))...)
}
