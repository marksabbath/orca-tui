package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/usage"
)

type option struct {
	decision    int
	label       string
	recommended bool
}

// flattenOptions numbers every reply of every decision 1..n.
func flattenOptions(item orca.Item) []option {
	var out []option
	if item.Question == nil {
		return out
	}
	for di, d := range item.Question.Decisions {
		for _, r := range d.Replies {
			out = append(out, option{decision: di, label: r.Label, recommended: r.Recommended})
		}
	}
	return out
}

// homeLine is one line of the home pane. render receives the background so
// the selected line can be highlighted.
type homeLine struct {
	selectable bool
	item       *orca.Item
	work       *orca.Work // a live worker row (opens its output)
	owner      *orca.Item // question lines under an item (clicks open it)
	doneToggle bool
	render     func(bg string, selected bool) string
}

func (m *Model) homeSelectable() []homeLine {
	var out []homeLine
	for _, l := range m.homeLines(60) {
		if l.selectable {
			out = append(out, l)
		}
	}
	return out
}

func groupItems(items []orca.Item) map[string][]orca.Item {
	g := map[string][]orca.Item{}
	for _, it := range items {
		g[it.Status] = append(g[it.Status], it)
	}
	return g
}

// homeLines builds the grouped home view of the current bot.
func (m *Model) homeLines(width int) []homeLine {
	botID := m.homeBotID()
	res, loaded := m.items[botID]
	t := m.theme
	var lines []homeLine
	text := func(fn func(bg string) string) {
		lines = append(lines, homeLine{render: func(bg string, _ bool) string { return fn(bg) }})
	}
	blank := func() { text(func(bg string) string { return "" }) }
	header := func(icon, name string, count int, color string) {
		text(func(bg string) string {
			s := m.paintOn(color, bg).Bold(true).Render(icon + " " + name)
			if count >= 0 {
				s += m.paintOn(t.Fg, bg).Bold(true).Render(fmt.Sprintf(" %d", count))
			}
			return s
		})
	}
	itemLine := func(it orca.Item, suffix string) {
		item := it
		lines = append(lines, homeLine{selectable: true, item: &item, render: func(bg string, sel bool) string {
			mark := m.spaces(1, bg)
			if sel {
				mark = m.paintOn(t.Acc, bg).Render("▎")
			}
			s := mark + m.paintOn(t.Fg, bg).Render(item.Title)
			if suffix != "" {
				s += m.paintOn(t.Dim, bg).Render(" · " + suffix)
			}
			return s
		}})
	}
	if !loaded {
		text(func(bg string) string { return m.paintOn(t.Dim, bg).Render("loading…") })
		return lines
	}
	g := groupItems(res.Items)

	if need := g[orca.StatusNeedsYou]; len(need) > 0 {
		header("⚑", "NEEDS YOU", len(need), t.Warn)
		for _, it := range need {
			itemLine(it, "")
			lines = append(lines, m.askLines(it, width)...)
		}
		blank()
	}
	if work := g[orca.StatusWorking]; len(work) > 0 {
		header("◷", "IN PROGRESS", len(work), t.Dim)
		for _, it := range work {
			itemLine(it, linkSummary(it))
		}
		blank()
	}
	if planned := g[orca.StatusPlanned]; len(planned) > 0 {
		header("○", "PLANNED", len(planned), t.Dim)
		for _, it := range planned {
			itemLine(it, "")
		}
		blank()
	}
	if waiting := g[orca.StatusWaiting]; len(waiting) > 0 {
		header("⏳", "WAITING", len(waiting), t.Dim)
		for _, it := range waiting {
			suffix := ""
			if it.Wait != nil {
				suffix = it.Wait.Text
			}
			itemLine(it, suffix)
		}
		blank()
	}
	if _, ok := m.work[botID]; ok {
		// Only live workers: finished, failed and stopped dispatches are history.
		var live []orca.Work
		for _, w := range m.work[botID] {
			if w.Live() {
				live = append(live, w)
			}
		}
		sort.SliceStable(live, func(i, j int) bool { return live[i].StartedAt > live[j].StartedAt })
		header("⚙", "WORKERS", len(live), t.Dim)
		if len(live) == 0 {
			text(func(bg string) string { return m.paintOn(t.Faint, bg).Italic(true).Render(" none running") })
		}
		now := m.opts.Now()
		for _, w := range live {
			wk := w
			lines = append(lines, homeLine{selectable: true, work: &wk, render: func(bg string, sel bool) string {
				dot, color, tail := "●", t.Ok, usage.HumanAge(now.Sub(time.UnixMilli(wk.StartedAt)))
				if wk.Idle {
					dot, color, tail = "◌", t.Dim, "idle · "+tail
				}
				mark := m.spaces(1, bg)
				if sel {
					mark = m.paintOn(t.Acc, bg).Render("▎")
				}
				return mark + m.paintOn(color, bg).Render(dot) + m.paintOn(t.Fg, bg).Render(" "+wk.Title) +
					m.paintOn(t.Dim, bg).Render(" · "+tail)
			}})
		}
		blank()
	}
	header("✦", "SUGGESTIONS", -1, t.Dim)
	text(func(bg string) string {
		return m.paintOn(t.Faint, bg).Italic(true).Render(" no read method in the runtime (phase 2)")
	})
	blank()

	done := g[orca.StatusDone]
	doneCount := len(done)
	if c, ok := res.Counts[orca.StatusDone]; ok && c > doneCount {
		doneCount = c
	}
	header("✓", "DONE", doneCount, t.Dim)
	lines = append(lines, homeLine{selectable: true, doneToggle: true, render: func(bg string, sel bool) string {
		mark := m.spaces(1, bg)
		if sel {
			mark = m.paintOn(t.Acc, bg).Render("▎")
		}
		label := "▸ expand"
		if m.doneExpanded {
			label = "▾ collapse"
		}
		return mark + m.paintOn(t.Dim, bg).Render(label)
	}})
	if m.doneExpanded {
		for i, it := range done {
			if i >= 20 {
				break
			}
			itemLine(it, "")
		}
	}
	return lines
}

