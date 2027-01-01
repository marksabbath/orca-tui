package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
	"github.com/marksabbath/orca-tui/internal/theme"
)

// resizeStep is how many cells one keyboard resize moves.
const resizeStep = 2

func (m *Model) handleKey(k tea.KeyMsg) tea.Cmd {
	key := k.String()
	overlay := m.confirm != nil || m.themePicker.open || m.modelPicker.open || m.picker.open ||
		m.linkPicker.open || m.help || m.copyMode.on
	// A focused local terminal gets every key; ctrl+b stays the prefix.
	if lt := m.focusedLocal(); lt != nil && !overlay && !m.prefix {
		if key == "ctrl+b" {
			m.prefix = true
			return nil
		}
		m.keyLocal(lt, k)
		return nil
	}
	if key == "ctrl+c" && !(m.mode == modeInsert && m.focusedTerminal() != "") {
		return m.quit()
	}
	if key == "esc" && m.paste != nil && !overlay {
		m.cancelPaste()
		return nil
	}
	switch {
	case m.confirm != nil:
		return m.keyConfirm(key)
	case m.themePicker.open:
		return m.keyThemePicker(k)
	case m.modelPicker.open:
		return m.keyModelPicker(key)
	case m.picker.open:
		return m.keyPicker(k)
	case m.linkPicker.open:
		return m.keyLinkPicker(key)
	case m.help:
		if key == "esc" || key == "?" || key == "q" || key == "enter" {
			m.help = false
		}
		return nil
	case m.copyMode.on:
		return m.keyCopy(key)
	case m.mode == modeInsert:
		return m.keyInsert(k)
	case m.prefix:
		m.prefix = false
		return m.keyPrefix(key)
	}
	return m.keyNormal(key)
}

func (m *Model) keyConfirm(key string) tea.Cmd {
	lines, fit := m.confirmLayout()
	last := max(len(lines)-fit, 0)
	switch key {
	case "j", "down":
		m.confirm.scroll = min(m.confirm.scroll+1, last)
	case "k", "up":
		m.confirm.scroll = max(m.confirm.scroll-1, 0)
	case "ctrl+d", "pgdown", " ":
		m.confirm.scroll = min(m.confirm.scroll+fit, last)
	case "ctrl+u", "pgup":
		m.confirm.scroll = max(m.confirm.scroll-fit, 0)
	case "G", "end":
		m.confirm.scroll = last
	case "y", "Y", "enter":
		if m.confirm.scroll < last {
			// What is sent has to be read first: it may hide a tail.
			m.setStatus("read it all first: j / ↓ scroll to the end", false)
			return nil
		}
		c, apply := m.confirm.action, m.confirm.apply
		m.confirm = nil
		if apply != nil {
			return apply()
		}
		return c
	case "n", "N", "esc", "q":
		m.confirm = nil
		m.setStatus("cancelled", false)
	}
	return nil
}

func (m *Model) keyThemePicker(k tea.KeyMsg) tea.Cmd {
	list := m.pickerThemes()
	move := func(d int) {
		if len(list) == 0 {
			return
		}
		m.themePicker.index = (m.themePicker.index + d + len(list)) % len(list)
		m.applyTheme(list[m.themePicker.index])
	}
	switch k.String() {
	case "down", "ctrl+n", "tab":
		move(1)
	case "up", "ctrl+p", "shift+tab":
		move(-1)
	case "enter":
		if len(list) == 0 {
			return nil
		}
		m.themePicker.open = false
		m.saveTheme()
	case "esc":
		m.themePicker.open = false
		m.applyTheme(m.themePicker.original)
	case "backspace":
		if f := []rune(m.themePicker.filter); len(f) > 0 {
			m.setThemeFilter(string(f[:len(f)-1]))
		}
	case "ctrl+u":
		m.setThemeFilter("")
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			m.setThemeFilter(m.themePicker.filter + filterText(string(k.Runes)))
		}
	}
	return nil
}

