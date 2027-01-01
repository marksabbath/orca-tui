package orca

import (
	"context"
	"path/filepath"
	"testing"
)

// Replies in the runtime's shapes (Orca 1.4.313) with invented data, plus
// unknown fields that must be ignored.
var cannedResults = map[string]string{
	"agentSession.modelCatalog": `{"agent":"claude","origin":"probe","models":[
		{"id":"claude-opus-5-5","label":"Opus 5.5","description":"For complex work","isDefault":true,
		 "efforts":[{"value":"low","label":"Low"},{"value":"high","label":"High"}],"defaultEffort":"high"},
		{"id":"claude-haiku-4-5","label":"Haiku 4.5","isDefault":false,"efforts":[],"effortsKnown":false}
	]}`,
	"status.get": `{"runtimeId":"rt-1","graphStatus":"ready","runtimeProtocolVersion":3,"capabilities":["x"]}`,
	"bots.list": `{"bots":[
		{"id":"b1","name":"Pluto","avatar":"mascot:T1","paused":true,"chatSessionId":"c-home-1","sidebarOrder":5,"launch":{"model":"claude-opus-5-5"},"somethingNew":{"a":1}},
		{"id":"b2","name":"Mercury","avatar":"mascot:H1","paused":false,"chatSessionId":"c-home-2","sidebarOrder":0,"agent":"claude","chatAgent":"codex","launch":{"model":"claude-sonnet-5-5","options":{"effort":"high"}}}
	],"needsYou":{"b2":2},"waits":{"b2":[{"label":"quota resets","by":1803360000000}]},
		"botSidebarView":{"sortBy":"name","hidePausedBots":true,"hideSleepingBots":false,"hideSharedBots":false,"hidePoppedOutBots":false,"hideSleepingWorkers":false}}`,
	"bots.chats": `{"bot":"Mercury","chats":[
		{"id":"c-run","title":"Run 29","lastActivityAt":200,"lastAsked":"go","lastSaid":"done","home":false,"closed":false},
		{"id":"c-home-2","title":"Home","lastActivityAt":100,"home":true,"homeOf":"owner","closed":false},
		{"id":"c-old","title":"Closed one","lastActivityAt":300,"home":false,"closed":true}
	]}`,
	"agent.read": `{"orcaSessionId":"c-home-2","kind":"chat","agent":"claude","state":"working","entries":[
		{"kind":"message","role":"user","text":"hello"},
		{"kind":"tool","name":"Bash","state":"completed"},
		{"kind":"tool","name":"Write","state":"running"},
		{"kind":"message","role":"assistant","text":"## Title\nbody"}
	],"limited":true}`,
	"agent.list": `{"agents":[
		{"orcaSessionId":"c-home-2","kind":"chat","agent":"claude","state":"working","workspace":"Mercury","title":"Mercury","updatedAt":5},
		{"orcaSessionId":"c-run","kind":"chat","agent":"claude","state":"done","workspace":"Mercury","updatedAt":4}
	],"truncated":false}`,
	"bots.items.list": `{"botId":"b2","botName":"Mercury","counts":{"done":12,"needs_you":1,"waiting":1,"working":1},"items":[
		{"number":21,"title":"Pick a color scheme","status":"needs_you","doneMeans":"scheme picked",
		 "chat":{"id":"c-home-2","kind":"home","title":"Home"},
		 "question":{"eventId":"e1","text":"Which color?\n - A\n - B","gist":"context here","decisions":[
			{"question":"Which color?","replies":[{"label":"Teal","recommended":true},{"label":"Amber","recommended":false}]}]},
		 "links":[{"kind":"dispatch","title":"Palette check","state":"working","agent":"claude"}],"wait":null},
		{"number":22,"title":"Water the plants","status":"waiting","wait":{"text":"Resumes on Monday","at":1802000000000},"links":[]},
		{"number":23,"title":"Bird feeder","status":"working","links":[{"kind":"dispatch","state":"completed"}]},
		{"number":24,"title":"Sort the books","status":"in_progress"}
	],"nextCursor":null}`,
	"bots.items.list/done": `{"botId":"b2","counts":{"done":12},"items":[{"number":100,"title":"Old","status":"done"}]}`,
	"bots.work.list": `{"botName":"Andromeda","items":[
		{"id":"w1","title":"Paint the fence","agent":"claude","state":"working","idle":true,"dispatchId":"ctx_1","workspace":"ws","startedAt":1802163600000},
		{"id":"w2","title":"Fix the gate","agent":"antigravity","state":"completed","startedAt":1802160000000}
	]}`,
	"terminal.list": `{"terminals":[
		{"handle":"term_1","title":"api shell","worktreePath":"/w/api","branch":"refs/heads/main","connected":true,"writable":true,"preview":"$ ls"},
		{"handle":"term_2","title":"~","connected":false}
	],"totalCount":2,"truncated":false}`,
	"terminal.read": `{"terminal":{"handle":"term_1","status":"running","tail":["line one","line two"],"source":"screen","truncated":false}}`,
	"bots.items.show": `{"item":{"number":25,"title":"Garden: spring planting","status":"needs_you","description":"Seeds arrive in March.","doneMeans":"beds planted",
		"chat":{"id":"c-home","kind":"home","title":"Home"},
		"question":{"eventId":"e9","text":"Plant the tomatoes first?","gist":"Tomatoes first?","decisions":[{"question":"Tomatoes first?","replies":[{"label":"Yes","recommended":true},{"label":"Later"}]}]},
		"links":[{"kind":"url","ref":"https://example.com/garden"},{"kind":"dispatch","ref":"ctx_1","title":"Sketch the beds","state":"completed"}]},
		"events":[{"id":"e1","kind":"commented","actor":{"kind":"bot"},"data":{"text":"first note"},"at":1},
		{"id":"e2","kind":"status","actor":{"kind":"owner"},"data":{"from":"needs_you","to":"in_progress"},"at":2},
		{"id":"e3","kind":"commented","actor":{"kind":"bot"},"data":{"text":"Latest: waiting for the seeds."},"at":3}]}`,
	"orchestration.workerRead": `{"source":"transcript","dispatchId":"ctx_1","status":{"liveness":"exited","worker":"succeeded"},
		"transcript":{"limited":true,"messages":[
		{"id":"m1","role":"user","blocks":[{"text":"Sketch the garden beds"}]},
		{"id":"m2","role":"reasoning","blocks":[{"text":"thinking…"}]},
		{"id":"m3","role":"assistant","blocks":[{"callId":"t1","name":"Bash","input":{"command":"ls"}},{"callId":"t1","isError":false,"output":"ok","type":"tool-result"}]},
		{"id":"m4","role":"assistant","blocks":[{"text":"Done: beds sketched."}]}]}}`,
	"bots.chatTree": `{"chats":[{"chatId":"c-home","title":"Home Chat","origin":"home","live":"idle","lastActiveAt":5,"closed":false,"tab":true,"unread":false,"running":[],"runningTotal":0,"finished":[],"finishedTotal":0},
		{"chatId":"c-run","title":"run 9","origin":"automation","live":"idle","lastActiveAt":4,"closed":false,"tab":false,"turnDone":{"paneKey":"p","at":4},"unread":false,"running":[],"runningTotal":0,"finished":[{"settledAt":3}],"finishedTotal":1}]}`,
	"orchestration.workerRead/terminal": `{"source":"terminal","dispatchId":"ctx_2","status":{"liveness":"alive","worker":"working"},"terminal":{"tail":["$ make","ok"]}}`,
}

