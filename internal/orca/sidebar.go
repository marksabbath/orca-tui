package orca

import (
	"context"
	"sort"
	"time"
)

// The Orca GUI's sidebar rule, as in its source (github.com/stablyai/orca):
//   - chats come from `bots.chatTree` (renderer use-bot-chat-tree.ts);
//   - botSidebarListedChats (shared/bots/bot-sidebar-chat-groups.ts) lists
//     Home always and any other chat that is not closed and whose tab is not
//     known to be shut: !closed && (origin == home || tab != false);
//   - orderBotChats (shared/bots/bot-chat-tree.ts): Home, chats waiting on
//     the owner, replying, the rest; newest activity first in each;
//   - botSidebarChatFoldTimes / splitOlderBotSidebarChats
//     (shared/bots/bot-sidebar-older-chats.ts) fold a settled chat a day
//     after its dated outcome under "Show N older", only when two or more
//     are due. Home, going chats and chats with no dated outcome never fold.
// The GUI also delays a fold by a day after the tab was last focused and
// holds chats whose workspaces are open; the runtime does not expose those,
// so here a chat may fold earlier than in the GUI.

// ChatTreeWorker is the part of a chat's worker row the fold rule reads.
type ChatTreeWorker struct {
	State          string `json:"state"`
	SettledAt      int64  `json:"settledAt"`
	SettledUndated bool   `json:"settledUndated"`
}

// TurnDone is a chat's finished turn.
type TurnDone struct {
	At int64 `json:"at"`
}

// ChatTreeChat is one chat of `bots.chatTree`.
type ChatTreeChat struct {
	ChatID       string           `json:"chatId"`
	Title        string           `json:"title"`
	Origin       string           `json:"origin"` // home | side | automation | …
	Live         string           `json:"live"`   // replying | needs-you | idle
	LastActiveAt int64            `json:"lastActiveAt"`
	TurnDone     *TurnDone        `json:"turnDone"`
	Closed       bool             `json:"closed"`
	Tab          *bool            `json:"tab"` // nil: an older host does not say
	Unread       bool             `json:"unread"`
	Running      []ChatTreeWorker `json:"running"`
	RunningTotal int              `json:"runningTotal"`
	Finished     []ChatTreeWorker `json:"finished"`
}

// BotSidebarView is the GUI's "Bot options" (bots.list botSidebarView).
type BotSidebarView struct {
	SortBy              string `json:"sortBy"` // manual | smart | recent | name
	HidePausedBots      bool   `json:"hidePausedBots"`
	HideSleepingBots    bool   `json:"hideSleepingBots"`
	HideSharedBots      bool   `json:"hideSharedBots"`
	HidePoppedOutBots   bool   `json:"hidePoppedOutBots"`
	HideSleepingWorkers bool   `json:"hideSleepingWorkers"`
}

// olderChatAge is OLDER_BOT_CHAT_AGE_MS.
const olderChatAge = 24 * time.Hour

func (c ChatTreeChat) listed() bool {
	return !c.Closed && (c.Origin == "home" || c.Tab == nil || *c.Tab)
}

// Going: something in it runs, replies or waits on the owner.
func (c ChatTreeChat) Going() bool { return c.Live != "idle" || c.RunningTotal > 0 }

func (c ChatTreeChat) waitsOnOwner() bool {
	if c.Live == "needs-you" {
		return true
	}
	for _, w := range c.Running {
		if w.State == "needs-you" {
			return true
		}
	}
	return false
}

func (c ChatTreeChat) orderRank() int {
	switch {
	case c.Origin == "home" && !c.Closed:
		return 0
	case c.Closed:
		return 4
	case c.waitsOnOwner():
		return 1
	case c.Live == "replying":
		return 2
	}
	return 3
}

// datedAt is settledChatDatedAt: 0 when a finished worker has no settle time.
func (c ChatTreeChat) datedAt() int64 {
	var settled int64
	for _, w := range c.Finished {
		if w.SettledUndated || w.SettledAt <= 0 {
			return 0
		}
		settled = max(settled, w.SettledAt)
	}
	at := max(c.LastActiveAt, settled)
	if c.TurnDone != nil {
		at = max(at, c.TurnDone.At)
	}
	return at
}

// ListedChats applies the GUI rule: the chats listed under a bot, in its
// order, split into recent ones and those folded as older.
func ListedChats(tree []ChatTreeChat, now time.Time) (recent, older []ChatTreeChat) {
	var listed []ChatTreeChat
	for _, c := range tree {
		if c.listed() {
			listed = append(listed, c)
		}
	}
	sort.SliceStable(listed, func(i, j int) bool {
		a, b := listed[i], listed[j]
		if ra, rb := a.orderRank(), b.orderRank(); ra != rb {
			return ra < rb
		}
		return a.LastActiveAt > b.LastActiveAt
	})
	ms := now.UnixMilli()
	due := func(c ChatTreeChat) bool {
		d := c.datedAt()
		return c.Origin != "home" && !c.Going() && d > 0 && d+olderChatAge.Milliseconds() <= ms
	}
	n := 0
	for _, c := range listed {
		if due(c) {
			n++
		}
	}
	if n < 2 {
		return listed, nil
	}
	for _, c := range listed {
		if due(c) {
			older = append(older, c)
		} else {
			recent = append(recent, c)
		}
	}
	return recent, older
}

// BotAsleep: nothing of the bot runs, waits on the owner or is unread (the
// GUI's "sleeping" for Hide sleeping bots).
func BotAsleep(tree []ChatTreeChat, needsYou int) bool {
	if needsYou > 0 {
		return false
	}
	for _, c := range tree {
		if c.Going() || c.Unread {
			return false
		}
	}
	return true
}

func getChatTree(ctx context.Context, c caller, botID string) ([]ChatTreeChat, error) {
	var res struct {
		Chats []ChatTreeChat `json:"chats"`
	}
	err := c.call(ctx, "bots.chatTree", map[string]any{"botId": botID}, &res)
	return res.Chats, err
}

func (r *SocketReader) ChatTree(ctx context.Context, botID string) ([]ChatTreeChat, error) {
	return getChatTree(ctx, r, botID)
}
func (r *CLIReader) ChatTree(ctx context.Context, botID string) ([]ChatTreeChat, error) {
	return getChatTree(ctx, r, botID)
}
func (f *FallbackReader) ChatTree(ctx context.Context, botID string) ([]ChatTreeChat, error) {
	return fallback(f, func() ([]ChatTreeChat, error) { return f.Primary.ChatTree(ctx, botID) },
		func() ([]ChatTreeChat, error) { return f.Secondary.ChatTree(ctx, botID) })
}