// setThemeFilter narrows the picker and previews the first match (or keeps
// the current theme selected when it still matches).
func (m *Model) setThemeFilter(f string) {
	m.themePicker.filter = f
	m.themePicker.index, m.themePicker.top = 0, 0
	list := m.pickerThemes()
	if len(list) == 0 {
		return
	}
	if f == "" {
		for i, t := range list {
			if t.Name == m.theme.Name {
				m.themePicker.index = i
				return
			}
		}
	}
	m.applyTheme(list[0])
}

// pickerThemes is the theme list filtered by the picker's filter (label or
// id, case-insensitive), in group order.
func (m *Model) pickerThemes() []theme.Theme {
	f := strings.ToLower(strings.TrimSpace(m.themePicker.filter))
	var out []theme.Theme
	for _, t := range m.themes() {
		if f == "" || strings.Contains(strings.ToLower(t.Label()), f) || strings.Contains(t.Name, f) {
			out = append(out, t)
		}
	}
	return out
}

func (m *Model) openThemePicker() {
	m.themePicker = themePickerState{open: true, original: m.theme}
	for i, t := range m.themes() {
		if t.Name == m.theme.Name {
			m.themePicker.index = i
		}
	}
}

func (m *Model) keyPicker(k tea.KeyMsg) tea.Cmd {
	entries := m.pickerEntries()
	switch k.String() {
	case "esc":
		m.picker.open = false
		return nil
	case "down", "ctrl+n", "tab":
		if len(entries) > 0 {
			m.picker.index = (m.picker.index + 1) % len(entries)
		}
		return nil
	case "up", "ctrl+p", "shift+tab":
		if len(entries) > 0 {
			m.picker.index = (m.picker.index - 1 + len(entries)) % len(entries)
		}
		return nil
	case "enter":
		m.picker.open = false
		if m.picker.index < len(entries) {
			return m.open(entries[m.picker.index].content)
		}
		return nil
	case "backspace":
		if r := []rune(m.picker.filter); len(r) > 0 {
			m.picker.filter = string(r[:len(r)-1])
			m.picker.index = 0
		}
		return nil
	}
	if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
		m.picker.filter += filterText(string(k.Runes))
		if k.Type == tea.KeySpace {
			m.picker.filter += " "
		}
		m.picker.index = 0
	}
	return nil
}

// filterText is typed or pasted text for a one-line filter: control
// characters and escapes removed (a paste can carry anything), line breaks
// and tabs turned into spaces.
func filterText(s string) string {
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(cleanPaste(s))
}

func (m *Model) keyInsert(k tea.KeyMsg) tea.Cmd {
	if h := m.focusedTerminal(); h != "" {
		return m.keyTerminalInsert(h, k)
	}
	if k.Paste {
		m.input += cleanPaste(string(k.Runes))
		return nil
	}
	switch k.String() {
	case "esc":
		m.mode = modeNormal
		return nil
	case "enter":
		text := strings.TrimSpace(m.input)
		id := m.focusedChatID()
		if text == "" || id == "" {
			return nil
		}
		m.input = ""
		if cmd, ok := m.chatCommand(id, text); ok {
			return cmd
		}
		m.setStatus("sending…", false)
		return m.sendMessage(id, text)
	case "backspace":
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
		return nil
	case "ctrl+u":
		m.input = ""
		return nil
	}
	switch k.Type {
	case tea.KeyRunes:
		m.input += string(k.Runes)
	case tea.KeySpace:
		m.input += " "
	}
	return nil
}

