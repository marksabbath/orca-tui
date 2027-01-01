package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/usage"
)

// draw renders the whole screen: exactly height lines of exactly width
// cells.
func (m *Model) draw() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	m.framesDrawn++
	h := m.columnsHeight()
	g := m.geometry()
	side := m.renderSidebar(g.SideW, h)
	center := m.renderCenter(g, h)
	home := m.renderHome(g.HomeW, h)

	lines := make([]string, 0, m.height)
	for i := 0; i < h; i++ {
		lines = append(lines, at(side, i)+at(center, i)+at(home, i))
	}
	if m.height >= 2 {
		lines = append(lines, m.renderUsage(m.width))
	}
	lines = append(lines, m.renderStatus(m.width))
	lines = m.renderOverlays(lines)
	base := m.baseStyle()
	if base != "" {
		for i, l := range lines {
			lines[i] = base + strings.ReplaceAll(l, "\x1b[0m", "\x1b[0m"+base) + "\x1b[0m"
		}
	}
	return strings.Join(lines, "\n")
}

// baseStyle is the SGR sequence for theme fg on theme bg ("" when the
// terminal has no colors). View re-applies it after every reset so cells
// written without an explicit style (plain spaces, Glamour's padding) keep
// the theme instead of falling back to the terminal's default colors.
func (m *Model) baseStyle() string {
	probe := m.paint(m.theme.Fg).Render("x")
	if i := strings.Index(probe, "x"); i > 0 {
		return probe[:i]
	}
	return ""
}

