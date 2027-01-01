//go:build e2ereal

package e2ereal

// The real Orca, read-only. Run with `make e2e-real` while the Orca app is
// open. Nothing is written to Orca, and nothing read is printed or saved:
// reports carry methods, field paths, JSON kinds and counts only.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marksabbath/orca-tui/internal/fakeorca"
	"github.com/marksabbath/orca-tui/internal/orca"
)

// Result types: what the TUI decodes each reply into (internal/orca).
type (
	chatsResult struct {
		Chats []orca.Chat `json:"chats"`
	}
	chatTreeResult struct {
		Chats []orca.ChatTreeChat `json:"chats"`
	}
	agentListResult struct {
		Agents []orca.AgentSummary `json:"agents"`
	}
	workResult struct {
		Items []orca.Work `json:"items"`
	}
	terminalsResult struct {
		Terminals []orca.Terminal `json:"terminals"`
	}
	screenResult struct {
		Terminal struct {
			Handle string   `json:"handle"`
			Status string   `json:"status"`
			Tail   []string `json:"tail"`
		} `json:"terminal"`
	}
	modelsResult struct {
		Models            []orca.ModelInfo `json:"models"`
		ListingInProgress bool             `json:"listingInProgress"`
	}
	worktreeResult struct {
		Worktree struct {
			Path string `json:"path"`
		} `json:"worktree"`
	}
	workerResult struct {
		Source string `json:"source"`
		Status struct {
			Worker string `json:"worker"`
		} `json:"status"`
		Transcript struct {
			Limited  bool `json:"limited"`
			Messages []struct {
				Role   string `json:"role"`
				Blocks []struct {
					Text    string `json:"text"`
					CallID  string `json:"callId"`
					Name    string `json:"name"`
					Tool    string `json:"toolName"`
					Type    string `json:"type"`
					IsError bool   `json:"isError"`
				} `json:"blocks"`
			} `json:"messages"`
		} `json:"transcript"`
		Terminal struct {
			Tail []string `json:"tail"`
		} `json:"terminal"`
	}
)

// check is one method (the map key): the type its reply decodes into and
// the paths the TUI cannot do without.
type check struct {
	typ      reflect.Type
	required []string
}

var checks = map[string]check{
	"status.get":                {typ: reflect.TypeFor[orca.Status](), required: []string{"runtimeId"}},
	"bots.list":                 {typ: reflect.TypeFor[orca.BotsResult](), required: []string{"bots", "bots[].id", "bots[].name", "bots[].agent", "bots[].chatSessionId", "needsYou"}},
	"bots.chats":                {typ: reflect.TypeFor[chatsResult](), required: []string{"chats", "chats[].id", "chats[].title"}},
	"bots.chatTree":             {typ: reflect.TypeFor[chatTreeResult](), required: []string{"chats", "chats[].chatId", "chats[].origin", "chats[].live"}},
	"agent.read":                {typ: reflect.TypeFor[orca.Conversation](), required: []string{"entries", "entries[].kind"}},
	"agent.list":                {typ: reflect.TypeFor[agentListResult](), required: []string{"agents", "agents[].orcaSessionId", "agents[].state"}},
	"bots.items.list":           {typ: reflect.TypeFor[orca.ItemsResult](), required: []string{"items", "items[].number", "items[].title", "items[].status"}},
	"bots.items.show":           {typ: reflect.TypeFor[orca.ItemDetail](), required: []string{"item", "item.number", "item.title", "item.status"}},
	"bots.work.list":            {typ: reflect.TypeFor[workResult](), required: []string{"items", "items[].id", "items[].state"}},
	"terminal.list":             {typ: reflect.TypeFor[terminalsResult](), required: []string{"terminals", "terminals[].handle"}},
	"terminal.read":             {typ: reflect.TypeFor[screenResult](), required: []string{"terminal"}},
	"agentSession.modelCatalog": {typ: reflect.TypeFor[modelsResult](), required: []string{"models", "models[].id"}},
	"worktree.show":             {typ: reflect.TypeFor[worktreeResult](), required: []string{"worktree", "worktree.path"}},
	"orchestration.workerRead":  {typ: reflect.TypeFor[workerResult](), required: []string{"status", "status.worker"}},
}

