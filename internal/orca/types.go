package orca

import "strings"

// Status is the subset of `status.get` the TUI uses as a health check.
type Status struct {
	RuntimeID       string `json:"runtimeId"`
	GraphStatus     string `json:"graphStatus"`
	ProtocolVersion int    `json:"runtimeProtocolVersion"`
}

// Bot is one entry of `bots.list`.
type Bot struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Avatar        string `json:"avatar"`
	Agent         string `json:"agent"`
	Paused        bool   `json:"paused"`
	ChatSessionID string `json:"chatSessionId"`
	SidebarOrder  int    `json:"sidebarOrder"`
	CreatedAt     int64  `json:"createdAt"`
	// FolderWorkspaceID is the bot's own folder workspace, without the
	// `folder:` prefix the CLI's --worktree selector needs.
	FolderWorkspaceID string    `json:"folderWorkspaceId"`
	Launch            BotLaunch `json:"launch"`
	// ChatAgent, when set, is the agent the bot's chats run instead of Agent.
	ChatAgent string `json:"chatAgent"`
}

// WorkspaceSelector is the CLI --worktree selector for the bot's own
// workspace, or "" when the bot has none.
func (b Bot) WorkspaceSelector() string {
	if b.FolderWorkspaceID == "" {
		return ""
	}
	return "folder:" + b.FolderWorkspaceID
}

// BotWait is a timed wait the runtime tracks for a bot.
type BotWait struct {
	Label string `json:"label"`
	By    int64  `json:"by"`
}

// BotsResult is the `bots.list` reply.
type BotsResult struct {
	Bots     []Bot                `json:"bots"`
	NeedsYou map[string]int       `json:"needsYou"`
	Waits    map[string][]BotWait `json:"waits"`
	// SidebarView is the GUI's Bot options: sort and which bots to hide.
	SidebarView BotSidebarView `json:"botSidebarView"`
}

// Chat is one open chat of a bot (`bots.chats`). ID is the agent session id.
type Chat struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Home           bool   `json:"home"`
	Closed         bool   `json:"closed"`
	LastActivityAt int64  `json:"lastActivityAt"`
	LastAsked      string `json:"lastAsked"`
	LastSaid       string `json:"lastSaid"`
}

// Entry kinds and roles in an `agent.read` conversation.
const (
	EntryMessage = "message"
	EntryTool    = "tool"
)

// Entry is a message or a tool call in a conversation.
type Entry struct {
	Kind  string `json:"kind"`
	Role  string `json:"role,omitempty"`
	Text  string `json:"text,omitempty"`
	Name  string `json:"name,omitempty"`
	State string `json:"state,omitempty"`
}

// Conversation is the `agent.read` reply.
type Conversation struct {
	OrcaSessionID string  `json:"orcaSessionId"`
	Kind          string  `json:"kind"`
	Agent         string  `json:"agent"`
	State         string  `json:"state"`
	Entries       []Entry `json:"entries"`
	Limited       bool    `json:"limited"`
}

// AgentSummary is one entry of `agent.list`.
type AgentSummary struct {
	OrcaSessionID string `json:"orcaSessionId"`
	Kind          string `json:"kind"`
	Agent         string `json:"agent"`
	State         string `json:"state"`
	Workspace     string `json:"workspace"`
	Title         string `json:"title"`
	UpdatedAt     int64  `json:"updatedAt"`
}

// Item statuses as stored by the runtime.
const (
	StatusPlanned  = "planned"
	StatusWorking  = "working"
	StatusWaiting  = "waiting"
	StatusNeedsYou = "needs_you"
	StatusDone     = "done"
	StatusCanceled = "canceled"
)

// NormalizeStatus maps CLI spellings (`in_progress`, `needs-you`) onto the
// runtime's stored names.
func NormalizeStatus(s string) string {
	switch strings.ReplaceAll(s, "-", "_") {
	case "in_progress", StatusWorking:
		return StatusWorking
	case StatusNeedsYou:
		return StatusNeedsYou
	default:
		return strings.ReplaceAll(s, "-", "_")
	}
}

