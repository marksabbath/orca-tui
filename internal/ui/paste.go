package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// A multi-line paste into a terminal goes out in chunks: each chunk is one
// `orca terminal send` without --enter, so the CLI writes it to the PTY
// verbatim, every line ended by a carriage return (what the Enter key
// sends). Chunks go one after another, each with its own write timeout, and
// the next only starts once the previous one answered: order is kept, Esc
// stops what has not gone out yet, and a failure stops the paste without
// retrying (a retry could type lines twice).
var (
	pasteChunkLines = 32
	pasteChunkBytes = 4096
)

type pasteState struct {
	id     int
	handle string
	lines  []string
	sent   int // lines confirmed sent
	cancel bool
}

type pasteChunkMsg struct {
	id      int
	from, n int
	err     error
}

// startPaste sends lines to the terminal, chunk by chunk.
func (m *Model) startPaste(handle string, lines []string) tea.Cmd {
	m.pasteSeq++
	m.paste = &pasteState{id: m.pasteSeq, handle: handle, lines: lines}
	m.termLine[handle] = ""
	return tea.Batch(m.sendPasteChunk(), m.boostTerminal(handle))
}

func (m *Model) sendPasteChunk() tea.Cmd {
	p := m.paste
	from, n, size := p.sent, 0, 0
	for from+n < len(p.lines) && n < pasteChunkLines {
		l := len(p.lines[from+n]) + 1
		if n > 0 && size+l > pasteChunkBytes {
			break
		}
		size += l
		n++
	}
	text := strings.Join(p.lines[from:from+n], "\r") + "\r"
	m.setStatus(m.pasteProgress(), false)
	w, id, handle := m.opts.Writer, p.id, p.handle
	return func() tea.Msg {
		c, cancel := writeCtx()
		defer cancel()
		return pasteChunkMsg{id: id, from: from, n: n, err: w.TerminalSend(c, handle, text, false)}
	}
}

func (m *Model) pasteProgress() string {
	p := m.paste
	if p == nil {
		return ""
	}
	if p.cancel {
		return fmt.Sprintf("pasting %d/%d lines… cancelling", p.sent, len(p.lines))
	}
	return fmt.Sprintf("pasting %d/%d lines… Esc cancels", p.sent, len(p.lines))
}

func (m *Model) onPasteChunk(msg pasteChunkMsg) tea.Cmd {
	p := m.paste
	if p == nil || p.id != msg.id {
		return nil
	}
	total := len(p.lines)
	if msg.err != nil {
		m.paste = nil
		end := msg.from + msg.n
		s := fmt.Sprintf("paste stopped at line %d: %d of %d lines sent, ", msg.from+1, msg.from, total)
		if msg.n == 1 {
			s += fmt.Sprintf("line %d may be partly typed", msg.from+1)
		} else {
			s += fmt.Sprintf("lines %d–%d may be partly typed", msg.from+1, end)
		}
		if end < total {
			s += fmt.Sprintf(", %d not sent", total-end)
		}
		m.setStatus(s+": "+shortErr(msg.err), true)
		return m.fetchScreen(p.handle)
	}
	p.sent += msg.n
	switch {
	case p.sent >= total:
		m.paste = nil
		m.setStatus(fmt.Sprintf("%d lines pasted", total), false)
		return tea.Batch(m.fetchScreen(p.handle), m.boostTerminal(p.handle))
	case p.cancel:
		m.paste = nil
		m.setStatus(fmt.Sprintf("paste cancelled: %d of %d lines sent", p.sent, total), false)
		return m.fetchScreen(p.handle)
	}
	return tea.Batch(m.sendPasteChunk(), m.fetchScreen(p.handle), m.boostTerminal(p.handle))
}

// cancelPaste is Esc while a paste runs: the chunk in flight finishes,
// nothing after it is sent.
func (m *Model) cancelPaste() {
	m.paste.cancel = true
	m.setStatus(m.pasteProgress(), false)
}