func newCannedReader(t *testing.T) (*SocketReader, *fakeServer) {
	t.Helper()
	srv := newFakeServer(t, func(req map[string]any) string {
		method := req["method"].(string)
		if p, _ := req["params"].(map[string]any); p != nil && p["statuses"] != nil {
			method += "/done"
		}
		if p, _ := req["params"].(map[string]any); p != nil && p["dispatch"] == "ctx_2" {
			method += "/terminal"
		}
		res, ok := cannedResults[method]
		if !ok {
			return `{"ok":false,"error":{"message":"unknown method"}}`
		}
		return okReply(req, res)
	})
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)
	return &SocketReader{Client: NewClient(metaPath)}, srv
}

func TestStatus(t *testing.T) {
	r, _ := newCannedReader(t)
	st, err := r.Status(context.Background())
	if err != nil || st.RuntimeID != "rt-1" || st.GraphStatus != "ready" {
		t.Fatalf("status: %+v %v", st, err)
	}
}

// The Orca GUI lists bots in bots.list order (sidebarOrder does not match
// what the app shows), so the reader must keep that order.
func TestBotsKeepRuntimeOrderWithNeedsYouCounts(t *testing.T) {
	r, _ := newCannedReader(t)
	res, err := r.Bots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Bots) != 2 || res.Bots[0].Name != "Pluto" || res.Bots[1].Name != "Mercury" {
		t.Fatalf("bad order: %+v", res.Bots)
	}
	if res.NeedsYou["b2"] != 2 || res.Bots[0].Paused != true || res.Bots[0].Launch.Model != "claude-opus-5-5" {
		t.Fatalf("fields not parsed: %+v", res)
	}
}

