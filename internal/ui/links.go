package ui

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/links"
)

// A link may wrap over several lines; each line it touches is a segment,
// so it is clickable on any of them and drawn as one hyperlink.
type (
	linkSeg  struct{ line, from, to int } // cells [from, to) of a pane line
	paneLink struct {
		url  string
		segs []linkSeg
	}
	// linkTarget is what to look for in an entry's rendered text: a URL as
	// written, or a markdown link's text.
	linkTarget struct {
		text, url string
		isURL     bool
	}
	lineLink struct {
		from, to int
		url      string
	}
)

// cellRef locates one byte of a joined string on the pane.
type cellRef struct{ line, col, w int }

type joined struct {
	s  strings.Builder
	at []cellRef
}

func (j *joined) sep(s string) {
	j.s.WriteString(s)
	for range len(s) {
		j.at = append(j.at, cellRef{line: -1})
	}
}

// addLine appends a line's content (after the gutter, trimmed).
func (j *joined) addLine(li int, l textLine) {
	runes, starts, _ := cells(l.plain)
	lo, hi := -1, -1
	for i, r := range runes {
		if starts[i] < l.gutter || r == ' ' || r == '\t' {
			continue
		}
		if lo < 0 {
			lo = i
		}
		hi = i
	}
	if lo < 0 {
		return
	}
	for i := lo; i <= hi; i++ {
		b := string(runes[i])
		j.s.WriteString(b)
		w := max(ansi.StringWidth(b), 1)
		for range len(b) {
			j.at = append(j.at, cellRef{line: li, col: starts[i], w: w})
		}
	}
}

func (j *joined) segs(a, b int) []linkSeg {
	var out []linkSeg
	for i := a; i < b && i < len(j.at); i++ {
		c := j.at[i]
		if c.line < 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].line == c.line {
			out[n-1].to = max(out[n-1].to, c.col+c.w)
			continue
		}
		out = append(out, linkSeg{line: c.line, from: c.col, to: c.col + c.w})
	}
	return out
}

// layoutLinks finds the links in a pane's lines. Chat entries look for
// their targets (taken from the message text, so a URL wrapped by the
// renderer is found whole); terminal panes (detect) look for URLs, joining
// a full-width line with the next one. Lines a link continues from get
// joinNext, so copying keeps the URL on one line.
func layoutLinks(lines []textLine, targets map[int][]linkTarget, detect bool) []paneLink {
	var out []paneLink
	fullW := 0
	if detect {
		for _, l := range lines {
			fullW = max(fullW, ansi.StringWidth(strings.TrimRight(l.plain, " ")))
		}
	}
	for i := 0; i < len(lines); {
		e := lines[i].entry
		if e < 0 {
			i++
			continue
		}
		j := i
		for j < len(lines) && lines[j].entry == e {
			j++
		}
		var tight, spaced joined // joined without / with a space between lines
		for k := i; k < j; k++ {
			if k > i {
				prevW := ansi.StringWidth(strings.TrimRight(lines[k-1].plain, " "))
				if detect && prevW < fullW {
					tight.sep("\n")
				}
				spaced.sep(" ")
			}
			tight.addLine(k, lines[k])
			spaced.addLine(k, lines[k])
		}
		if detect {
			s := tight.s.String()
			for _, m := range links.Find(s) {
				out = append(out, paneLink{url: m.URL, segs: tight.segs(m.Start, m.End)})
			}
		} else {
			ts, ss := tight.s.String(), spaced.s.String()
			tc, sc := 0, 0
			for _, t := range targets[e] {
				src, jn, cur := ss, &spaced, &sc
				if t.isURL {
					src, jn, cur = ts, &tight, &tc
				}
				idx := strings.Index(src[*cur:], t.text)
				if idx < 0 || t.text == "" {
					continue
				}
				a := *cur + idx
				*cur = a + len(t.text)
				out = append(out, paneLink{url: t.url, segs: jn.segs(a, *cur)})
			}
		}
		i = j
	}
	for _, l := range out {
		for k := 0; k+1 < len(l.segs); k++ {
			lines[l.segs[k].line].joinNext = true
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].segs[0].line < out[b].segs[0].line })
	return out
}

// linkAt is the URL under a pane position, or "".
func linkAt(ls []paneLink, p pos) string {
	for _, l := range ls {
		for _, s := range l.segs {
			if s.line == p.line && p.col >= s.from && p.col < s.to {
				return l.url
			}
		}
	}
	return ""
}

func linksByLine(ls []paneLink) map[int][]lineLink {
	out := map[int][]lineLink{}
	for _, l := range ls {
		for _, s := range l.segs {
			out[s.line] = append(out[s.line], lineLink{from: s.from, to: s.to, url: l.url})
		}
	}
	for k := range out {
		sort.Slice(out[k], func(a, b int) bool { return out[k][a].from > out[k][b].from })
	}
	return out
}

