package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/links"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// itemCard is the item detail drawn over the chat an item opened.
type itemCard struct {
	botID   string
	chatID  string
	item    orca.Item
	comment string
	// Geometry of the last frame, for clicks.
	x, y, w, h int
	optionRows map[int]int    // screen row → option index
	linkRows   map[int]string // screen row → URL
}

type flashState struct {
	leaf, entry int
	until       time.Time
}

// pendingItem waits for the chat's conversation to find the question.
type pendingItem struct {
	leaf   int
	chatID string
	item   orca.Item
}

type (
	itemDetailMsg struct {
		number int
		detail orca.ItemDetail
		err    error
	}
	flashEndMsg struct{}
	workerMsg   struct {
		dispatch string
		out      orca.WorkerOutput
		err      error
	}
)

// flashFor is how long the matched message stays highlighted.
const flashFor = time.Second

// itemChat is the chat an item opens: its own chat when that chat is still
// open, else the bot's Home (fellBack). bots.chats leaves closed chats out,
// so a chat that is not listed counts as closed.
func (m *Model) itemChat(botID string, it orca.Item) (string, bool) {
	home := m.homeChatID(botID)
	if it.Chat == nil || it.Chat.ID == "" {
		return home, true
	}
	if it.Chat.ID == home {
		return home, false
	}
	for _, c := range m.chats[botID] {
		if c.ID == it.Chat.ID && !c.Closed {
			return c.ID, false
		}
	}
	return home, true
}

func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// containsNumber finds "#n" (or "item n", "item:n") not followed by a digit.
func containsNumber(text string, n int) bool {
	num := strconv.Itoa(n)
	for _, p := range []string{"#" + num, "item " + num, "item:" + num} {
		for i := 0; ; {
			j := strings.Index(text[i:], p)
			if j < 0 {
				break
			}
			end := i + j + len(p)
			if end >= len(text) || !unicode.IsDigit(rune(text[end])) {
				return true
			}
			i = end
		}
	}
	return false
}

// matchItemEntry is the message (ordinal among message entries) where the
// bot most recently mentioned the item: its question, gist, a decision,
// its title or its number. -1 when none does.
func matchItemEntry(conv orca.Conversation, it orca.Item) int {
	var needles []string
	add := func(s string) {
		s = normalize(s)
		if r := []rune(s); len(r) > 60 {
			s = string(r[:60])
		}
		if len(s) >= 6 {
			needles = append(needles, s)
		}
	}
	if q := it.Question; q != nil {
		add(q.Text)
		add(q.Gist)
		for _, d := range q.Decisions {
			add(d.Question)
		}
	}
	add(it.Title)
	type msg struct {
		ord  int
		text string
		bot  bool
	}
	var msgs []msg
	for _, e := range conv.Entries {
		if e.Kind == orca.EntryMessage {
			msgs = append(msgs, msg{len(msgs), normalize(e.Text), e.Role != "user"})
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if !msgs[i].bot {
			continue
		}
		for _, n := range needles {
			if strings.Contains(msgs[i].text, n) {
				return msgs[i].ord
			}
		}
		if containsNumber(msgs[i].text, it.Number) {
			return msgs[i].ord
		}
	}
	return -1
}

// openItem opens the item's chat in the focused center pane, scrolls to the
// question and shows the item card on top.
func (m *Model) openItem(it orca.Item) tea.Cmd {
	botID := m.homeBotID()
	chatID, fellBack := m.itemChat(botID, it)
	if chatID == "" {
		m.setStatus("no chat to open for this item", true)
		return nil
	}
	cursor, scroll := m.homeCursor, m.homeScroll
	m.focus = layout.PaneCenter
	cmd := m.open(m.chatContent(botID, chatID))
	if m.homeBotID() == botID {
		m.homeCursor, m.homeScroll = cursor, scroll
	}
	leaf := m.tree.Focused().ID
	m.card = &itemCard{botID: botID, chatID: chatID, item: it}
	m.pending = &pendingItem{leaf: leaf, chatID: chatID, item: it}
	if fellBack && it.Chat != nil && it.Chat.ID != "" {
		m.setStatus(fmt.Sprintf("#%d's chat is closed: showing Home", it.Number), false)
	}
	var flash tea.Cmd
	if conv, ok := m.convs.Peek(chatID); ok {
		flash = m.resolvePending(conv)
	}
	return tea.Batch(cmd, m.fetchItemDetail(it.Number), flash)
}

// resolvePending finds the question in a loaded conversation; the next
// render scrolls to it and flashes it.
func (m *Model) resolvePending(conv orca.Conversation) tea.Cmd {
	p := m.pending
	m.pending = nil
	idx := matchItemEntry(conv, p.item)
	if idx < 0 {
		m.scroll[p.leaf] = 0
		return nil
	}
	m.pendingScroll[p.leaf] = idx
	m.flash = &flashState{leaf: p.leaf, entry: idx, until: m.opts.Now().Add(flashFor)}
	return m.opts.Tick(flashFor, func(time.Time) tea.Msg { return flashEndMsg{} })
}

func (m *Model) fetchItemDetail(n int) tea.Cmd {
	r := m.opts.Reader
	return m.guard(fmt.Sprintf("item:%d", n), func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		d, err := r.ItemShow(c, n)
		return itemDetailMsg{number: n, detail: d, err: err}
	})
}

