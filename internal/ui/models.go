package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/split"
)

// Model selector (ctrl+b m, or m on a focused chat). The catalog is the
// agent's model listing (agentSession.modelCatalog, cached per agent); the
// change goes through `orca bot set`, after a y/n confirm. The runtime has
// a per-chat agentSession.setOption, but it is an internal mutation (it
// needs the session's runtime fence and a payload fingerprint) with no CLI
// command, so the choice here applies to the whole bot: every chat using
// its defaults switches on its next turn.

type modelStage int

const (
	stageModel modelStage = iota
	stageEffort
)

type modelPickerState struct {
	open   bool
	botID  string
	agent  string
	stage  modelStage
	index  int // model row
	effort int // effort row: 0 keeps the current effort
	err    string
}

type modelsMsg struct {
	agent  string
	models []orca.ModelInfo
	err    error
}

type botSetMsg struct {
	botID, model, effort string
	bot                  orca.Bot
	err                  error
}

// catalogTimeout: a cold listing probes the provider and takes a while.
const catalogTimeout = 45 * time.Second

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) spinner() string {
	return spinnerFrames[int(m.opts.Now().UnixMilli()/100)%len(spinnerFrames)]
}

// chatFocused: the center has focus and its focused leaf is a chat.
func (m *Model) chatFocused() bool {
	return m.focus == layout.PaneCenter && m.tree.Focused().Content.Kind == split.KindChat
}

// openModelPicker opens the selector for the focused chat's bot (else the
// bot Home shows).
func (m *Model) openModelPicker() tea.Cmd {
	b := m.bot(m.homeBotID())
	if b == nil {
		m.setStatus("no bot to change the model of", true)
		return nil
	}
	agent := b.ChatAgentID()
	if agent == "" {
		m.setStatus(b.Name+": no agent, so no models to pick from", true)
		return nil
	}
	m.modelPicker = modelPickerState{open: true, botID: b.ID, agent: agent}
	if list, ok := m.models[agent]; ok {
		m.selectCurrentModel(*b, list)
		return nil
	}
	return m.fetchModels(agent)
}

func (m *Model) fetchModels(agent string) tea.Cmd {
	r := m.opts.Reader
	return m.guard("models:"+agent, func() tea.Msg {
		c, cancel := context.WithTimeout(context.Background(), catalogTimeout)
		defer cancel()
		ms, err := r.AgentModels(c, agent)
		return modelsMsg{agent: agent, models: ms, err: err}
	})
}

func (m *Model) onModels(msg modelsMsg) {
	delete(m.inflight, "models:"+msg.agent)
	p := &m.modelPicker
	if msg.err != nil {
		if p.open && p.agent == msg.agent {
			p.err = shortErr(msg.err)
		}
		m.setStatus("models: "+shortErr(msg.err), true)
		return
	}
	m.models[msg.agent] = msg.models
	if b := m.bot(p.botID); p.open && p.agent == msg.agent && b != nil {
		m.selectCurrentModel(*b, msg.models)
	}
}

// isCurrentModel: the bot's launch model, or the agent default when unset.
func isCurrentModel(b orca.Bot, mi orca.ModelInfo) bool {
	if b.Launch.Model == "" {
		return mi.IsDefault
	}
	return b.Launch.Model == mi.ID
}

func (m *Model) selectCurrentModel(b orca.Bot, list []orca.ModelInfo) {
	for i, mi := range list {
		if isCurrentModel(b, mi) {
			m.modelPicker.index = i
			return
		}
	}
}

func (m *Model) pickerModels() []orca.ModelInfo { return m.models[m.modelPicker.agent] }

func (m *Model) keyModelPicker(key string) tea.Cmd {
	p := &m.modelPicker
	list := m.pickerModels()
	rows := len(list)
	if p.stage == stageEffort && p.index < len(list) {
		rows = len(list[p.index].Efforts) + 1
	}
	move := func(d int) {
		if rows == 0 {
			return
		}
		if p.stage == stageEffort {
			p.effort = (p.effort + d + rows) % rows
		} else {
			p.index = (p.index + d + rows) % rows
		}
	}
	switch key {
	case "down", "j", "ctrl+n", "tab":
		move(1)
	case "up", "k", "ctrl+p", "shift+tab":
		move(-1)
	case "esc", "q":
		if p.stage == stageEffort {
			p.stage = stageModel
		} else {
			p.open = false
		}
	case "enter":
		if p.index >= len(list) {
			return nil
		}
		mi := list[p.index]
		if p.stage == stageModel && len(mi.Efforts) > 0 {
			p.stage, p.effort = stageEffort, 0
			if b := m.bot(p.botID); b != nil {
				for i, e := range mi.Efforts {
					if e.Value == b.Launch.Options.Effort {
						p.effort = i + 1
					}
				}
			}
			return nil
		}
		effort := ""
		if p.stage == stageEffort && p.effort > 0 {
			effort = mi.Efforts[p.effort-1].Value
		}
		m.confirmModel(mi, effort)
	}
	return nil
}

