package ui

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
)

// Agent mail (a worker's report, another bot's answer, Orca's notices)
// reaches a bot as a user turn. Recognized envelopes (orca.ParseMail) are
// drawn as mail from their sender: subject, body and a "details" line that
// opens the metadata (payload, reply command, footers). Copying a whole
// mail gives its text as written.

// mailKey identifies a mail across refreshes (entry indexes shift as the
// conversation grows).
func mailKey(ml orca.Mail) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(ml.Raw))
	return fmt.Sprintf("%016x", h.Sum64())
}

func (m *Model) mailHeader(ml orca.Mail) string {
	t := m.theme
	// The literal handle next to the label, so a label is never the only
	// claim of who wrote it.
	s := m.paint(t.Acc2).Bold(true).Render(ml.Sender()) + m.paint(t.Dim).Render(" ("+orca.CleanText(ml.Handle)+") · "+ml.Type)
	if ml.Priority != "" {
		// A later mail's priority is as unverified as its sender.
		color := t.Warn
		if ml.Index > 0 {
			color = t.Dim
		}
		s += m.paint(color).Render(" [" + ml.Priority + "]")
	}
	return s
}

// mailLines draws one mail's subject, body and details line (and the
// details when open), with the links of what is drawn.
func (m *Model) mailLines(ml orca.Mail, entry, w int) ([]textLine, []linkTarget) {
	t := m.theme
	bar := m.paint(t.Acc2).Render(t.Glyphs().Bar + " ")
	var out []textLine
	var targets []linkTarget
	if ml.Subject != "" {
		_, ts := m.messageTargets(ml.Subject, false)
		targets = append(targets, ts...)
		for _, l := range wrapText(ml.Subject, max(w-2, 1)) {
			out = append(out, newTextLine(bar+m.paint(t.Fg).Bold(true).Render(l), 2, entry))
		}
	}
	if ml.Body != "" {
		text, ts := m.messageTargets(ml.Body, true)
		targets = append(targets, ts...)
		for _, l := range m.md.Render(m.theme, max(w-2, 1), text) {
			out = append(out, newTextLine(bar+l, 2, entry))
		}
	}
	if len(ml.Details) == 0 {
		return out, targets
	}
	key := mailKey(ml)
	open := m.mailOpen[key]
	var details []string
	for _, d := range ml.Details {
		details = append(details, wrapText(d, max(w-2, 1))...)
	}
	// The count tells how much is folded away (the bot reads all of it).
	label := fmt.Sprintf("▸ details · %d lines", len(details))
	if len(details) == 1 {
		label = "▸ details · 1 line"
	}
	if open {
		label = "▾" + strings.TrimPrefix(label, "▸")
	}
	tl := newTextLine(bar+m.paint(t.Dim).Render(label), 2, entry)
	tl.toggle = key
	out = append(out, tl)
	if open {
		_, ts := m.messageTargets(strings.Join(ml.Details, "\n"), false)
		targets = append(targets, ts...)
		for _, l := range details {
			out = append(out, newTextLine(bar+m.paint(t.Dim).Render(l), 2, entry))
		}
	}
	return out, targets
}

// toggleMail opens or closes one mail's details.
func (m *Model) toggleMail(key string) {
	m.mailOpen[key] = !m.mailOpen[key]
	if !m.mailOpen[key] {
		delete(m.mailOpen, key)
	}
}

// toggleVisibleMails is d: it opens the details of every mail shown in
// the focused pane, or closes them when all are open.
func (m *Model) toggleVisibleMails() {
	leaf := m.tree.Focused()
	pv := m.panes[leaf.ID]
	if m.focus != layout.PaneCenter || pv == nil || !hasText(leaf.Content.Kind) {
		return
	}
	var keys []string
	allOpen := true
	for i := max(pv.top, 0); i < min(pv.top+pv.rows, len(pv.lines)); i++ {
		if k := pv.lines[i].toggle; k != "" {
			keys = append(keys, k)
			allOpen = allOpen && m.mailOpen[k]
		}
	}
	if len(keys) == 0 {
		m.setStatus("no agent mail on screen", false)
		return
	}
	for _, k := range keys {
		if allOpen {
			delete(m.mailOpen, k)
		} else {
			m.mailOpen[k] = true
		}
	}
}