func linkSummary(it orca.Item) string {
	n := 0
	for _, l := range it.Links {
		if l.Kind == "dispatch" && l.State == "working" {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "1 worker"
	default:
		return fmt.Sprintf("%d workers", n)
	}
}

// askLines renders the question box under a Needs you item: the gist, each
// decision's question and its numbered options.
func (m *Model) askLines(it orca.Item, width int) []homeLine {
	t := m.theme
	if it.Question == nil {
		return nil
	}
	var out []homeLine
	owner := it
	add := func(fn func(bg string) string) {
		out = append(out, homeLine{owner: &owner, render: func(bg string, _ bool) string {
			return m.paintOn(t.Warn, bg).Render(" "+t.Glyphs().Ask+" ") + fn(bg)
		}})
	}
	inner := max(width-3, 8)
	q := it.Question
	if q.Gist != "" {
		for _, l := range wrapText(strings.TrimSpace(q.Gist), inner) {
			line := l
			add(func(bg string) string { return m.paintOn(t.Dim, bg).Render(line) })
		}
	}
	n := 0
	for _, d := range q.Decisions {
		for _, l := range wrapText(d.Question, inner) {
			line := l
			add(func(bg string) string { return m.paintOn(t.Fg, bg).Render(line) })
		}
		// Options flow onto as few lines as fit.
		var row []string
		rowW := 0
		flush := func() {
			if len(row) == 0 {
				return
			}
			parts := row
			add(func(bg string) string { return strings.Join(parts, m.spaces(1, bg)) })
			row, rowW = nil, 0
		}
		for _, r := range d.Replies {
			n++
			num, label := fmt.Sprintf("%d", n), r.Label
			color := t.Fg
			if r.Recommended {
				color = t.Acc
				label += " ★"
			}
			w := len(num) + 1 + len([]rune(label)) + 2
			if rowW+w > inner && len(row) > 0 {
				flush()
			}
			opt := m.paint(t.Acc).Bold(true).Render("["+num) + m.paint(color).Render(" "+label) + m.paint(t.Acc).Bold(true).Render("]")
			row = append(row, opt)
			rowW += w + 1
		}
		flush()
	}
	return out
}