// fakeFixture fills every structure the TUI reads, so the fake's shapes
// cover as much as the real replies can.
func fakeFixture() fakeorca.Fixture {
	tab := true
	bot := orca.Bot{ID: "b1", Name: "Atlas", Agent: "claude", ChatSessionID: "c1", FolderWorkspaceID: "ws1", Avatar: "a", SidebarOrder: 1, CreatedAt: 1, ChatAgent: "claude"}
	bot.Launch.Model = "m"
	bot.Launch.Options.Effort = "high"
	item := orca.Item{Number: 1, Title: "t", Status: orca.StatusNeedsYou, Description: "d", DoneMeans: "d", Version: 1,
		Question: &orca.Question{EventID: "e", Text: "q", Gist: "g", Decisions: []orca.Decision{{Question: "q", Replies: []orca.Reply{{Label: "l", Recommended: true}}}}},
		Wait:     &orca.ItemWait{Text: "w", At: 1}, Links: []orca.ItemLink{{Kind: "work", Ref: "r", Title: "t", State: "s", Agent: "a"}},
		Chat: &orca.ChatRef{ID: "c1", Kind: "home", Title: "Home"}}
	return fakeorca.Fixture{
		Bots:        []orca.Bot{bot},
		NeedsYou:    map[string]int{"b1": 1},
		SidebarView: orca.BotSidebarView{SortBy: "manual"},
		Chats:       map[string][]orca.Chat{"b1": {{ID: "c1", Title: "Home", Home: true, LastActivityAt: 1, LastAsked: "a", LastSaid: "s"}}},
		Trees: map[string][]orca.ChatTreeChat{"b1": {{ChatID: "c1", Title: "Home", Origin: "home", Live: "idle", LastActiveAt: 1,
			TurnDone: &orca.TurnDone{At: 1}, Tab: &tab, Running: []orca.ChatTreeWorker{{State: "working", SettledAt: 1}}, RunningTotal: 1,
			Finished: []orca.ChatTreeWorker{{State: "completed", SettledAt: 1}}}}},
		Convs: map[string]orca.Conversation{"c1": {OrcaSessionID: "c1", Kind: "chat", Agent: "claude", State: "idle", Entries: []orca.Entry{
			{Kind: "message", Role: "user", Text: "hi"}, {Kind: "tool", Name: "Read", State: "completed"}}}},
		States:    map[string]string{"c1": "idle"},
		Items:     map[string][]orca.Item{"b1": {item}},
		Details:   map[int]orca.ItemDetail{1: {Item: item, Events: []orca.ItemEvent{{ID: "e", Kind: "commented", At: 1}}}},
		Work:      map[string][]orca.Work{"b1": {{ID: "w", Title: "t", Agent: "claude", State: "working", DispatchID: "d1", Workspace: "ws", StartedAt: 1}}},
		Terminals: []orca.Terminal{{Handle: "t1", Title: "t", WorktreePath: "/p", Branch: "b", Connected: true, Writable: true, Preview: "p"}},
		Screens:   map[string][]string{"t1": {"$ ls"}},
		Models:    map[string][]orca.ModelInfo{"claude": {{ID: "m", Label: "M", Description: "d", IsDefault: true, Efforts: []orca.Effort{{Value: "high", Label: "High"}}, DefaultEffort: "high"}}},
		Workers:   map[string][]string{"d1": {"line"}},
		Paths:     map[string]string{"folder:ws1": "/tmp"},
	}
}

// errClass describes an error without its text, which may quote values.
func errClass(err error) string {
	var rpc *orca.RPCError
	var ne net.Error
	switch {
	case errors.As(err, &rpc):
		return "runtime rejected the request (code " + rpc.Code + ")"
	case errors.Is(err, ErrNotAllowed):
		return "refused: not on the read-only list"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timed out"
	case errors.Is(err, os.ErrNotExist):
		return "runtime metadata file missing"
	}
	return "transport or decode error"
}

