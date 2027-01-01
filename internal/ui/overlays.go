package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/theme"
)

var helpRows = [][2]string{
	{"h/l · ←/→", "focus left / right (every split)"},
	{"↑/↓", "focus stacked split, else list / scroll"},
	{"Tab · S-Tab", "cycle every pane"},
	{"j/k · g/G", "move in list / scroll chat"},
	{"Enter", "open bot / chat / item / worker"},
	{"Esc", "close the item card"},
	{"i · Esc", "write in chat or Orca terminal / back to NORMAL"},
	{"Orca term INSERT", "Enter send · ^C interrupt · ↑/↓ history"},
	{"/clear", "clear this chat: its agent forgets it (no y/n)"},
	{"local terminal", "every key goes to the shell · ^b ^b literal ^b"},
	{"Esc (pasting)", "stop a long paste after the chunk in flight"},
	{"r · 1-9", "answer Needs you (asks y/n)"},
	{"z", "zoom center"},
	{"b", "collapse / expand bots bar"},
	{"space", "open / close a bot's chats"},
	{"- · +", "collapse / expand all bots"},
	{"c", "sidebar: as the Orca GUI / every bot and chat"},
	{"t", "theme picker (type to filter)"},
	{"m · ^b m", "model / effort of the chat's bot"},
	{"o", "choose what the pane shows"},
	{"v · ^b [", "copy mode: hjkl, v/V select, y yank"},
	{"^b ]", "paste the clipboard into the input"},
	{"u · ^b u", "links in the pane: 1-9 open, y copy"},
	{"d", "agent mail on screen: open / close details"},
	{"q", "quit (Orca keeps running; local terminals stop)"},
	{"", ""},
	{"^b \" · ^b %", "split pane stacked / side by side"},
	{"^b ←↓↑→ · hjkl", "move between panes"},
	{"^b c", "new terminal: your shell in the bot's workspace"},
	{"^b x", "close pane (stops a local terminal)"},
	{"^b o", "picker: chat or terminal"},
	{"^b < > · alt+←→", "shrink / grow focused column"},
	{"^b H J K L", "resize split"},
	{"^b =", "reset column widths"},
	{"mouse", "drag borders · click focus · wheel scroll"},
	{"wheel on terminal", "scrollback (or to a program using the mouse)"},
	{"mouse drag", "select and copy (2× word, 3× line)"},
	{"click a link", "open it (http, https, mailto)"},
	{"click home row", "open the item (card) or worker"},
}

func (m *Model) renderOverlays(lines []string) []string {
	lines = m.renderCard(lines)
	switch {
	case m.confirm != nil:
		yes := m.confirm.yes
		if yes == "" {
			yes = "send"
		}
		text, fit := m.confirmLayout()
		last := max(len(text)-fit, 0)
		top := min(m.confirm.scroll, last)
		var body []string
		for _, l := range text[top:min(top+fit, len(text))] {
			body = append(body, m.paint(m.theme.Fg).Render(l))
		}
		keys := m.paint(m.theme.Acc).Bold(true).Render("y") + m.paint(m.theme.Dim).Render(" "+yes+"   ")
		if len(text) > fit {
			body = append(body, m.paint(m.theme.Warn).Render(fmt.Sprintf("lines %d–%d of %d · j/k scroll", top+1, min(top+fit, len(text)), len(text))))
			if top < last {
				keys = m.paint(m.theme.Faint).Render("y " + yes + " (read to the end first)   ")
			}
		}
		body = append(body, "", keys+m.paint(m.theme.Acc).Bold(true).Render("n")+m.paint(m.theme.Dim).Render(" cancel"))
		return m.overlayBox(lines, "CONFIRM", body, confirmWidth)
	case m.themePicker.open:
		return m.overlayBox(lines, "THEME", m.themePickerBody(), 40)
	case m.modelPicker.open:
		return m.overlayBox(lines, "MODEL", m.modelPickerBody(), 64)
	case m.picker.open:
		return m.overlayBox(lines, "OPEN IN PANE", m.pickerBody(), 70)
	case m.linkPicker.open:
		return m.overlayBox(lines, "LINKS", m.linkPickerBody(), 80)
	case m.help:
		var body []string
		for _, r := range helpRows {
			if r[0] == "" {
				body = append(body, "")
				continue
			}
			body = append(body, m.fit(m.paint(m.theme.Acc2).Render(r[0]), 20, m.theme.Bg)+m.paint(m.theme.Fg).Render(r[1]))
		}
		return m.overlayBox(lines, "shortcuts", body, 64)
	}
	return lines
}

// themeGroup is a theme's picker group; custom themes go under "Custom".
func themeGroup(t theme.Theme) string {
	if i, ok := theme.InfoFor(t.Name); ok {
		return i.Group
	}
	return "Custom"
}