// keyPrefix handles the key after ctrl+b (tmux-style).
func (m *Model) keyPrefix(key string) tea.Cmd {
	switch key {
	case ">", "<":
		d := resizeStep
		if key == "<" {
			d = -d
		}
		m.growFocused(d)
	case "=":
		m.cols = layout.Reset()
		m.saveState()
		m.setStatus("layout reset", false)
	case "\"":
		return m.splitFocused(split.Stacked)
	case "%":
		return m.splitFocused(split.SideBySide)
	case "m":
		return m.openModelPicker()
	case "left", "h":
		m.moveFocusDir(split.Left)
	case "right", "l":
		m.moveFocusDir(split.Right)
	case "up", "k":
		m.moveFocusDir(split.Up)
	case "down", "j":
		m.moveFocusDir(split.Down)
	case "H":
		m.tree.Resize(split.Left, resizeStep, m.centerRect())
	case "L":
		m.tree.Resize(split.Right, resizeStep, m.centerRect())
	case "K":
		m.tree.Resize(split.Up, 1, m.centerRect())
	case "J":
		m.tree.Resize(split.Down, 1, m.centerRect())
	case "c":
		return m.createTerminal()
	case "[":
		m.enterCopyMode()
	case "u":
		m.openLinkPicker()
	case "]":
		return m.pasteClipboard()
	case "x":
		return m.closeLeaf()
	case "o":
		m.focus = layout.PaneCenter
		return m.openPicker()
	case "z":
		m.toggleZoom()
	case "?":
		m.help = true
	case "t":
		m.openThemePicker()
	case "ctrl+b":
		// prefix prefix: a literal ctrl+b for a local terminal, as in tmux.
		if lt := m.focusedLocal(); lt != nil {
			m.keyLocal(lt, tea.KeyMsg{Type: tea.KeyCtrlB})
		}
	}
	return nil
}

func (m *Model) splitFocused(d split.Dir) tea.Cmd {
	if m.focus != layout.PaneCenter {
		m.focus = layout.PaneCenter
	}
	m.tree.Split(d)
	return m.openPicker()
}

func (m *Model) growFocused(delta int) {
	m.cols = layout.Grow(m.cols, m.width, m.flags, m.focus, delta)
	m.saveState()
}

// moveFocusDir moves between splits; past the center's edge it moves to
// the sidebar or home column.
func (m *Model) moveFocusDir(d split.Direction) {
	switch m.focus {
	case layout.PaneCenter:
		if m.tree.MoveFocus(d, m.centerRect()) {
			return
		}
		if d == split.Left && m.sidebarVisible() && !m.flags.Zoom {
			m.focus = layout.PaneSidebar
		}
		if d == split.Right && m.homeVisible() && !m.flags.Zoom {
			m.focus = layout.PaneHome
		}
	case layout.PaneSidebar:
		if d == split.Right {
			m.focus = layout.PaneCenter
		}
	case layout.PaneHome:
		if d == split.Left {
			m.focus = layout.PaneCenter
		}
	}
}

func (m *Model) toggleZoom() {
	m.flags.Zoom = !m.flags.Zoom
	m.focus = layout.PaneCenter
}

// cycleFocus moves focus by delta over every visible pane in order:
// sidebar, each center split (tree order: left/top first), home; wrapping.
func (m *Model) cycleFocus(delta int) {
	type slot struct {
		pane layout.Pane
		leaf int
	}
	var slots []slot
	if m.sidebarVisible() && !m.flags.Zoom {
		slots = append(slots, slot{pane: layout.PaneSidebar})
	}
	for _, l := range m.tree.Leaves() {
		slots = append(slots, slot{pane: layout.PaneCenter, leaf: l.ID})
	}
	if m.homeVisible() && !m.flags.Zoom {
		slots = append(slots, slot{pane: layout.PaneHome})
	}
	idx := 0
	for i, s := range slots {
		if s.pane == m.focus && (s.pane != layout.PaneCenter || s.leaf == m.tree.Focused().ID) {
			idx = i
		}
	}
	next := slots[(idx+delta+len(slots))%len(slots)]
	m.focus = next.pane
	if next.pane == layout.PaneCenter {
		m.tree.FocusID(next.leaf)
	}
}