func (m *Model) onItemDetail(msg itemDetailMsg) {
	delete(m.inflight, fmt.Sprintf("item:%d", msg.number))
	if msg.err != nil || m.card == nil || m.card.item.Number != msg.number {
		return
	}
	m.card.comment = msg.detail.LatestComment()
	if m.card.item.Description == "" {
		m.card.item.Description = msg.detail.Item.Description
	}
	if len(m.card.item.Links) == 0 {
		m.card.item.Links = msg.detail.Item.Links
	}
	if m.card.item.DoneMeans == "" {
		m.card.item.DoneMeans = msg.detail.Item.DoneMeans
	}
}

// --- workers -----------------------------------------------------------------

// openWorker shows a worker's output in a new side-by-side split.
func (m *Model) openWorker(w orca.Work) tea.Cmd {
	id := w.DispatchID
	if id == "" {
		id = w.ID
	}
	if id == "" {
		m.setStatus("this worker has no dispatch id to read", true)
		return nil
	}
	m.focus = layout.PaneCenter
	m.tree.Split(split.SideBySide)
	return m.open(split.Content{Kind: split.KindWorker, ID: id, Title: w.Title})
}

// workerLimit is how many transcript rows a worker split reads.
const workerLimit = 40

func (m *Model) fetchWorker(id string) tea.Cmd {
	r := m.opts.Reader
	return m.guard("worker:"+id, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		out, err := r.WorkerRead(c, id, workerLimit)
		return workerMsg{dispatch: id, out: out, err: err}
	})
}

// --- card ------------------------------------------------------------------------