func TestRealOrcaReadOnly(t *testing.T) {
	meta := os.Getenv("ORCA_RUNTIME_METADATA")
	if meta == "" {
		meta = orca.DefaultMetadataPath()
	}
	client := orca.NewClient(meta)
	client.Timeout = 10 * time.Second
	real := &Caller{Client: client}
	ctx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 20*time.Second)
	}

	c, cancel := ctx()
	_, err := real.Call(c, "status.get", nil)
	cancel()
	if err != nil {
		t.Fatalf("Orca is not running or its runtime cannot be reached (%s). Open the Orca app and run make e2e-real again.", errClass(err))
	}

	rt := fakeorca.Start(t, fakeFixture())
	fake := &Caller{Client: orca.NewClient(rt.MetaPath)}

	// Real ids to ask about, picked from the real replies (never printed).
	ids := map[string]string{}
	shapes := map[string]Shapes{}
	divergences := 0
	compare := func(method string, realParams, fakeParams map[string]any) json.RawMessage {
		t.Helper()
		ck := checks[method]
		c, cancel := ctx()
		defer cancel()
		rraw, err := real.Call(c, method, realParams)
		if err != nil {
			t.Errorf("%s: %s", method, errClass(err))
			return nil
		}
		fraw, err := fake.Call(c, method, fakeParams)
		if err != nil {
			t.Errorf("%s (fake): %s", method, errClass(err))
			return rraw
		}
		rs, err1 := Shape(ck.typ, rraw)
		fs, err2 := Shape(ck.typ, fraw)
		if err1 != nil || err2 != nil {
			t.Errorf("%s: reply is not JSON", method)
			return rraw
		}
		if rv := reflect.New(ck.typ); json.Unmarshal(rraw, rv.Interface()) != nil {
			t.Errorf("%s: the reply does not decode into the TUI's type", method)
		}
		for _, d := range Compare(method, rs, fs, ck.required) {
			divergences++
			t.Error(d)
		}
		shapes[method] = rs
		return rraw
	}

	pick := func(raw json.RawMessage, into any) {
		_ = json.Unmarshal(raw, into)
	}

	compare("status.get", nil, nil)
	var bots orca.BotsResult
	pick(compare("bots.list", map[string]any{}, map[string]any{}), &bots)
	compare("agent.list", nil, nil)
	compare("terminal.list", nil, nil)
	var terms terminalsResult
	if raw, err := func() (json.RawMessage, error) {
		c, cancel := ctx()
		defer cancel()
		return real.Call(c, "terminal.list", nil)
	}(); err == nil {
		pick(raw, &terms)
	}
	if len(bots.Bots) == 0 {
		t.Log("the runtime lists no bots: per-bot methods not checked")
	}
	chatsSeen := 0
	var mailStats mailCount
	for i, b := range bots.Bots {
		if i >= 6 {
			break
		}
		var chats chatsResult
		pick(compare("bots.chats", map[string]any{"botId": b.ID}, map[string]any{"botId": "b1"}), &chats)
		compare("bots.chatTree", map[string]any{"botId": b.ID}, map[string]any{"botId": "b1"})
		var items orca.ItemsResult
		pick(compare("bots.items.list", map[string]any{"botId": b.ID}, map[string]any{"botId": "b1"}), &items)
		if len(items.Items) > 0 && ids["item"] == "" {
			ids["item"] = strconv.Itoa(items.Items[0].Number)
		}
		var work workResult
		pick(compare("bots.work.list", map[string]any{"botId": b.ID}, map[string]any{"botId": "b1"}), &work)
		for _, w := range work.Items {
			if w.DispatchID != "" && ids["dispatch"] == "" {
				ids["dispatch"] = w.DispatchID
			}
		}
		if sel := b.WorkspaceSelector(); sel != "" && ids["worktree"] == "" {
			ids["worktree"] = sel
		}
		if a := b.ChatAgentID(); a != "" && ids["agent"] == "" {
			ids["agent"] = a
		}
		for _, ch := range chats.Chats {
			if chatsSeen >= 12 {
				break
			}
			chatsSeen++
			var conv orca.Conversation
			pick(compare("agent.read", map[string]any{"id": ch.ID, "limit": 80}, map[string]any{"id": "c1"}), &conv)
			mailStats.add(conv)
		}
	}
	if n := ids["item"]; n != "" {
		compare("bots.items.show", map[string]any{"item": n}, map[string]any{"item": "1"})
	}
	if d := ids["dispatch"]; d != "" {
		compare("orchestration.workerRead", map[string]any{"dispatch": d, "limit": 20}, map[string]any{"dispatch": "d1"})
	}
	if w := ids["worktree"]; w != "" {
		compare("worktree.show", map[string]any{"worktree": w}, map[string]any{"worktree": "folder:ws1"})
	}
	if a := ids["agent"]; a != "" {
		compare("agentSession.modelCatalog", map[string]any{"agent": a}, map[string]any{"agent": "claude"})
	}
	if len(terms.Terminals) > 0 {
		compare("terminal.read", map[string]any{"terminal": terms.Terminals[0].Handle, "screen": true}, map[string]any{"terminal": "t1"})
	}

	t.Run("cli", func(t *testing.T) { checkCLI(t, rt, bots, ids, shapes) })
	t.Run("mail", func(t *testing.T) { mailStats.check(t) })

	t.Logf("socket: %d methods checked, %d chats read, %d divergences", len(shapes), chatsSeen, divergences)
	for _, m := range []string{"bots.items.show", "orchestration.workerRead", "worktree.show", "agentSession.modelCatalog", "terminal.read"} {
		if _, ok := shapes[m]; !ok {
			t.Logf("%s: not checked (no real data to ask about)", m)
		}
	}
}