func (m *Model) keyNormal(key string) tea.Cmd {
	switch key {
	case "ctrl+b":
		m.prefix = true
		return nil
	case "q":
		return m.quit()
	case "m":
		if m.chatFocused() {
			return m.openModelPicker()
		}
	case "tab":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "l", "right":
		m.moveFocusDir(split.Right)
	case "h", "left":
		m.moveFocusDir(split.Left)
	case "alt+right":
		m.growFocused(resizeStep)
	case "alt+left":
		m.growFocused(-resizeStep)
	case "down", "up":
		// Arrows move between stacked splits; with no split that way (and
		// in the side columns) they move in the list or scroll, like j / k.
		d, delta := split.Down, 1
		if key == "up" {
			d, delta = split.Up, -1
		}
		if m.focus == layout.PaneCenter && m.tree.MoveFocus(d, m.centerRect()) {
			return nil
		}
		return m.moveCursor(delta)
	case "j":
		return m.moveCursor(1)
	case "k":
		return m.moveCursor(-1)
	case "g", "home":
		return m.moveCursor(-1 << 20)
	case "G", "end":
		return m.moveCursor(1 << 20)
	case "ctrl+d", "pgdown":
		return m.moveCursor(10)
	case "ctrl+u", "pgup":
		return m.moveCursor(-10)
	case "enter":
		return m.activate()
	case " ":
		if m.focus == layout.PaneSidebar {
			m.toggleGroup()
		} else if m.focus == layout.PaneHome {
			return m.activate()
		}
	case "-":
		// The bot under the cursor, read before folding changes the rows.
		bot := m.currentSidebarBot()
		for _, b := range m.bots {
			m.collapsed[b.ID] = true
		}
		m.moveCursorToHead(bot)
		m.saveState()
	case "+", "=":
		cur := m.currentSidebarRow()
		m.collapsed = map[string]bool{}
		m.reselectRow(cur)
		m.saveState()
	case "z":
		m.toggleZoom()
	case "c":
		cur := m.currentSidebarRow()
		m.allChats = !m.allChats
		if m.allChats {
			m.setStatus("sidebar: every bot and chat, including ones the Orca GUI hides", false)
		} else {
			m.setStatus("sidebar: what the Orca GUI lists", false)
		}
		m.reselectRow(cur)
		m.clampSidebarCursor()
	case "b":
		m.flags.SidebarCollapsed = !m.flags.SidebarCollapsed
		m.saveState()
	case "?":
		m.help = true
	case "t":
		m.openThemePicker()
	case "o":
		return m.openPicker()
	case "i", "a":
		return m.enterInsert()
	case "v":
		m.enterCopyMode()
	case "d":
		m.toggleVisibleMails()
	case "u":
		m.openLinkPicker()
	case "r":
		m.jumpToNeedsYou()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if m.card != nil && m.focus != layout.PaneHome {
			if m.card.item.Question == nil {
				return nil
			}
			return m.askAnswerItem(m.card.item, int(key[0]-'1'))
		}
		return m.askAnswer(int(key[0] - '1'))
	case "esc":
		if m.card != nil {
			m.card = nil
			return nil
		}
		m.status = ""
		m.sel = nil
	}
	return nil
}

func (m *Model) enterInsert() tea.Cmd {
	c := m.tree.Focused().Content
	switch c.Kind {
	case split.KindChat:
		m.focus = layout.PaneCenter
		m.mode = modeInsert
	case split.KindTerminal:
		m.focus = layout.PaneCenter
		m.mode = modeInsert
	case split.KindLocal:
		m.focus = layout.PaneCenter
	case split.KindWorker:
		m.setStatus("worker output is read-only", false)
	default:
		m.setStatus("choose a chat first (ctrl+b o)", false)
	}
	return nil
}

func (m *Model) currentSidebarRow() *sidebarRow {
	rows := m.sidebarRows()
	if m.sideCursor < len(rows) {
		r := rows[m.sideCursor]
		return &r
	}
	return nil
}

func (m *Model) currentSidebarBot() string {
	if r := m.currentSidebarRow(); r != nil {
		return r.botID
	}
	return ""
}