// renderCard draws the card over the leaf showing the item's chat.
func (m *Model) renderCard(lines []string) []string {
	c := m.card
	if c == nil {
		return lines
	}
	var leaf *split.Node
	for _, l := range m.tree.Leaves() {
		if l.Content.Kind == split.KindChat && l.Content.ID == c.chatID {
			leaf = l
		}
	}
	if leaf == nil {
		m.card = nil
		return lines
	}
	r := m.tree.Layout(m.centerRect())[leaf.ID]
	w := r.W - 4
	maxH := r.H - 4
	if w < 20 || maxH < 5 {
		return lines
	}
	t := m.theme
	inner := w - 4
	type row struct {
		s      string
		option int
		url    string
	}
	var rows []row
	text := func(s, color string) {
		for _, l := range wrapText(s, inner) {
			rows = append(rows, row{s: m.linkify(m.paint(color).Render(l)), option: -1})
		}
	}
	label := func(name string) { rows = append(rows, row{s: m.paint(t.Dim).Bold(true).Render(name), option: -1}) }
	it := c.item
	if q := it.Question; q != nil {
		text(strings.TrimSpace(firstNonEmpty(q.Text, q.Gist)), t.Fg)
		n := 0
		for _, d := range q.Decisions {
			if d.Question != "" {
				rows = append(rows, row{s: "", option: -1})
				text(d.Question, t.Acc2)
			}
			for _, rp := range d.Replies {
				n++
				s := m.paint(t.Acc).Bold(true).Render(strconv.Itoa(n)) + " " + m.paint(t.Fg).Render(rp.Label)
				if rp.Recommended {
					s += m.paint(t.Acc).Render(" ★ recommended")
				}
				rows = append(rows, row{s: s, option: n - 1})
			}
		}
	} else if it.Description != "" {
		text(it.Description, t.Fg)
	}
	if it.DoneMeans != "" {
		rows = append(rows, row{option: -1})
		label("Done means")
		text(it.DoneMeans, t.Fg)
	}
	if c.comment != "" {
		rows = append(rows, row{option: -1})
		label("Latest comment")
		text(c.comment, t.Fg)
	}
	var urls []string
	for _, l := range it.Links {
		if l.Kind == "url" && links.Allowed(l.Ref) {
			urls = append(urls, l.Ref)
		}
	}
	src := it.Description + " " + it.DoneMeans + " " + c.comment
	if it.Question != nil {
		src += " " + it.Question.Text
	}
	for _, f := range links.Find(src) {
		urls = append(urls, f.URL)
	}
	if len(urls) > 0 {
		rows = append(rows, row{option: -1})
		label("Links")
		seen := map[string]bool{}
		for _, u := range urls {
			if seen[u] {
				continue
			}
			seen[u] = true
			rows = append(rows, row{s: m.paint(t.Dim).Render("↗ ") + m.styleLink(m.paint(t.Fg).Render(ansi.Truncate(u, inner-2, "…")), 0, inner, u), option: -1, url: u})
		}
	}
	hint := "Esc close"
	if it.Question != nil {
		hint = "1-9 or click an option to answer (asks y/n) · Esc close"
	}
	rows = append(rows, row{option: -1}, row{s: m.paint(t.Faint).Render(hint), option: -1})
	if len(rows) > maxH-2 {
		rows = append(rows[:maxH-3], row{s: m.paint(t.Dim).Render("…"), option: -1})
	}
	h := len(rows) + 2
	body := make([]string, len(rows))
	c.x, c.y, c.w, c.h = r.X+2, r.Y+1, w, h
	c.optionRows, c.linkRows = map[int]int{}, map[int]string{}
	for i, rw := range rows {
		body[i] = rw.s
		if rw.option >= 0 {
			c.optionRows[c.y+1+i] = rw.option
		}
		if rw.url != "" {
			c.linkRows[c.y+1+i] = rw.url
		}
	}
	title := fmt.Sprintf("#%d %s", it.Number, it.Title)
	block := m.box(w, h, title, statusLabel(it.Status), true, true, body)
	return overlay(lines, block, c.x, c.y)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func statusLabel(s string) string {
	switch s {
	case orca.StatusNeedsYou:
		return "needs you"
	case orca.StatusWorking:
		return "in progress"
	}
	return s
}

// linkify styles the URLs found in a rendered line.
func (m *Model) linkify(styled string) string {
	plain := ansi.Strip(styled)
	found := links.Find(plain)
	for i := len(found) - 1; i >= 0; i-- {
		f := found[i]
		from := ansi.StringWidth(plain[:f.Start])
		styled = m.styleLink(styled, from, from+ansi.StringWidth(plain[f.Start:f.End]), f.URL)
	}
	return styled
}

// cardClick handles a press inside the card; it reports whether it was.
func (m *Model) cardClick(x, y int) (tea.Cmd, bool) {
	c := m.card
	if c == nil || x < c.x || x >= c.x+c.w || y < c.y || y >= c.y+c.h {
		return nil, false
	}
	if o, ok := c.optionRows[y]; ok {
		return m.askAnswerItem(c.item, o), true
	}
	if u, ok := c.linkRows[y]; ok {
		return m.openLink(u), true
	}
	return nil, true
}

// --- home hit testing and hover -------------------------------------------------

// homeView is what the last frame drew in Home.
type homeViewState struct {
	x, y, w, rows int
	scroll        int
	lines         []homeLine
}

// homeLineAt is the Home line index under a screen cell, or -1.
func (m *Model) homeLineAt(x, y int) int {
	hv := m.homeView
	if x < hv.x || x >= hv.x+hv.w || y < hv.y || y >= hv.y+hv.rows {
		return -1
	}
	i := hv.scroll + (y - hv.y)
	if i < 0 || i >= len(hv.lines) {
		return -1
	}
	return i
}

func (l homeLine) clickable() bool { return l.selectable || l.owner != nil }

// homeClick opens what a Home line stands for.
func (m *Model) homeClick(x, y int) tea.Cmd {
	m.focus = layout.PaneHome
	i := m.homeLineAt(x, y)
	if i < 0 {
		return nil
	}
	l := m.homeView.lines[i]
	if !l.clickable() {
		return nil
	}
	if l.selectable {
		n := 0
		for _, x := range m.homeView.lines[:i] {
			if x.selectable {
				n++
			}
		}
		m.homeCursor = n
	}
	return m.activateHomeLine(l)
}

// activateHomeLine is Enter (or a click) on a Home line.
func (m *Model) activateHomeLine(l homeLine) tea.Cmd {
	switch {
	case l.doneToggle:
		m.doneExpanded = !m.doneExpanded
	case l.work != nil:
		return m.openWorker(*l.work)
	case l.item != nil:
		return m.openItem(*l.item)
	case l.owner != nil:
		return m.openItem(*l.owner)
	}
	return nil
}

func (m *Model) updateHover(x, y int) {
	i := m.homeLineAt(x, y)
	if i >= 0 && !m.homeView.lines[i].clickable() {
		i = -1
	}
	if i != m.hoverHome {
		m.prevHover, m.hoverHome = m.hoverHome, i
	}
}

// underline marks a hovered row; resets inside the line would end it, so it
// is re-applied after each.
func underline(s string) string {
	return "\x1b[4m" + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m\x1b[4m") + "\x1b[24m"
}

// OSC 22 pointer shapes, for terminals that support them.
const (
	pointerOn  = "\x1b]22;pointer\x1b\\"
	pointerOff = "\x1b]22;default\x1b\\"
)

// PointerShapeSupported reports whether the terminal takes OSC 22 pointer
// shapes (kitty, Ghostty, foot, WezTerm); others would ignore or print it.
func PointerShapeSupported(getenv func(string) string) bool {
	term, prog := getenv("TERM"), getenv("TERM_PROGRAM")
	return strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") || strings.HasPrefix(term, "foot") ||
		prog == "ghostty" || prog == "WezTerm" || getenv("KITTY_WINDOW_ID") != ""
}