func TestChatsPutHomeFirstAndDropClosed(t *testing.T) {
	r, srv := newCannedReader(t)
	chats, err := r.Chats(context.Background(), "b2")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 || !chats[0].Home || chats[1].ID != "c-run" {
		t.Fatalf("bad chats: %+v", chats)
	}
	params := srv.lastRequest()["params"].(map[string]any)
	if params["botId"] != "b2" {
		t.Fatalf("botId not sent: %v", params)
	}
}

func TestAgentReadParsesMessagesAndTools(t *testing.T) {
	r, srv := newCannedReader(t)
	conv, err := r.AgentRead(context.Background(), "c-home-2", 50)
	if err != nil {
		t.Fatal(err)
	}
	if conv.State != "working" || len(conv.Entries) != 4 || !conv.Limited {
		t.Fatalf("bad conversation: %+v", conv)
	}
	if conv.Entries[0].Role != "user" || conv.Entries[1].Name != "Bash" || conv.Entries[2].State != "running" {
		t.Fatalf("bad entries: %+v", conv.Entries)
	}
	params := srv.lastRequest()["params"].(map[string]any)
	if params["id"] != "c-home-2" || params["limit"].(float64) != 50 {
		t.Fatalf("bad params: %v", params)
	}
}

func TestAgentListGivesStatesBySession(t *testing.T) {
	r, _ := newCannedReader(t)
	states, err := r.AgentStates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if states["c-home-2"] != "working" || states["c-run"] != "done" {
		t.Fatalf("bad states: %v", states)
	}
}

func TestItemsMergeOpenAndRecentDoneAndNormalizeStatus(t *testing.T) {
	r, srv := newCannedReader(t)
	res, err := r.Items(context.Background(), "b2")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 5 || res.Counts["done"] != 12 {
		t.Fatalf("bad items: %+v", res)
	}
	need := res.Items[0]
	if need.Status != StatusNeedsYou || need.Question == nil || len(need.Question.Decisions) != 1 {
		t.Fatalf("question not parsed: %+v", need)
	}
	d := need.Question.Decisions[0]
	if d.Question != "Which color?" || len(d.Replies) != 2 || !d.Replies[0].Recommended {
		t.Fatalf("decision not parsed: %+v", d)
	}
	if need.Chat == nil || need.Chat.ID != "c-home-2" {
		t.Fatalf("chat ref missing: %+v", need.Chat)
	}
	if res.Items[1].Wait == nil || res.Items[1].Wait.Text != "Resumes on Monday" {
		t.Fatalf("wait not parsed: %+v", res.Items[1])
	}
	if res.Items[3].Status != StatusWorking {
		t.Fatalf("in_progress must normalize to working, got %q", res.Items[3].Status)
	}
	if res.Items[4].Number != 100 || res.Items[4].Status != StatusDone {
		t.Fatalf("recent done items must be appended: %+v", res.Items[4])
	}
	srv.mu.Lock()
	reqs := append([]map[string]any(nil), srv.requests...)
	srv.mu.Unlock()
	var open, done map[string]any
	for _, q := range reqs {
		if q["method"] != "bots.items.list" {
			continue
		}
		p := q["params"].(map[string]any)
		if p["statuses"] != nil {
			done = p
		} else {
			open = p
		}
	}
	if open == nil || open["botId"] != "b2" || open["all"] != nil {
		t.Fatalf("open-items request should be the default (open) listing: %v", open)
	}
	st, _ := done["statuses"].([]any)
	if done == nil || len(st) != 1 || st[0] != "done" || done["limit"].(float64) != 20 {
		t.Fatalf("done request should ask for the last 20 done: %v", done)
	}
}

func TestWorkList(t *testing.T) {
	r, _ := newCannedReader(t)
	work, err := r.Work(context.Background(), "b3")
	if err != nil {
		t.Fatal(err)
	}
	if len(work) != 2 || work[0].Title != "Paint the fence" || work[0].State != "working" || !work[0].Idle || work[1].Idle || work[1].StartedAt != 1802160000000 {
		t.Fatalf("bad work: %+v", work)
	}
}