// themePickerBody: filter line, the (filtered) themes under their group
// headers in a window that scrolls with the selection, and the hints.
func (m *Model) themePickerBody() []string {
	t := m.theme
	body := []string{m.paint(t.Acc).Bold(true).Render("filter › ") + m.paint(t.Fg).Render(m.themePicker.filter) + m.paint(t.Acc).Render("▍"), ""}
	list := m.pickerThemes()
	var rows []string
	sel, group := 0, ""
	for i, th := range list {
		if g := themeGroup(th); g != group {
			group = g
			rows = append(rows, m.paint(t.Dim).Bold(true).Render("— "+g+" —"))
		}
		marker, color := "  ", t.Fg
		if i == m.themePicker.index {
			marker, color = "▸ ", t.Acc
			sel = len(rows)
		}
		sw := m.paint(th.Acc).Render("■") + m.paint(th.Acc2).Render("■") + m.paint(th.You).Render("■") + m.paint(th.Warn).Render("■") + m.paint(th.Bad).Render("■")
		rows = append(rows, m.paint(t.Acc).Render(marker)+m.fit(m.paint(color).Render(th.Label()), 20, t.Bg)+sw)
	}
	if len(list) == 0 {
		rows = append(rows, m.paint(t.Dim).Render("no theme matches"))
	}
	// Window: box borders (2), filter + blank (2), blank + hint (2).
	maxRows := max(m.height-6, 3)
	top := m.themePicker.top
	if sel < top {
		top = sel
		// Show the group header right above the selection too.
		if top > 0 && !strings.HasPrefix(ansi.Strip(rows[sel-1]), "  ") {
			top--
		}
	}
	if sel >= top+maxRows {
		top = sel - maxRows + 1
	}
	top = max(min(top, len(rows)-maxRows), 0)
	m.themePicker.top = top
	body = append(body, rows[top:min(top+maxRows, len(rows))]...)
	more := ""
	if len(rows) > maxRows {
		more = fmt.Sprintf(" · %d/%d", m.themePicker.index+1, len(list))
	}
	body = append(body, "", m.paint(t.Dim).Render("type to filter · ↑/↓ preview · Enter save · Esc cancel"+more))
	return body
}

func (m *Model) pickerBody() []string {
	t := m.theme
	body := []string{m.paint(t.Acc).Bold(true).Render("filter › ") + m.paint(t.Fg).Render(m.picker.filter) + m.paint(t.Acc).Render("▍"), ""}
	entries := m.pickerEntries()
	if len(entries) == 0 {
		body = append(body, m.paint(t.Dim).Render("nothing matches"))
	}
	maxRows := max(m.height-12, 3)
	start := 0
	if m.picker.index >= maxRows {
		start = m.picker.index - maxRows + 1
	}
	for i := start; i < len(entries) && i < start+maxRows; i++ {
		e := entries[i]
		marker, color := "  ", t.Fg
		if i == m.picker.index {
			marker, color = "▸ ", t.Acc
		}
		kind := m.paint(t.Dim).Render("chat ")
		if e.content.Kind == split.KindTerminal {
			kind = m.paint(t.Dim).Render("term ")
		}
		body = append(body, m.paint(t.Acc).Render(marker)+kind+m.paint(color).Render(e.label))
	}
	body = append(body, "", m.paint(t.Dim).Render("type to filter · ↑/↓ move · Enter open · Esc cancel"))
	return body
}

// overlayBox centers a bordered box over the screen.
func (m *Model) overlayBox(lines []string, title string, body []string, wantW int) []string {
	w := min(wantW, m.width-2)
	contentW := 0
	for _, b := range body {
		contentW = max(contentW, ansi.StringWidth(b))
	}
	w = min(max(w, min(contentW+4, m.width-2)), m.width)
	h := min(len(body)+2, len(lines))
	if w < 6 || h < 3 {
		return lines
	}
	block := m.box(w, h, title, "", true, true, body)
	x := (m.width - w) / 2
	y := max((len(lines)-h)/2, 0)
	return overlay(lines, block, x, y)
}

// confirmWidth is the confirmation box's preferred width.
const confirmWidth = 64

// confirmLayout is the confirmation text wrapped to the box (every line of
// it: what is sent must be readable in full) and how many lines fit on
// screen at once.
func (m *Model) confirmLayout() ([]string, int) {
	if m.confirm == nil {
		return nil, 0
	}
	cw, _ := boxInner(min(confirmWidth, max(m.width-2, 6)), 3, true)
	lines := wrapText(m.confirm.text, max(cw, 1))
	if m.height <= 0 {
		return lines, len(lines) // no screen yet
	}
	// Box borders (2), the scroll line (1), a blank and the keys (2).
	return lines, max(m.height-5, 1)
}