// cliGaps are fields the TUI reads that the real CLI does not send while
// the socket does (seen with make e2e-real). In CLI fallback
// the TUI goes without them: no needs-you counts, no workspace for ctrl+b c,
// no launch model, no sidebar order or view (Home still opens, from
// `bot chats`). They are reported, not failed; the fake CLI must lack them
// too. Any other gap fails.
var cliGaps = map[string]bool{
	"status.get runtimeId":           true,
	"bots.list bots[].chatSessionId": true,
	"bots.list needsYou":             true,
}

// checkCLI reads through the real `orca` CLI with the TUI's own reader
// (orca.CLIReader, behind the read-only Runner) and through the fake CLI:
// every reply must decode; the real CLI must send what the TUI reads, as
// the socket does (known gaps aside); and the fake CLI must have the real
// one's shape, gaps included.
func checkCLI(t *testing.T, rt *fakeorca.Runtime, bots orca.BotsResult, ids map[string]string, socket map[string]Shapes) {
	realR := &Runner{Next: orca.ExecRunner{}}
	fakeR := &Runner{Next: fakeorca.NewCLI(rt)}
	realCLI, fakeCLI := &orca.CLIReader{Runner: realR}, &orca.CLIReader{Runner: fakeR}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	n, gaps := 0, 0
	result := func(r *Runner) (json.RawMessage, bool) {
		var env struct {
			Result json.RawMessage `json:"result"`
		}
		ok := json.Unmarshal(r.Last(), &env) == nil && len(env.Result) > 0
		return env.Result, ok
	}
	run := func(method string, call func(r *orca.CLIReader, fake bool) error) {
		t.Helper()
		n++
		if err := call(realCLI, false); err != nil {
			t.Errorf("cli %s: %s", method, errClass(err))
			return
		}
		rres, ok := result(realR)
		if !ok {
			t.Errorf("cli %s: no result envelope", method)
			return
		}
		if err := call(fakeCLI, true); err != nil {
			t.Errorf("fake cli %s: %s", method, errClass(err))
			return
		}
		fres, _ := result(fakeR)
		ck := checks[method]
		rs, err1 := Shape(ck.typ, rres)
		fs, err2 := Shape(ck.typ, fres)
		if err1 != nil || err2 != nil {
			t.Errorf("cli %s: result is not JSON", method)
			return
		}
		for _, d := range CompareSides(method, "CLI", rs, "socket", socket[method], nil) {
			t.Error(d)
		}
		for _, p := range ck.required {
			_, inReal := rs[p]
			_, inFake := fs[p]
			switch {
			case inReal || !presentFor(rs, p):
			case cliGaps[method+" "+p]:
				gaps++
				t.Logf("known CLI gap: %s %s (the socket sends it, the CLI does not)", method, p)
				if inFake {
					t.Errorf("fake cli %s %s: the fake sends it, the real CLI does not", method, p)
				}
			default:
				t.Errorf("cli %s %s: missing from the CLI's reply (the TUI reads it)", method, p)
			}
		}
		for _, d := range CompareSides(method, "CLI", rs, "fake CLI", fs, nil) {
			t.Error(d)
		}
	}
	run("status.get", func(r *orca.CLIReader, _ bool) error { _, err := r.Status(ctx); return err })
	run("bots.list", func(r *orca.CLIReader, _ bool) error { _, err := r.Bots(ctx); return err })
	run("agent.list", func(r *orca.CLIReader, _ bool) error { _, err := r.AgentStates(ctx); return err })
	run("terminal.list", func(r *orca.CLIReader, _ bool) error { _, err := r.Terminals(ctx); return err })
	pick := func(fake bool, realID, fakeID string) string {
		if fake {
			return fakeID
		}
		return realID
	}
	if len(bots.Bots) > 0 {
		b := bots.Bots[0]
		run("bots.chats", func(r *orca.CLIReader, f bool) error { _, err := r.Chats(ctx, pick(f, b.ID, "b1")); return err })
		run("bots.items.list", func(r *orca.CLIReader, f bool) error { _, err := r.Items(ctx, pick(f, b.ID, "b1")); return err })
		run("bots.work.list", func(r *orca.CLIReader, f bool) error { _, err := r.Work(ctx, pick(f, b.ID, "b1")); return err })
		if b.ChatSessionID != "" {
			run("agent.read", func(r *orca.CLIReader, f bool) error {
				_, err := r.AgentRead(ctx, pick(f, b.ChatSessionID, "c1"), 20)
				return err
			})
		}
	}
	if w := ids["worktree"]; w != "" {
		run("worktree.show", func(r *orca.CLIReader, f bool) error {
			_, err := r.WorktreePath(ctx, pick(f, w, "folder:ws1"))
			return err
		})
	}
	if a := ids["agent"]; a != "" {
		run("agentSession.modelCatalog", func(r *orca.CLIReader, f bool) error { _, err := r.AgentModels(ctx, pick(f, a, "claude")); return err })
	}
	t.Logf("cli: %d commands checked against the socket and the fake CLI; %d known gaps", n, gaps)
}