func (m *Model) confirmModel(mi orca.ModelInfo, effort string) {
	b := m.bot(m.modelPicker.botID)
	if b == nil {
		return
	}
	m.modelPicker.open = false
	what := mi.ID
	if mi.Label != "" {
		what = mi.Label + " (" + mi.ID + ")"
	}
	if effort != "" {
		what += ", effort " + effort
	}
	botID, name, model := b.ID, b.Name, mi.ID
	w := m.opts.Writer
	m.confirm = &confirmState{
		text: fmt.Sprintf("Set %s to %s? This applies to the whole bot: its chats switch on their next turn.", name, what),
		yes:  "apply",
		action: func() tea.Msg {
			c, cancel := writeCtx()
			defer cancel()
			nb, err := w.BotSet(c, name, model, effort)
			return botSetMsg{botID: botID, model: model, effort: effort, bot: nb, err: err}
		},
	}
}

func (m *Model) onBotSet(msg botSetMsg) tea.Cmd {
	b := m.bot(msg.botID)
	if msg.err != nil {
		m.setStatus("model: "+shortErr(msg.err), true)
		return nil
	}
	if b == nil {
		return nil
	}
	launch := msg.bot.Launch
	if launch.Model == "" {
		launch.Model = msg.model
	}
	if launch.Options.Effort == "" {
		launch.Options.Effort = msg.effort
	}
	b.Launch = launch
	m.setStatus(fmt.Sprintf("%s → %s · applies on next turn", b.Name, launchLabel(launch)), false)
	return m.fetchBots()
}

// launchLabel is "model (effort)", "model", or "" for the agent default.
func launchLabel(l orca.BotLaunch) string {
	if l.Model == "" {
		return ""
	}
	if l.Options.Effort != "" {
		return l.Model + " (" + l.Options.Effort + ")"
	}
	return l.Model
}

func (m *Model) modelPickerBody() []string {
	t := m.theme
	p := m.modelPicker
	b := m.bot(p.botID)
	if b == nil {
		return nil
	}
	now := launchLabel(b.Launch)
	if now == "" {
		now = "agent default"
		if b.Launch.Options.Effort != "" {
			now += " (" + b.Launch.Options.Effort + ")"
		}
	}
	body := []string{
		m.paint(t.Fg).Bold(true).Render(b.Name) + m.paint(t.Dim).Render(" · "+p.agent+" · now: "+now),
		m.paint(t.Dim).Render("applies to the whole bot, from each chat's next turn"),
		"",
	}
	list, loaded := m.models[p.agent]
	switch {
	case p.err != "":
		body = append(body, m.paint(t.Bad).Render(p.err))
	case !loaded:
		body = append(body, m.paint(t.Acc).Render(m.spinner())+m.paint(t.Dim).Render(" loading "+p.agent+" models…"))
	case p.stage == stageEffort && p.index < len(list):
		mi := list[p.index]
		body = append(body, m.paint(t.Acc2).Render("effort for "+mi.Label))
		keep := "keep current"
		if e := b.Launch.Options.Effort; e != "" {
			keep += " (" + e + ")"
		} else if mi.DefaultEffort != "" {
			keep += " (model default: " + mi.DefaultEffort + ")"
		}
		rows := []string{keep}
		for _, e := range mi.Efforts {
			rows = append(rows, e.Label)
		}
		for i, r := range rows {
			marker, color := "  ", t.Fg
			if i == p.effort {
				marker, color = "▸ ", t.Acc
			}
			body = append(body, m.paint(t.Acc).Render(marker)+m.paint(color).Render(r))
		}
	default:
		maxRows := max(m.height-10, 3)
		start := 0
		if p.index >= maxRows {
			start = p.index - maxRows + 1
		}
		for i := start; i < len(list) && i < start+maxRows; i++ {
			mi := list[i]
			marker, color := "  ", t.Fg
			if i == p.index {
				marker, color = "▸ ", t.Acc
			}
			cur := "  "
			if isCurrentModel(*b, mi) {
				cur = m.paint(t.Ok).Render("● ")
			}
			extra := " " + mi.ID
			if mi.IsDefault {
				extra += " · default"
			}
			body = append(body, m.paint(t.Acc).Render(marker)+cur+m.fit(m.paint(color).Render(mi.Label), 14, t.Bg)+m.paint(t.Dim).Render(extra))
		}
	}
	hint := "↑/↓ move · Enter pick · Esc cancel"
	if p.stage == stageEffort {
		hint = "↑/↓ move · Enter pick · Esc back"
	}
	return append(body, "", m.paint(t.Dim).Render(strings.TrimSpace(hint)))
}