func at(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// --- sidebar ---------------------------------------------------------------

var stateGlyph = map[int]string{stateIdle: "○", stateWorking: "●", stateNeedsYou: "◐", statePaused: "○"}

func (m *Model) stateColor(s int) string {
	switch s {
	case stateWorking:
		return m.theme.Ok
	case stateNeedsYou:
		return m.theme.Warn
	case statePaused:
		return m.theme.Faint
	default:
		return m.theme.Dim
	}
}

func (m *Model) renderSidebar(w, h int) []string {
	if w <= 0 {
		return make([]string, h)
	}
	focused := m.focus == layout.PaneSidebar
	if m.flags.SidebarCollapsed {
		return m.renderRail(w, h, focused)
	}
	cw, ih := boxInner(w, h, true)
	rows := m.sidebarRows()
	t := m.theme

	legend := []string{}
	if ih >= 10 {
		// Wraps like the mock's legend: states on one or two lines, keys last.
		working := m.paint(t.Ok).Render("●") + m.paint(t.Dim).Render(" working")
		needs := m.paint(t.Warn).Render("◐") + m.paint(t.Dim).Render(" needs you")
		idle := m.paint(t.Dim).Render("○ idle")
		legend = []string{m.paint(t.Faint).Render(strings.Repeat(t.Glyphs().Dotted, cw))}
		if one := working + "  " + needs + "  " + idle; ansi.StringWidth(one) <= cw {
			legend = append(legend, one)
		} else {
			legend = append(legend, working+"  "+idle, needs)
		}
		legend = append(legend, m.paint(t.Faint).Render("space · -/+ all · b bar"))
	}
	listH := ih - len(legend)
	// Keep the cursor visible.
	if m.sideCursor < m.sideScroll {
		m.sideScroll = m.sideCursor
	}
	if listH > 0 && m.sideCursor >= m.sideScroll+listH {
		m.sideScroll = m.sideCursor - listH + 1
	}
	m.sideScroll = max(0, min(m.sideScroll, max(len(rows)-listH, 0)))

	openChat := m.focusedChatID()
	var body []string
	for i := m.sideScroll; i < len(rows) && len(body) < listH; i++ {
		body = append(body, m.sidebarRowLine(rows[i], cw, focused && i == m.sideCursor, rows[i].chatID != "" && rows[i].chatID == openChat))
	}
	for len(body) < listH {
		body = append(body, "")
	}
	body = append(body, legend...)
	right := "«"
	if len(m.bots) > 0 {
		right = fmt.Sprintf("%d «", len(m.bots))
	}
	return m.box(w, h, "BOTS", right, focused, true, body)
}

func (m *Model) sidebarRowLine(r sidebarRow, w int, selected, open bool) string {
	t := m.theme
	bg := t.Bg
	if selected || open {
		bg = t.Sel
	}
	mark := m.spaces(1, bg)
	if selected {
		mark = m.paintOn(t.Acc, bg).Render("▎")
	}
	if r.head {
		b := m.bot(r.botID)
		if b == nil {
			return ""
		}
		st := m.botState(*b)
		caret := "▾"
		if m.collapsed[r.botID] {
			caret = "▸"
		}
		left := mark + m.paintOn(t.Dim, bg).Render(caret+" ") + m.paintOn(m.stateColor(st), bg).Render(stateGlyph[st]) +
			m.paintOn(t.Fg, bg).Bold(selected).Render(" "+b.Name)
		if n := len(m.visibleChats(r.botID)); m.collapsed[r.botID] && n > 1 {
			left += m.paintOn(t.Faint, bg).Render(fmt.Sprintf(" (%d)", n))
		}
		badge := ""
		if n := m.needsYou[r.botID]; n > 0 {
			badge = m.paintOn(t.Bg, t.Warn).Bold(true).Render(fmt.Sprintf(" %d ", n))
		}
		gap := w - ansi.StringWidth(left) - ansi.StringWidth(badge)
		if gap < 1 {
			return m.fit(left, w-ansi.StringWidth(badge), bg) + badge
		}
		return left + m.spaces(gap, bg) + badge
	}
	branch := t.Glyphs().Branch + " "
	if r.last {
		branch = t.Glyphs().LastBranch + " "
	}
	color := t.Dim
	if selected || open {
		color = t.Fg
	}
	s := mark + m.paintOn(t.Faint, bg).Render("  "+branch) + m.paintOn(color, bg).Render(r.title)
	if m.states[r.chatID] == "working" {
		s += m.paintOn(t.Ok, bg).Render(" ●")
	}
	return m.fit(s, w, bg)
}

func (m *Model) renderRail(w, h int, focused bool) []string {
	t := m.theme
	var body []string
	cur := m.currentSidebarBot()
	for _, b := range m.bots {
		st := m.botState(b)
		initial := strings.ToUpper(string([]rune(b.Name + "?")[0]))
		color := t.Fg
		if b.ID == cur {
			color = t.Acc
		}
		body = append(body, m.spaces(1, t.Bg)+m.paint(color).Bold(true).Render(initial)+m.paint(m.stateColor(st)).Render(stateGlyph[st]))
	}
	body = append(body, m.paint(t.Dim).Render(" »"))
	return m.box(w, h, "", "", focused, false, body)
}

// --- center ----------------------------------------------------------------

func (m *Model) renderCenter(g layout.Geometry, h int) []string {
	if g.CenterW <= 0 {
		return make([]string, h)
	}
	r := m.centerRect()
	rects := m.tree.Layout(r)
	leaves := m.tree.Leaves()
	rendered := map[int][]string{}
	m.panes = map[int]*paneView{}
	m.pruneLeafState()
	for _, l := range leaves {
		lr := rects[l.ID]
		rendered[l.ID] = m.renderLeaf(l, lr.W, lr.H)
		if pv := m.panes[l.ID]; pv != nil {
			// Content starts after the border and one padding column.
			pv.x, pv.y = lr.X+2, lr.Y+1
		}
	}
	sort.SliceStable(leaves, func(i, j int) bool { return rects[leaves[i].ID].X < rects[leaves[j].ID].X })
	out := make([]string, h)
	for y := 0; y < h; y++ {
		var b strings.Builder
		for _, l := range leaves {
			lr := rects[l.ID]
			if y >= lr.Y && y < lr.Y+lr.H {
				b.WriteString(at(rendered[l.ID], y-lr.Y))
			}
		}
		out[y] = b.String()
	}
	return out
}

func (m *Model) renderLeaf(l *split.Node, w, h int) []string {
	focused := m.focus == layout.PaneCenter && l == m.tree.Focused()
	switch l.Content.Kind {
	case split.KindChat:
		return m.renderChatLeaf(l, w, h, focused)
	case split.KindTerminal:
		return m.renderTerminalLeaf(l, w, h, focused)
	case split.KindWorker:
		return m.renderWorkerLeaf(l, w, h, focused)
	case split.KindLocal:
		return m.renderLocalLeaf(l, w, h, focused)
	}
	cw, ih := boxInner(w, h, true)
	t := m.theme
	body := make([]string, ih)
	hint := []string{
		m.paint(t.Dim).Render("empty pane"),
		m.paint(t.Faint).Render("ctrl+b o  choose a chat or terminal"),
		m.paint(t.Faint).Render("ctrl+b x  close"),
	}
	top := max((ih-len(hint))/2, 0)
	for i, s := range hint {
		if top+i < ih {
			pad := max((cw-ansi.StringWidth(s))/2, 0)
			body[top+i] = m.spaces(pad, t.Bg) + s
		}
	}
	return m.box(w, h, "EMPTY", "", focused, true, body)
}

func (m *Model) renderChatLeaf(l *split.Node, w, h int, focused bool) []string {
	t := m.theme
	c := l.Content
	b := m.bot(c.BotID)
	botName := c.BotID
	model := ""
	if b != nil {
		botName, model = b.Name, launchLabel(b.Launch)
	}
	chatTitle := c.Title
	if chatTitle == "" {
		chatTitle = m.chatTitle(c.BotID, c.ID)
	}
	title := strings.ToUpper(botName + " · " + chatTitle)
	conv, loaded := m.convs.Get(c.ID)
	right := ""
	if loaded && conv.State != "" {
		dot, color := "○", t.Dim
		if conv.State == "working" {
			dot, color = "●", t.Ok
		}
		right = m.paint(color).Render(dot) + m.paint(t.Dim).Render(" "+conv.State)
		if model != "" {
			right += m.paint(t.Dim).Render(" · " + model)
		}
	}

	cw, ih := boxInner(w, h, true)
	inputH := 0
	if ih >= 4 {
		inputH = 2
	}
	logH := ih - inputH
	var log []textLine
	var raws []string
	var targets map[int][]linkTarget
	if !loaded {
		log = []textLine{newTextLine(m.paint(t.Dim).Render("loading…"), 0, -1)}
	} else {
		log, raws, targets = m.chatLines(conv, botName, cw)
	}
	plinks := layoutLinks(log, targets, false)
	byLine := linksByLine(plinks)
	// Bottom-anchored window with scrollback.
	maxScroll := max(len(log)-logH, 0)
	if e, ok := m.pendingScroll[l.ID]; ok && loaded {
		// Bring an item's message on screen, its first line near the top.
		delete(m.pendingScroll, l.ID)
		for i, tl := range log {
			if tl.entry == e {
				m.scroll[l.ID] = max(0, min(len(log)-(i+logH), maxScroll))
				break
			}
		}
	}
	if m.scroll[l.ID] > maxScroll {
		m.scroll[l.ID] = maxScroll
	}
	end := len(log) - m.scroll[l.ID]
	start := max(end-logH, 0)
	body := make([]string, 0, ih)
	pad := logH - (end - start)
	for i := 0; i < pad; i++ {
		body = append(body, "")
	}
	for i := start; i < end; i++ {
		body = append(body, m.decorate(l.ID, i, log[i], byLine[i]))
	}
	m.panes[l.ID] = &paneView{w: cw, rows: logH, top: start - pad, lines: log, raws: raws, links: plinks}
	if m.scroll[l.ID] > 0 && len(body) > 0 {
		body[len(body)-1] = m.paint(t.Warn).Render(fmt.Sprintf("↓ %d more lines (j / G)", m.scroll[l.ID]))
	}
	if inputH > 0 {
		body = append(body, m.paint(t.Faint).Render(strings.Repeat(t.Glyphs().Rule, cw)))
		body = append(body, m.inputLine(cw, focused, m.input, "i to write…"))
	}
	return m.box(w, h, title, right, focused, true, body)
}

func (m *Model) inputLine(w int, focused bool, input, hint string) string {
	t := m.theme
	insert := focused && m.mode == modeInsert
	badge := m.paintOn(t.Bg, t.Dim).Render(" NORMAL ")
	if insert {
		badge = m.paintOn(t.Bg, t.Acc).Bold(true).Render(" INSERT ")
	}
	text := m.paint(t.Dim).Render(hint)
	if insert || input != "" && focused {
		text = m.paint(t.Fg).Render(strings.ReplaceAll(input, "\n", "⏎ "))
		if insert {
			text += m.paint(t.Acc).Render("▍")
		}
	}
	left := m.paint(t.Acc).Bold(true).Render("› ") + text
	avail := w - ansi.StringWidth(badge) - 1
	if avail < 4 {
		return m.fit(left, w, t.Bg)
	}
	// Keep the end of a long input visible.
	if ansi.StringWidth(left) > avail {
		left = m.paint(t.Acc).Bold(true).Render("› ") + ansi.TruncateLeft(text, ansi.StringWidth(left)-avail+1, "…")
	}
	return m.fit(left, avail, t.Bg) + m.spaces(1, t.Bg) + badge
}

const maxChips = 10

// chatLines renders a conversation: you vs bot headers, Glamour-rendered
// bot messages and tool calls as compact chips.
func (m *Model) chatLines(conv orca.Conversation, botName string, w int) ([]textLine, []string, map[int][]linkTarget) {
	t := m.theme
	var out []textLine
	var raws []string
	targets := map[int][]linkTarget{}
	chrome := func(s string) { out = append(out, newTextLine(s, 0, -1)) }
	var tools []orca.Entry
	flushTools := func() {
		if len(tools) == 0 {
			return
		}
		hidden := 0
		if len(tools) > maxChips {
			hidden = len(tools) - maxChips
			tools = tools[hidden:]
		}
		var chips []string
		if hidden > 0 {
			chips = append(chips, m.paint(t.Faint).Render(fmt.Sprintf("+%d", hidden)))
		}
		for _, e := range tools {
			icon, color := "✓", t.Ok
			if e.State == "running" {
				icon, color = "⟳", t.Warn
			} else if e.State != "" && e.State != "completed" {
				icon, color = "✗", t.Bad
			}
			chips = append(chips, m.paint(t.Faint).Render("(")+m.paint(color).Render(icon)+m.paint(t.Dim).Render(" "+e.Name)+m.paint(t.Faint).Render(")"))
		}
		line, lw := "  ", 2
		for _, c := range chips {
			cwid := ansi.StringWidth(c)
			if lw+cwid > w && lw > 2 {
				chrome(line)
				line, lw = "  ", 2
			}
			line += c + " "
			lw += cwid + 1
		}
		chrome(line)
		tools = nil
	}
	for _, e := range conv.Entries {
		if e.Kind == orca.EntryTool {
			tools = append(tools, e)
			continue
		}
		if e.Kind != orca.EntryMessage {
			continue
		}
		flushTools()
		if len(out) > 0 {
			chrome("")
		}
		if e.Role == "user" {
			if mails, ok := orca.ParseMail(e.Text); ok {
				for k, ml := range mails {
					if k > 0 {
						chrome("")
					}
					entry := len(raws)
					raws = append(raws, ml.Raw)
					var lines []textLine
					lines, targets[entry] = m.mailLines(ml, entry, w)
					chrome(m.mailHeader(ml))
					out = append(out, lines...)
				}
				continue
			}
		}
		entry := len(raws)
		raws = append(raws, strings.TrimSpace(e.Text))
		if e.Role == "system" {
			// Orca's own notes ("Context cleared"): a quiet line, not the bot.
			for _, l := range wrapText(strings.TrimSpace(e.Text), max(w-2, 1)) {
				out = append(out, newTextLine(m.paint(t.Faint).Render("· ")+m.paint(t.Dim).Render(l), 2, entry))
			}
			continue
		}
		if e.Role == "user" {
			chrome(m.paint(t.You).Bold(true).Render("you"))
			_, targets[entry] = m.messageTargets(strings.TrimSpace(e.Text), false)
			bar := m.paint(t.You).Render(t.Glyphs().Bar + " ")
			for _, l := range wrapText(strings.TrimSpace(e.Text), max(w-2, 1)) {
				out = append(out, newTextLine(bar+m.paint(t.Fg).Render(l), 2, entry))
			}
			continue
		}
		chrome(m.paint(t.Acc).Bold(true).Render(strings.ToLower(botName)))
		text, ts := m.messageTargets(strings.TrimSpace(e.Text), true)
		targets[entry] = ts
		bar := m.paint(t.Faint).Render(t.Glyphs().Bar + " ")
		for _, l := range m.md.Render(m.theme, max(w-2, 1), text) {
			out = append(out, newTextLine(bar+l, 2, entry))
		}
	}
	flushTools()
	if conv.State == "working" {
		chrome("")
		chrome(m.paint(t.Acc).Render("▍") + m.paint(t.Dim).Render(" working…"))
	}
	return out, raws, targets
}

// renderWorkerLeaf shows a worker's output, read-only: its transcript as
// a chat, or its terminal lines.
func (m *Model) renderWorkerLeaf(l *split.Node, w, h int, focused bool) []string {
	t := m.theme
	c := l.Content
	cw, ih := boxInner(w, h, true)
	out, ok := m.workers.Get(c.ID)
	var lines []textLine
	var raws []string
	var plinks []paneLink
	switch {
	case !ok:
		lines = []textLine{newTextLine(m.paint(t.Dim).Render("loading…"), 0, -1)}
	case out.Source == "terminal":
		for _, s := range out.Lines {
			lines = append(lines, newTextLine(m.paint(t.Fg).Render(ansi.Strip(s)), 0, 0))
		}
		plinks = layoutLinks(lines, nil, true)
	default:
		var targets map[int][]linkTarget
		lines, raws, targets = m.chatLines(out.Conv, "worker", cw)
		plinks = layoutLinks(lines, targets, false)
	}
	byLine := linksByLine(plinks)
	maxScroll := max(len(lines)-ih, 0)
	if m.scroll[l.ID] > maxScroll {
		m.scroll[l.ID] = maxScroll
	}
	end := len(lines) - m.scroll[l.ID]
	start := max(end-ih, 0)
	body := make([]string, 0, ih)
	for i := start; i < end; i++ {
		body = append(body, m.decorate(l.ID, i, lines[i], byLine[i]))
	}
	m.panes[l.ID] = &paneView{w: cw, rows: ih, top: start, lines: lines, raws: raws, links: plinks}
	right := "read-only"
	if out.Worker != "" {
		right += " · " + out.Worker
	}
	return m.box(w, h, strings.ToUpper("WORKER · "+c.Title), m.paint(t.Dim).Render(right), focused, true, body)
}

func (m *Model) renderTerminalLeaf(l *split.Node, w, h int, focused bool) []string {
	t := m.theme
	c := l.Content
	title := strings.ToUpper("TERM · " + c.Title)
	scr, ok := m.screens.Get(c.ID)
	cw, ih := boxInner(w, h, true)
	inputH := 0
	if ih >= 4 {
		inputH = 2
	}
	ih -= inputH
	var lines []textLine
	if !ok {
		lines = []textLine{newTextLine(m.paint(t.Dim).Render("loading…"), 0, -1)}
	} else {
		for _, s := range scr.Lines {
			lines = append(lines, newTextLine(m.paint(t.Fg).Render(ansi.Strip(s)), 0, 0))
		}
	}
	maxScroll := max(len(lines)-ih, 0)
	if m.scroll[l.ID] > maxScroll {
		m.scroll[l.ID] = maxScroll
	}
	end := len(lines) - m.scroll[l.ID]
	start := max(end-ih, 0)
	plinks := layoutLinks(lines, nil, true)
	byLine := linksByLine(plinks)
	body := make([]string, 0, ih+2)
	for i := start; i < end; i++ {
		body = append(body, m.decorate(l.ID, i, lines[i], byLine[i]))
	}
	m.panes[l.ID] = &paneView{w: cw, rows: ih, top: start, lines: lines, links: plinks}
	if inputH > 0 {
		for len(body) < ih {
			body = append(body, "")
		}
		body = append(body, m.paint(t.Faint).Render(strings.Repeat(t.Glyphs().Rule, cw)))
		body = append(body, m.inputLine(cw, focused, m.termLine[c.ID], "i to type a line…"))
	}
	return m.box(w, h, title, m.paint(t.Dim).Render("line mode"), focused, true, body)
}

// --- home ------------------------------------------------------------------

func (m *Model) renderHome(w, h int) []string {
	if w <= 0 {
		return make([]string, h)
	}
	focused := m.focus == layout.PaneHome
	cw, ih := boxInner(w, h, true)
	botID := m.homeBotID()
	name := ""
	if b := m.bot(botID); b != nil {
		name = b.Name
	}
	lines := m.homeLines(cw)
	selIdx, n := -1, 0
	for i, l := range lines {
		if l.selectable {
			if n == m.homeCursor {
				selIdx = i
			}
			n++
		}
	}
	if m.homeCursor >= n && n > 0 {
		m.homeCursor = n - 1
	}
	if selIdx >= 0 && focused {
		if selIdx < m.homeScroll {
			m.homeScroll = selIdx
		}
		if selIdx >= m.homeScroll+ih {
			m.homeScroll = selIdx - ih + 1
		}
	}
	m.homeScroll = max(0, min(m.homeScroll, max(len(lines)-ih, 0)))
	g := m.geometry()
	m.homeView = homeViewState{x: g.HomeX + 2, y: 1, w: cw, rows: ih, scroll: m.homeScroll, lines: lines}
	if m.hoverHome >= len(lines) {
		m.hoverHome = -1
	}
	var body []string
	for i := m.homeScroll; i < len(lines) && len(body) < ih; i++ {
		sel := focused && i == selIdx
		bg := m.theme.Bg
		if sel {
			bg = m.theme.Sel
		}
		row := m.fit(lines[i].render(bg, sel), cw, bg)
		switch {
		case i == m.hoverHome:
			row = underline(row)
			if m.opts.PointerShape {
				row = pointerOn + row
			}
		case i == m.prevHover && m.opts.PointerShape:
			row = pointerOff + row
		}
		body = append(body, row)
	}
	right := ""
	if res, ok := m.items[botID]; ok {
		open := 0
		for _, it := range res.Items {
			if it.Status != orca.StatusDone && it.Status != orca.StatusCanceled {
				open++
			}
		}
		right = fmt.Sprintf("%d open", open)
	}
	return m.box(w, h, strings.ToUpper("HOME · "+name), right, focused, true, body)
}

// --- usage line --------------------------------------------------------------

type providerLook struct {
	glyph string
	color string
}

var providerLooks = map[string]providerLook{
	"claude":      {"\U000f06a9", "#d97757"}, // nf-md-robot
	"codex":       {"\uf120", "#e6e6e6"},     // nf-fa-terminal
	"antigravity": {"\uf1a0", "#4f8cff"},     // nf-fa-google
	"copilot":     {"\uf4b8", "#9b8cff"},     // nf-oct-copilot
}

func (m *Model) levelColor(pct float64) string {
	switch usage.LevelOf(pct) {
	case usage.Bad:
		return m.theme.Bad
	case usage.Warn:
		return m.theme.Warn
	default:
		return m.theme.Ok
	}
}

func (m *Model) usageSegment(p usage.Provider, now time.Time, barCells int, names bool) string {
	t := m.theme
	look, ok := providerLooks[p.Key]
	if !ok {
		look = providerLook{color: t.Dim}
	}
	var icon string
	if m.opts.Config.NerdFontIcons() && look.glyph != "" {
		icon = m.paint(look.color).Render(look.glyph)
	} else {
		initial, _ := utf8.DecodeRuneInString(p.Name)
		if initial == utf8.RuneError {
			initial = '?'
		}
		icon = m.paintOn(t.Bg, look.color).Bold(true).Render(strings.ToUpper(string(initial)))
	}
	s := icon
	if names {
		s += m.paint(t.Dim).Render(" " + orca.CleanText(p.Name))
	}
	if p.Session == nil {
		return s
	}
	pct := p.Session.Percent
	if barCells > 0 {
		filled := int(math.Round(pct / 100 * float64(barCells)))
		filled = max(0, min(filled, barCells))
		g := t.Glyphs()
		s += " " + m.paint(m.levelColor(pct)).Render(strings.Repeat(g.Meter, filled)) + m.paint(t.Faint).Render(strings.Repeat(g.MeterEmpty, barCells-filled))
	}
	s += " " + m.paint(m.levelColor(pct)).Bold(true).Render(fmt.Sprintf("%.0f%%", pct))
	if p.Weekly != nil {
		s += m.paint(m.levelColor(p.Weekly.Percent)).Bold(true).Render(fmt.Sprintf("/%.0f%%", p.Weekly.Percent))
	}
	if p.Session.Stale(now) {
		age := usage.HumanAge(now.Sub(p.Session.At))
		if now.Sub(p.Session.At) < usage.StaleAfter {
			age = "reset"
		}
		s += m.paint(t.Dim).Italic(true).Render(" " + age)
	}
	return s
}

func (m *Model) renderUsage(w int) string {
	t := m.theme
	now := m.opts.Now()
	providers := usage.Summarize(m.readings)
	right := ""
	if len(m.readings) > 0 {
		right = m.paint(t.Dim).Render("5h/wk · updated " + usage.HumanAge(now.Sub(usage.Latest(m.readings))) + " ago ")
		if usage.HumanAge(now.Sub(usage.Latest(m.readings))) == "now" {
			right = m.paint(t.Dim).Render("5h/wk · updated just now ")
		}
	} else if m.usageErr != nil {
		right = m.paint(t.Dim).Render("usage unavailable ")
	}
	variants := []struct {
		bar   int
		names bool
	}{{10, true}, {5, true}, {5, false}, {0, false}}
	for _, v := range variants {
		var segs []string
		for _, p := range providers {
			segs = append(segs, m.usageSegment(p, now, v.bar, v.names))
		}
		left := m.spaces(1, t.Bg) + strings.Join(segs, m.spaces(3, t.Bg))
		gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
		if gap >= 1 {
			return left + m.spaces(gap, t.Bg) + right
		}
	}
	var segs []string
	for _, p := range providers {
		segs = append(segs, m.usageSegment(p, now, 0, false))
	}
	return m.fit(m.spaces(1, t.Bg)+strings.Join(segs, m.spaces(2, t.Bg)), w, t.Bg)
}

// --- status line -------------------------------------------------------------

func (m *Model) renderStatus(w int) string {
	t := m.theme
	bg := t.Bg2
	logo := " orca "
	if m.prefix {
		logo = " orca ^b "
	}
	s := m.paintOn(t.Bg, t.Acc).Bold(true).Render(logo) + m.spaces(1, bg)
	names := []string{"bots", "chat", "home"}
	for i, n := range names {
		label := fmt.Sprintf("%d:%s", i, n)
		style := m.paintOn(t.Dim, bg)
		if layout.Pane(i) == m.focus {
			label += "*"
			style = m.paintOn(t.Acc, bg).Bold(true)
		}
		s += style.Render(" "+label+" ") + m.spaces(1, bg)
	}
	if m.flags.Zoom {
		s += m.paintOn(t.Warn, bg).Render(" Z ")
	}
	if m.focusedLocal() != nil && !m.copyMode.on {
		s += m.paintOn(t.Bg, t.Ok).Bold(true).Render(" TERM ") + m.paintOn(t.Dim, bg).Render(" keys go to the shell · ^b prefix ")
	}
	if m.copyMode.on {
		s += m.paintOn(t.Bg, t.Warn).Bold(true).Render(" COPY ") + m.paintOn(t.Dim, bg).Render(" hjkl move · v/V select · y yank · Esc cancel ")
	}
	if m.paste != nil {
		s += m.paintOn(t.Bg, t.Warn).Bold(true).Render(" PASTE ") + m.paintOn(t.Warn, bg).Render(" "+m.pasteProgress()+" ")
	}
	if m.connErr != nil {
		s += m.paintOn(t.Bad, bg).Bold(true).Render(" offline: " + shortErr(m.connErr) + " ")
	} else if m.opts.Fallback != nil && m.opts.Fallback() {
		s += m.paintOn(t.Warn, bg).Render(" via cli ")
	}
	if m.status != "" && m.opts.Now().Sub(m.statusAt) < 8*time.Second {
		color := t.Dim
		if m.statusBad {
			color = t.Bad
		}
		s += m.paintOn(color, bg).Render(" " + m.status + " ")
	}
	right := m.paintOn(t.Dim, bg).Render("^b prefix · ? help · " + m.opts.Now().Format("15:04") + " ")
	gap := w - ansi.StringWidth(s) - ansi.StringWidth(right)
	if gap < 1 {
		return m.fit(s, w, bg)
	}
	return s + m.spaces(gap, bg) + right
}