func TestTerminals(t *testing.T) {
	r, srv := newCannedReader(t)
	terms, err := r.Terminals(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(terms) != 2 || terms[0].Handle != "term_1" || terms[0].WorktreePath != "/w/api" || terms[1].Connected {
		t.Fatalf("bad terminals: %+v", terms)
	}
	screen, err := r.TerminalScreen(context.Background(), "term_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(screen.Lines) != 2 || screen.Lines[1] != "line two" || screen.Status != "running" {
		t.Fatalf("bad screen: %+v", screen)
	}
	params := srv.lastRequest()["params"].(map[string]any)
	if params["terminal"] != "term_1" || params["screen"] != true {
		t.Fatalf("bad params: %v", params)
	}
}

func TestItemShowGivesDetailAndLatestComment(t *testing.T) {
	r, srv := newCannedReader(t)
	d, err := r.ItemShow(context.Background(), 25)
	if err != nil {
		t.Fatal(err)
	}
	if params := srv.lastRequest()["params"].(map[string]any); params["item"] != "25" {
		t.Fatalf("the item is named by its number as a string: %v", params)
	}
	if d.Item.Number != 25 || d.Item.Description != "Seeds arrive in March." || d.Item.Status != StatusNeedsYou {
		t.Fatalf("item = %+v", d.Item)
	}
	if c := d.LatestComment(); c != "Latest: waiting for the seeds." {
		t.Fatalf("latest comment = %q", c)
	}
	if len(d.Item.Links) != 2 || d.Item.Links[0].Ref != "https://example.com/garden" {
		t.Fatalf("links = %+v", d.Item.Links)
	}
	if (ItemDetail{}).LatestComment() != "" {
		t.Fatal("no events, no comment")
	}
}

func TestWorkerReadMapsTranscriptToAConversation(t *testing.T) {
	r, srv := newCannedReader(t)
	out, err := r.WorkerRead(context.Background(), "ctx_1", 40)
	if err != nil {
		t.Fatal(err)
	}
	if p := srv.lastRequest()["params"].(map[string]any); p["dispatch"] != "ctx_1" || p["limit"] != float64(40) {
		t.Fatalf("params = %v", p)
	}
	if out.Source != "transcript" || out.Worker != "succeeded" {
		t.Fatalf("out = %+v", out)
	}
	e := out.Conv.Entries
	// Reasoning is dropped; the tool result sets the call's state.
	if len(e) != 3 || e[0].Role != "user" || e[0].Text != "Sketch the garden beds" ||
		e[1].Kind != EntryTool || e[1].Name != "Bash" || e[1].State != "completed" ||
		e[2].Role != "assistant" || e[2].Text != "Done: beds sketched." {
		t.Fatalf("entries = %+v", e)
	}
	term, err := r.WorkerRead(context.Background(), "ctx_2", 40)
	if err != nil || term.Source != "terminal" || len(term.Lines) != 2 || term.Lines[0] != "$ make" {
		t.Fatalf("terminal source = %+v %v", term, err)
	}
}

func TestAgentModelsReadsTheCatalog(t *testing.T) {
	r, srv := newCannedReader(t)
	models, err := r.AgentModels(context.Background(), "claude")
	if err != nil {
		t.Fatal(err)
	}
	req := srv.lastRequest()
	if req["method"] != "agentSession.modelCatalog" {
		t.Fatalf("method = %v", req["method"])
	}
	if p := req["params"].(map[string]any); p["agent"] != "claude" || p["waitForListing"] != true {
		t.Fatalf("params = %v", p)
	}
	if len(models) != 2 || models[0].ID != "claude-opus-5-5" || !models[0].IsDefault || models[0].DefaultEffort != "high" {
		t.Fatalf("models = %+v", models)
	}
	if len(models[0].Efforts) != 2 || models[0].Efforts[1].Value != "high" || models[0].Efforts[1].Label != "High" {
		t.Fatalf("efforts = %+v", models[0].Efforts)
	}
}

func TestBotLaunchAndChatAgent(t *testing.T) {
	r, _ := newCannedReader(t)
	res, err := r.Bots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b := res.Bots[1]
	if b.Launch.Model != "claude-sonnet-5-5" || b.Launch.Options.Effort != "high" {
		t.Fatalf("launch = %+v", b.Launch)
	}
	if b.ChatAgent != "codex" || b.ChatAgentID() != "codex" {
		t.Fatalf("chat agent = %q", b.ChatAgentID())
	}
	if a := res.Bots[0].ChatAgentID(); a != "" {
		t.Fatalf("no agent at all: %q", a)
	}
	if a := (Bot{Agent: "claude"}).ChatAgentID(); a != "claude" {
		t.Fatalf("falls back to agent: %q", a)
	}
}