// messageTargets prepares a message for rendering: with OSC 8, markdown
// links are reduced to their text (the hyperlink carries the URL);
// without it, the renderer prints the URL as usual. Either way the link
// text and every URL are targets.
func (m *Model) messageTargets(text string, markdown bool) (string, []linkTarget) {
	var ts []linkTarget
	for _, l := range links.Markdown(text) {
		ts = append(ts, linkTarget{text: stripInlineMarks(l.Text), url: l.URL})
	}
	if markdown && m.opts.Hyperlinks {
		text, _ = links.InlineMarkdownLinks(text)
	}
	for _, u := range links.Find(text) {
		ts = append(ts, linkTarget{text: u.URL, url: u.URL, isURL: true})
	}
	return text, ts
}

func stripInlineMarks(s string) string {
	return strings.NewReplacer("**", "", "__", "", "*", "", "_", "", "`", "").Replace(s)
}

// styleLink underlines cells [from, to) in the accent color and, when the
// terminal supports it, wraps them in an OSC 8 hyperlink.
func (m *Model) styleLink(styled string, from, to int, u string) string {
	plain := ansi.Strip(styled)
	w := ansi.StringWidth(plain)
	if from >= w {
		return styled
	}
	to = min(to, w)
	left := ansi.Truncate(styled, from, "")
	mid := m.paint(m.theme.Acc).Underline(true).Render(ansi.Cut(plain, from, to))
	if m.opts.Hyperlinks {
		mid = links.OSC8(u, mid)
	}
	right := ""
	if to < w {
		right = ansi.TruncateLeft(styled, to, "")
	}
	return left + mid + right
}

// --- opening -------------------------------------------------------------------

type openedMsg struct {
	url string
	err error
}

func (m *Model) openLink(u string) tea.Cmd {
	if !links.Allowed(u) {
		m.setStatus("only http, https and mailto links open", true)
		return nil
	}
	o := m.opts.Opener
	if o == nil {
		m.setStatus("no link opener", true)
		return nil
	}
	m.setStatus("opening "+links.Label(u), false)
	return func() tea.Msg { return openedMsg{url: u, err: o.Open(u)} }
}

// --- link picker (ctrl+b u, u) -------------------------------------------------

type linkPickerState struct {
	open  bool
	urls  []string
	index int
}

// visibleLinks lists the focused pane's on-screen links, newest (lowest)
// first, each URL once.
func (m *Model) visibleLinks() []string {
	leaf := m.tree.Focused()
	if !hasText(leaf.Content.Kind) {
		return nil
	}
	pv := m.panes[leaf.ID]
	if pv == nil {
		m.View()
		pv = m.panes[leaf.ID]
	}
	if pv == nil {
		return nil
	}
	first, last := max(pv.top, 0), pv.top+pv.rows-1
	type cand struct {
		url       string
		line, col int
	}
	var cs []cand
	for _, l := range pv.links {
		c := cand{url: l.url, line: -1}
		for _, s := range l.segs {
			if s.line >= first && s.line <= last && s.line >= c.line {
				c.line, c.col = s.line, s.from
			}
		}
		if c.line >= 0 {
			cs = append(cs, c)
		}
	}
	// Newest first: lowest line, then rightmost on that line.
	sort.SliceStable(cs, func(a, b int) bool {
		if cs[a].line != cs[b].line {
			return cs[a].line > cs[b].line
		}
		return cs[a].col > cs[b].col
	})
	seen := map[string]bool{}
	var out []string
	for _, c := range cs {
		if !seen[c.url] {
			seen[c.url] = true
			out = append(out, c.url)
		}
	}
	return out
}

func (m *Model) openLinkPicker() {
	urls := m.visibleLinks()
	if len(urls) == 0 {
		m.setStatus("no links in this pane", false)
		return
	}
	m.linkPicker = linkPickerState{open: true, urls: urls}
}

func (m *Model) keyLinkPicker(key string) tea.Cmd {
	lp := &m.linkPicker
	switch key {
	case "esc", "q", "u":
		lp.open = false
	case "j", "down", "tab":
		lp.index = (lp.index + 1) % len(lp.urls)
	case "k", "up", "shift+tab":
		lp.index = (lp.index - 1 + len(lp.urls)) % len(lp.urls)
	case "enter":
		lp.open = false
		return m.openLink(lp.urls[lp.index])
	case "y":
		lp.open = false
		return m.copyText(lp.urls[lp.index])
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if n := int(key[0] - '1'); n < len(lp.urls) {
			lp.open = false
			return m.openLink(lp.urls[n])
		}
	}
	return nil
}

func (m *Model) linkPickerBody() []string {
	t := m.theme
	var body []string
	for i, u := range m.linkPicker.urls {
		marker, color := "  ", t.Fg
		if i == m.linkPicker.index {
			marker, color = "▸ ", t.Acc
		}
		num := " "
		if i < 9 {
			num = string(rune('1' + i))
		}
		body = append(body, m.paint(t.Acc).Render(marker)+m.paint(t.Acc2).Render(num)+" "+m.paint(color).Render(u))
	}
	return append(body, "", m.paint(t.Dim).Render("1-9 or Enter open · y copy · j/k move · Esc close"))
}