// Reply is one quick-reply option of a Needs you decision.
type Reply struct {
	Label       string `json:"label"`
	Recommended bool   `json:"recommended"`
}

// Decision is one question with its options.
type Decision struct {
	Question string  `json:"question"`
	Replies  []Reply `json:"replies"`
}

// Question is the Needs you payload of an item.
type Question struct {
	EventID   string     `json:"eventId"`
	Text      string     `json:"text"`
	Gist      string     `json:"gist"`
	Decisions []Decision `json:"decisions"`
}

// ItemWait explains why an item is waiting.
type ItemWait struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// ItemLink is work, a PR or a URL linked to an item. Ref is the dispatch
// id, the URL, the file path or the automation id, depending on Kind.
type ItemLink struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
	State string `json:"state"`
	Agent string `json:"agent"`
}

// ChatRef points to the chat an item belongs to.
type ChatRef struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// Item is one entry of `bots.items.list`.
type Item struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	Description string     `json:"description"`
	DoneMeans   string     `json:"doneMeans"`
	Question    *Question  `json:"question"`
	Wait        *ItemWait  `json:"wait"`
	Links       []ItemLink `json:"links"`
	Chat        *ChatRef   `json:"chat"`
	Version     int        `json:"version"`
}

// ItemEvent is one entry of an item's activity (`bots.items.show`).
type ItemEvent struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // commented | status | …
	Actor struct {
		Kind   string `json:"kind"`
		BotID  string `json:"botId"`
		ChatID string `json:"chatId"`
	} `json:"actor"`
	Data struct {
		Text string `json:"text"`
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"data"`
	At int64 `json:"at"`
}

// ItemDetail is the `bots.items.show` reply: the item and its activity.
type ItemDetail struct {
	Item   Item        `json:"item"`
	Events []ItemEvent `json:"events"`
}

// LatestComment is the text of the newest comment, or "".
func (d ItemDetail) LatestComment() string {
	for i := len(d.Events) - 1; i >= 0; i-- {
		if d.Events[i].Kind == "commented" && d.Events[i].Data.Text != "" {
			return d.Events[i].Data.Text
		}
	}
	return ""
}

// WorkerOutput is a supervised worker's output (`orchestration.workerRead`):
// a transcript (as a Conversation) or, for terminal sources, screen lines.
type WorkerOutput struct {
	Dispatch string
	Source   string // transcript | terminal
	Worker   string // working | succeeded | failed | …
	Conv     Conversation
	Lines    []string
}

// ItemsResult is the `bots.items.list` reply.
type ItemsResult struct {
	BotID      string         `json:"botId"`
	BotName    string         `json:"botName"`
	Items      []Item         `json:"items"`
	Counts     map[string]int `json:"counts"`
	NextCursor *string        `json:"nextCursor"`
}

// Live reports whether the worker is still running (state working); finished,
// failed, stopped and out-of-contact workers are history, not workers.
func (w Work) Live() bool { return w.State == "working" }

// Work is one worker dispatched by a bot (`bots.work.list`).
type Work struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Agent      string `json:"agent"`
	State      string `json:"state"` // working | completed | failed | stopped | unverifiable
	Idle       bool   `json:"idle"`  // alive but waiting (e.g. after reporting done)
	DispatchID string `json:"dispatchId"`
	Workspace  string `json:"workspace"`
	StartedAt  int64  `json:"startedAt"`
}

// Terminal is one entry of `terminal.list`.
type Terminal struct {
	Handle       string `json:"handle"`
	Title        string `json:"title"`
	WorktreePath string `json:"worktreePath"`
	Branch       string `json:"branch"`
	Connected    bool   `json:"connected"`
	Writable     bool   `json:"writable"`
	Preview      string `json:"preview"`
}

// Screen is the rendered screen of a terminal (`terminal.read` screen mode).
type Screen struct {
	Handle string
	Status string
	Lines  []string
}