// mailCount tallies agent mail in user turns, by structure only.
type mailCount struct {
	userTurns, headerLike, recognized, mails, badType, noHandle, noSubject int
}

var knownTypes = map[string]bool{"status": true, "dispatch": true, "worker_done": true, "merge_ready": true,
	"escalation": true, "handoff": true, "decision_gate": true, "question": true, "heartbeat": true}

func (m *mailCount) add(conv orca.Conversation) {
	for _, e := range conv.Entries {
		if e.Kind != orca.EntryMessage || e.Role != "user" {
			continue
		}
		m.userTurns++
		first := strings.TrimLeft(e.Text, "\r\n")
		if !strings.HasPrefix(first, "──── From: ") {
			continue
		}
		m.headerLike++
		mails, ok := orca.ParseMail(e.Text)
		if !ok {
			continue
		}
		m.recognized++
		for _, ml := range mails {
			m.mails++
			if !knownTypes[ml.Type] {
				m.badType++
			}
			if ml.Handle == "" {
				m.noHandle++
			}
			if strings.TrimSpace(ml.Subject) == "" {
				m.noSubject++
			}
		}
	}
}

func (m mailCount) check(t *testing.T) {
	t.Logf("mail: %d user turns, %d start like a mail header, %d recognized (%d mails)", m.userTurns, m.headerLike, m.recognized, m.mails)
	if m.headerLike == 0 {
		t.Log("mail: no agent mail in the chats read: the grammar was not exercised")
	}
	if rejected := m.headerLike - m.recognized; rejected > 0 {
		t.Errorf("mail: %d turns start like a mail header but the parser rejects them: has Orca's mail format changed?", rejected)
	}
	if m.badType > 0 || m.noHandle > 0 {
		t.Errorf("mail: %d with an unknown type, %d without a handle", m.badType, m.noHandle)
	}
	if m.noSubject > 0 {
		t.Logf("mail: %d mails with an empty subject", m.noSubject)
	}
}
