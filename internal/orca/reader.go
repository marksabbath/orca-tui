package orca

import (
	"context"
	"sort"
	"strconv"
)

// Reader is every read the TUI needs. Implementations: SocketReader (fast
// path), CLIReader (`orca ... --json`), FallbackReader (socket, then CLI).
type Reader interface {
	Status(ctx context.Context) (Status, error)
	Bots(ctx context.Context) (BotsResult, error)
	Chats(ctx context.Context, botID string) ([]Chat, error)
	AgentRead(ctx context.Context, chatID string, limit int) (Conversation, error)
	AgentStates(ctx context.Context) (map[string]string, error)
	Items(ctx context.Context, botID string) (ItemsResult, error)
	Work(ctx context.Context, botID string) ([]Work, error)
	Terminals(ctx context.Context) ([]Terminal, error)
	TerminalScreen(ctx context.Context, handle string) (Screen, error)
	ItemShow(ctx context.Context, number int) (ItemDetail, error)
	WorkerRead(ctx context.Context, dispatch string, limit int) (WorkerOutput, error)
	ChatTree(ctx context.Context, botID string) ([]ChatTreeChat, error)
	AgentModels(ctx context.Context, agent string) ([]ModelInfo, error)
	WorktreePath(ctx context.Context, selector string) (string, error)
}

// caller abstracts "run method, decode result" so the socket and CLI
// readers share all shaping logic.
type caller interface {
	call(ctx context.Context, method string, params map[string]any, out any) error
}

// SocketReader reads straight from the runtime socket.
type SocketReader struct {
	Client *Client
}

func (r *SocketReader) call(ctx context.Context, method string, params map[string]any, out any) error {
	var p any
	if params != nil {
		p = params
	}
	return r.Client.Call(ctx, method, p, out)
}

func (r *SocketReader) Status(ctx context.Context) (Status, error)   { return getStatus(ctx, r) }
func (r *SocketReader) Bots(ctx context.Context) (BotsResult, error) { return getBots(ctx, r) }
func (r *SocketReader) Chats(ctx context.Context, botID string) ([]Chat, error) {
	return getChats(ctx, r, botID)
}
func (r *SocketReader) AgentRead(ctx context.Context, chatID string, limit int) (Conversation, error) {
	return getAgentRead(ctx, r, chatID, limit)
}
func (r *SocketReader) AgentStates(ctx context.Context) (map[string]string, error) {
	return getAgentStates(ctx, r)
}
func (r *SocketReader) Items(ctx context.Context, botID string) (ItemsResult, error) {
	return getItems(ctx, r, botID)
}
func (r *SocketReader) Work(ctx context.Context, botID string) ([]Work, error) {
	return getWork(ctx, r, botID)
}
func (r *SocketReader) Terminals(ctx context.Context) ([]Terminal, error) {
	return getTerminals(ctx, r)
}
func (r *SocketReader) TerminalScreen(ctx context.Context, handle string) (Screen, error) {
	return getTerminalScreen(ctx, r, handle)
}

func (r *SocketReader) ItemShow(ctx context.Context, number int) (ItemDetail, error) {
	return getItemShow(ctx, r, number)
}
func (r *SocketReader) WorkerRead(ctx context.Context, dispatch string, limit int) (WorkerOutput, error) {
	return getWorkerRead(ctx, r, dispatch, limit)
}

func getStatus(ctx context.Context, c caller) (Status, error) {
	var s Status
	err := c.call(ctx, "status.get", nil, &s)
	return s, err
}

func getBots(ctx context.Context, c caller) (BotsResult, error) {
	var res BotsResult
	if err := c.call(ctx, "bots.list", map[string]any{}, &res); err != nil {
		return res, err
	}
	// Keep the runtime's order: it is the order the Orca app shows.
	if res.NeedsYou == nil {
		res.NeedsYou = map[string]int{}
	}
	return res, nil
}

func getChats(ctx context.Context, c caller, botID string) ([]Chat, error) {
	var res struct {
		Chats []Chat `json:"chats"`
	}
	if err := c.call(ctx, "bots.chats", map[string]any{"botId": botID}, &res); err != nil {
		return nil, err
	}
	open := make([]Chat, 0, len(res.Chats))
	for _, ch := range res.Chats {
		if !ch.Closed {
			open = append(open, ch)
		}
	}
	// Home first, then most recent activity first.
	sort.SliceStable(open, func(i, j int) bool {
		if open[i].Home != open[j].Home {
			return open[i].Home
		}
		return open[i].LastActivityAt > open[j].LastActivityAt
	})
	return open, nil
}

func getAgentRead(ctx context.Context, c caller, chatID string, limit int) (Conversation, error) {
	params := map[string]any{"id": chatID}
	if limit > 0 {
		params["limit"] = limit
	}
	var conv Conversation
	err := c.call(ctx, "agent.read", params, &conv)
	return conv, err
}