func (m *Model) reselectRow(r *sidebarRow) {
	if r == nil {
		return
	}
	for i, x := range m.sidebarRows() {
		if x.botID == r.botID && x.chatID == r.chatID && x.head == r.head {
			m.sideCursor = i
			return
		}
	}
}

func (m *Model) toggleGroup() {
	r := m.currentSidebarRow()
	if r == nil {
		return
	}
	m.collapsed[r.botID] = !m.collapsed[r.botID]
	if m.collapsed[r.botID] {
		m.moveCursorToHead(r.botID)
	}
	m.saveState()
}

func (m *Model) moveCursor(delta int) tea.Cmd {
	switch m.focus {
	case layout.PaneSidebar:
		n := len(m.sidebarRows())
		m.sideCursor = max(0, min(n-1, m.sideCursor+delta))
		if m.tree.Focused().Content.Kind != split.KindChat {
			// Home follows the sidebar when no chat is focused.
			id := m.homeBotID()
			return tea.Batch(m.fetchItems(id), m.fetchWork(id))
		}
	case layout.PaneHome:
		n := len(m.homeSelectable())
		m.homeCursor = max(0, min(n-1, m.homeCursor+delta))
	case layout.PaneCenter:
		id := m.tree.Focused().ID
		// k scrolls up (older), j scrolls down (newer).
		m.scroll[id] = max(0, m.scroll[id]-delta*3)
	}
	return nil
}

// activate is Enter: open a chat from the sidebar, or act on a home line.
func (m *Model) activate() tea.Cmd {
	switch m.focus {
	case layout.PaneSidebar:
		r := m.currentSidebarRow()
		if r == nil {
			return nil
		}
		if r.more {
			m.showAllChats[r.botID] = true
			return nil
		}
		chatID := r.chatID
		if r.head {
			chatID = m.homeChatID(r.botID)
		}
		if chatID == "" {
			return nil
		}
		return m.open(m.chatContent(r.botID, chatID))
	case layout.PaneHome:
		sel := m.homeSelectable()
		if m.homeCursor >= len(sel) {
			return nil
		}
		return m.activateHomeLine(sel[m.homeCursor])
	case layout.PaneCenter:
		if m.tree.Focused().Content.Kind == split.KindEmpty {
			return m.openPicker()
		}
	}
	return nil
}

func (m *Model) homeChatID(botID string) string {
	for _, c := range m.chats[botID] {
		if c.Home {
			return c.ID
		}
	}
	if b := m.bot(botID); b != nil {
		return b.ChatSessionID
	}
	return ""
}

func (m *Model) jumpToNeedsYou() {
	for i, e := range m.homeSelectable() {
		if e.item != nil && e.item.Question != nil {
			m.focus = layout.PaneHome
			m.homeCursor = i
			return
		}
	}
	m.setStatus("nothing needs you here", false)
}

// askAnswer asks to confirm option n (0-based, across decisions) of the
// selected Needs you item. Writing only happens after `y`.
func (m *Model) askAnswer(n int) tea.Cmd {
	if m.focus != layout.PaneHome {
		return nil
	}
	sel := m.homeSelectable()
	if m.homeCursor >= len(sel) || sel[m.homeCursor].item == nil || sel[m.homeCursor].item.Question == nil {
		m.setStatus("select a Needs you item first", false)
		return nil
	}
	return m.askAnswerItem(*sel[m.homeCursor].item, n)
}

// askAnswerItem asks to confirm option n (0-based, across decisions) of an
// item; the answer is only sent after `y`.
func (m *Model) askAnswerItem(item orca.Item, n int) tea.Cmd {
	opts := flattenOptions(item)
	if n >= len(opts) {
		m.setStatus(fmt.Sprintf("item #%d has %d options", item.Number, len(opts)), false)
		return nil
	}
	o := opts[n]
	m.confirm = &confirmState{
		text:   fmt.Sprintf("Answer #%d with “%s”? It is sent to the item's chat.", item.Number, o.label),
		action: m.answerItem(item, o.decision, o.label),
	}
	return nil
}