func getAgentStates(ctx context.Context, c caller) (map[string]string, error) {
	var res struct {
		Agents []AgentSummary `json:"agents"`
	}
	if err := c.call(ctx, "agent.list", map[string]any{}, &res); err != nil {
		return nil, err
	}
	states := make(map[string]string, len(res.Agents))
	for _, a := range res.Agents {
		states[a.OrcaSessionID] = a.State
	}
	return states, nil
}

// recentDone is how many done items Home lists when DONE is expanded.
const recentDone = 20

// getItems reads the bot's open items (the default listing, so a Needs you
// never falls off a page of old done items) plus its most recent done items.
func getItems(ctx context.Context, c caller, botID string) (ItemsResult, error) {
	var res ItemsResult
	if err := c.call(ctx, "bots.items.list", map[string]any{"botId": botID}, &res); err != nil {
		return res, err
	}
	var done ItemsResult
	params := map[string]any{"botId": botID, "statuses": []string{StatusDone}, "limit": recentDone}
	if err := c.call(ctx, "bots.items.list", params, &done); err == nil {
		res.Items = append(res.Items, done.Items...)
	}
	for i := range res.Items {
		res.Items[i].Status = NormalizeStatus(res.Items[i].Status)
	}
	return res, nil
}

func getWork(ctx context.Context, c caller, botID string) ([]Work, error) {
	var res struct {
		Items []Work `json:"items"`
	}
	err := c.call(ctx, "bots.work.list", map[string]any{"botId": botID}, &res)
	return res.Items, err
}

func getTerminals(ctx context.Context, c caller) ([]Terminal, error) {
	var res struct {
		Terminals []Terminal `json:"terminals"`
	}
	err := c.call(ctx, "terminal.list", map[string]any{}, &res)
	return res.Terminals, err
}

func getTerminalScreen(ctx context.Context, c caller, handle string) (Screen, error) {
	var res struct {
		Terminal struct {
			Handle string   `json:"handle"`
			Status string   `json:"status"`
			Tail   []string `json:"tail"`
		} `json:"terminal"`
	}
	err := c.call(ctx, "terminal.read", map[string]any{"terminal": handle, "screen": true}, &res)
	return Screen{Handle: res.Terminal.Handle, Status: res.Terminal.Status, Lines: res.Terminal.Tail}, err
}

// getItemShow reads one item and its activity. The runtime wants the item
// named by its number, as a string.
func getItemShow(ctx context.Context, c caller, number int) (ItemDetail, error) {
	var d ItemDetail
	err := c.call(ctx, "bots.items.show", map[string]any{"item": strconv.Itoa(number)}, &d)
	d.Item.Status = NormalizeStatus(d.Item.Status)
	return d, err
}

type workerBlock struct {
	Text    string `json:"text"`
	CallID  string `json:"callId"`
	Name    string `json:"name"`
	Tool    string `json:"toolName"`
	Type    string `json:"type"`
	IsError bool   `json:"isError"`
}

// getWorkerRead reads a worker's recent output. Transcript messages become
// a Conversation (text blocks are messages, tool calls are tool entries
// whose result sets their state, reasoning is left out), so the chat
// renderer can show it.
func getWorkerRead(ctx context.Context, c caller, dispatch string, limit int) (WorkerOutput, error) {
	params := map[string]any{"dispatch": dispatch}
	if limit > 0 {
		params["limit"] = limit
	}
	var res struct {
		Source string `json:"source"`
		Status struct {
			Worker string `json:"worker"`
		} `json:"status"`
		Transcript struct {
			Limited  bool `json:"limited"`
			Messages []struct {
				Role   string        `json:"role"`
				Blocks []workerBlock `json:"blocks"`
			} `json:"messages"`
		} `json:"transcript"`
		Terminal struct {
			Tail []string `json:"tail"`
		} `json:"terminal"`
	}
	if err := c.call(ctx, "orchestration.workerRead", params, &res); err != nil {
		return WorkerOutput{Dispatch: dispatch}, err
	}
	out := WorkerOutput{Dispatch: dispatch, Source: res.Source, Worker: res.Status.Worker, Lines: res.Terminal.Tail}
	out.Conv.Limited = res.Transcript.Limited
	out.Conv.State = res.Status.Worker
	calls := map[string]int{}
	for _, msg := range res.Transcript.Messages {
		if msg.Role == "reasoning" {
			continue
		}
		for _, b := range msg.Blocks {
			switch {
			case b.Type == "tool-result":
				if i, ok := calls[b.CallID]; ok {
					out.Conv.Entries[i].State = "completed"
					if b.IsError {
						out.Conv.Entries[i].State = "failed"
					}
				}
			case b.CallID != "":
				name := b.Name
				if name == "" {
					name = b.Tool
				}
				if name == "" {
					name = "tool"
				}
				calls[b.CallID] = len(out.Conv.Entries)
				out.Conv.Entries = append(out.Conv.Entries, Entry{Kind: EntryTool, Name: name, State: "running"})
			case b.Text != "":
				out.Conv.Entries = append(out.Conv.Entries, Entry{Kind: EntryMessage, Role: msg.Role, Text: b.Text})
			}
		}
	}
	return out, nil
}
