package orca

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Edge cases that mutation testing showed were unchecked: limits, retry
// counts, envelope boundaries and the parser's reads near the ends.

func TestRPCErrorNamesTheCodeOnlyWhenThereIsOne(t *testing.T) {
	with := &RPCError{Method: "bots.chats", Code: "not_found", Message: "no such bot"}
	if got := with.Error(); got != "bots.chats: no such bot (not_found)" {
		t.Fatalf("with a code: %q", got)
	}
	without := &RPCError{Method: "bots.chats", Message: "no such bot"}
	if got := without.Error(); got != "bots.chats: no such bot" {
		t.Fatalf("without a code: %q", got)
	}
}

func (s *fakeServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

// Only a transport failure is retried: a success or a runtime rejection is
// final, so a write is never sent twice.
func TestCallSendsEachRequestOnceUnlessTheTransportFails(t *testing.T) {
	for name, reply := range map[string]func(map[string]any) string{
		"success":   func(req map[string]any) string { return okReply(req, `{}`) },
		"rejection": func(map[string]any) string { return `{"id":"x","ok":false,"error":{"code":"bad","message":"no"}}` },
	} {
		srv := newFakeServer(t, reply)
		metaPath := t.TempDir() + "/orca-runtime.json"
		writeMetadata(t, metaPath, srv.path)
		_ = NewClient(metaPath).Call(context.Background(), "agent.send", map[string]any{"id": "c1"}, nil)
		if n := srv.count(); n != 1 {
			t.Errorf("%s: %d requests, want 1", name, n)
		}
	}
}

func TestZeroTimeoutMeansTheDefault(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string { return okReply(req, `{}`) })
	metaPath := t.TempDir() + "/orca-runtime.json"
	writeMetadata(t, metaPath, srv.path)
	c := &Client{MetadataPath: metaPath} // Timeout left at 0
	if err := c.Call(context.Background(), "status.get", nil, nil); err != nil {
		t.Fatalf("a zero timeout should use the default, got %v", err)
	}
}

func TestReadLineAcceptsExactlyTheLimit(t *testing.T) {
	got, err := readLine(strings.NewReader("abc\nnext"), 4)
	if err != nil || string(got) != "abc\n" {
		t.Fatalf("a line of exactly the limit: %q, %v", got, err)
	}
	if _, err := readLine(strings.NewReader("abcd\n"), 4); err == nil {
		t.Fatal("a line one byte past the limit was accepted")
	}
}

func TestByteSizeSwitchesToMiBAtOneMiB(t *testing.T) {
	for n, want := range map[int]string{1<<20 - 1: "1048575 bytes", 1 << 20: "1 MiB", 32 << 20: "32 MiB"} {
		if got := byteSize(n); got != want {
			t.Errorf("byteSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestResolveBinaryTakesOnlyAnAbsoluteExistingOverride(t *testing.T) {
	look := func(string) (string, error) { return "/usr/local/bin/orca", nil }
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	if got := resolveBinary("bin/orca", look, all); got != "/usr/local/bin/orca" {
		t.Fatalf("a relative override was used: %q", got)
	}
	if got := resolveBinary("/missing/orca", look, none); got != "/usr/local/bin/orca" {
		t.Fatalf("a missing override was used: %q", got)
	}
}

// A limit of zero or less, or no statuses, means "no flag": the CLI
// rejects an empty --status and treats --limit 0 as "nothing".
func TestCLIArgsLeaveOutEmptyLimitsAndStatuses(t *testing.T) {
	cases := []struct {
		method string
		params map[string]any
		want   string
	}{
		{"agent.read", map[string]any{"id": "c1", "limit": 0}, "agent read --id c1 --json"},
		{"agent.read", map[string]any{"id": "c1", "limit": -3}, "agent read --id c1 --json"},
		{"agent.read", map[string]any{"id": "c1", "limit": 1}, "agent read --id c1 --limit 1 --json"},
		{"bots.items.list", map[string]any{"botId": "b", "statuses": []string{}, "limit": 0}, "bot item list --bot b --json"},
		{"bots.items.list", map[string]any{"botId": "b", "limit": -1}, "bot item list --bot b --json"},
		{"orchestration.workerRead", map[string]any{"dispatch": "d", "limit": 0}, "orchestration worker-read --dispatch d --json"},
		{"orchestration.workerRead", map[string]any{"dispatch": "d", "limit": -1}, "orchestration worker-read --dispatch d --json"},
	}
	for _, c := range cases {
		args, err := cliArgs(c.method, c.params)
		if got := strings.Join(args, " "); err != nil || got != c.want {
			t.Errorf("%s %v: %q, %v; want %q", c.method, c.params, got, err, c.want)
		}
	}
}

// The item's question is added only for a decision that exists.
func TestAnswerItemNamesTheQuestionOnlyForAValidDecision(t *testing.T) {
	q := &Question{Decisions: []Decision{{Question: "Which color?"}}}
	cases := []struct {
		name     string
		question *Question
		decision int
	}{
		{"no question", nil, 0},
		{"negative decision", q, -1},
		{"decision past the end", q, 1},
	}
	for _, c := range cases {
		run := &fakeRunner{replies: map[string]string{"agent send --id=c-home --text=#21 → Teal --json": envelope(`{}`)}}
		item := Item{Number: 21, Chat: &ChatRef{ID: "c-home"}, Question: c.question}
		if err := (&CLIWriter{Runner: run}).AnswerItem(context.Background(), item, c.decision, "Teal"); err != nil {
			t.Errorf("%s: %v (sent %v)", c.name, err, run.calls)
		}
	}
}

func TestLatestCommentSkipsNewerEventsThatAreNotComments(t *testing.T) {
	ev := func(kind, text string) ItemEvent {
		e := ItemEvent{Kind: kind}
		e.Data.Text = text
		return e
	}
	d := ItemDetail{Events: []ItemEvent{
		ev("commented", "the only comment"),
		ev("status", "not a comment"),
		ev("commented", ""), // an empty comment
	}}
	if got := d.LatestComment(); got != "the only comment" {
		t.Fatalf("LatestComment = %q", got)
	}
}

// scriptedCaller answers calls in order and keeps their params.
type scriptedCaller struct {
	replies []string
	params  []map[string]any
}

func (s *scriptedCaller) call(_ context.Context, _ string, params map[string]any, out any) error {
	s.params = append(s.params, params)
	reply := s.replies[min(len(s.params), len(s.replies))-1]
	return json.Unmarshal([]byte(reply), out)
}

func TestReadsSendNoLimitForZero(t *testing.T) {
	c := &scriptedCaller{replies: []string{`{}`}}
	if _, err := getAgentRead(context.Background(), c, "c1", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := getWorkerRead(context.Background(), c, "d1", 0); err != nil {
		t.Fatal(err)
	}
	for _, p := range c.params {
		if _, ok := p["limit"]; ok {
			t.Fatalf("limit 0 was sent: %v", p)
		}
	}
}

func TestModelListingIsAskedAgainOnlyWhileInProgress(t *testing.T) {
	const models = `{"models":[{"id":"m1"}]}`
	const busy = `{"listingInProgress":true}`
	cases := []struct {
		name    string
		replies []string
		calls   int
		ok      bool
	}{
		{"ready", []string{models}, 1, true},
		{"ready on the second ask", []string{busy, models}, 2, true},
		{"wait expired", []string{`{"listingInProgress":true,"waitExpired":true}`}, 1, false},
		{"never ready", []string{busy}, 5, false},
	}
	for _, c := range cases {
		sc := &scriptedCaller{replies: c.replies}
		ms, err := getAgentModels(context.Background(), sc, "claude")
		if len(sc.params) != c.calls || (err == nil) != c.ok {
			t.Errorf("%s: %d calls, err %v; want %d calls, ok %v", c.name, len(sc.params), err, c.calls, c.ok)
		}
		if c.ok && (len(ms) != 1 || ms[0].ID != "m1") {
			t.Errorf("%s: models %+v", c.name, ms)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "still in progress")) {
			t.Errorf("%s: error %v, want it to say the listing is still in progress", c.name, err)
		}
	}
	// A cancelled context stops asking.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sc := &scriptedCaller{replies: []string{busy}}
	if _, err := getAgentModels(ctx, sc, "claude"); err == nil || len(sc.params) != 1 {
		t.Fatalf("cancelled: %d calls, err %v", len(sc.params), err)
	}
}

func TestDatedAtHoldsAChatWithAnUnsettledWorker(t *testing.T) {
	now := time.UnixMilli(1_797_650_000_000)
	ms := now.UnixMilli()
	day := int64(24 * time.Hour / time.Millisecond)
	old := func(id string, w ChatTreeWorker) ChatTreeChat {
		return ChatTreeChat{ChatID: id, Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: ms - 3*day, Finished: []ChatTreeWorker{w}}
	}
	tree := []ChatTreeChat{
		old("settled-1", ChatTreeWorker{SettledAt: ms - 2*day}),
		old("settled-2", ChatTreeWorker{SettledAt: ms - 2*day}),
		old("no-time", ChatTreeWorker{}), // finished, settle time unknown
	}
	recent, older := ListedChats(tree, now)
	if got := ids(older); !equal(got, []string{"settled-1", "settled-2"}) {
		t.Fatalf("older = %v", got)
	}
	if got := ids(recent); !equal(got, []string{"no-time"}) {
		t.Fatalf("recent = %v", got)
	}
}

func TestListedChatsFoldsAtExactlyADayAndKeepsTiesInOrder(t *testing.T) {
	now := time.UnixMilli(1_797_650_000_000)
	ms := now.UnixMilli()
	day := int64(24 * time.Hour / time.Millisecond)
	tree := []ChatTreeChat{
		{ChatID: "tie-a", Origin: "side", Live: "idle", LastActiveAt: ms - 10},
		{ChatID: "tie-b", Origin: "side", Live: "idle", LastActiveAt: ms - 10},
		{ChatID: "tie-c", Origin: "side", Live: "idle", LastActiveAt: ms - 10},
		{ChatID: "day-1", Origin: "side", Live: "idle", LastActiveAt: ms - day},
		{ChatID: "day-2", Origin: "side", Live: "idle", LastActiveAt: ms - day},
	}
	recent, older := ListedChats(tree, now)
	if got := ids(recent); !reflect.DeepEqual(got, []string{"tie-a", "tie-b", "tie-c"}) {
		t.Fatalf("recent = %v (ties must keep the runtime order)", got)
	}
	if got := ids(older); !reflect.DeepEqual(got, []string{"day-1", "day-2"}) {
		t.Fatalf("older = %v (a chat exactly a day old folds)", got)
	}
}

const mailHead = "──── From: W (w_1) (worker_done) ────"

func TestParseMailNeverReadsPastTheEnd(t *testing.T) {
	for name, text := range map[string]string{
		"header only":               mailHead,
		"header and subject":        mailHead + "\nSubject: s",
		"a note and nothing else":   mailHead + "\nSubject: s\n" + mailNotes[0],
		"no rule after the body":    mailHead + "\nSubject: s\nbody",
		"rule inside an open fence": mailHead + "\nSubject: s\n```x]\n" + rule,
	} {
		if mails, ok := ParseMail(text); ok {
			t.Errorf("%s: parsed as %d mail(s)", name, len(mails))
		}
	}
}

func TestParseMailEmptyBodyAndNotes(t *testing.T) {
	action := "[Supported action: orca orchestration reply --id m1]"
	mails, ok := ParseMail(mailHead + "\nSubject: s\n" + mailNotes[1] + "\n" + action + "\n" + rule)
	if !ok || len(mails) != 1 {
		t.Fatalf("ParseMail = %d, %v", len(mails), ok)
	}
	m := mails[0]
	if m.Body != "" || !reflect.DeepEqual(m.Details, []string{mailNotes[1], action}) {
		t.Fatalf("body %q details %q", m.Body, m.Details)
	}
}

func TestParseMailDetailsAreExactlyTheMetadata(t *testing.T) {
	text := workerDone("S", "\n\nThe body.\n")
	mails, ok := ParseMail(text)
	if !ok {
		t.Fatal("not parsed")
	}
	lines := strings.Split(text, "\n")
	want := []string{lines[len(lines)-7], lines[len(lines)-6], lines[len(lines)-5], agentFooter}
	if m := mails[0]; m.Body != "The body." || !reflect.DeepEqual(m.Details, want) {
		t.Fatalf("body %q\ndetails %q\nwant    %q", m.Body, m.Details, want)
	}
}

// A mail can end at its rule, with no footer after it.
func TestParseMailEndingAtTheRule(t *testing.T) {
	full := workerDone("S", "The body.")
	cut := full[:strings.Index(full, rule)+len(rule)]
	cases := map[string]struct {
		text, body string
		details    int
	}{
		"payload, action and item": {cut, "The body.", 3},
		"for your information":     {mailHead + "\nSubject: s\nThe body.\n" + mailFYI + "\n" + rule, "The body.", 1},
		"only a payload":           {mailHead + "\nSubject: s\n" + `[Payload: {"a":1}]` + "\n" + rule, "", 1},
		"item, then a blank line":  {mailHead + "\nSubject: s\nThe body.\n" + mailItem + "7.]\n\n" + rule, "The body.", 1},
	}
	for name, c := range cases {
		mails, ok := ParseMail(c.text)
		if !ok {
			t.Errorf("%s: not parsed", name)
			continue
		}
		if m := mails[0]; m.Body != c.body || len(m.Details) != c.details {
			t.Errorf("%s: body %q details %q", name, m.Body, m.Details)
		}
	}
}

// A payload line without its closing bracket is not a payload: it stays
// in the body, where the owner sees it.
func TestParseMailUnclosedPayloadStaysInTheBody(t *testing.T) {
	body := "Look:\n[Payload: {\n\"a\":1}"
	mails, ok := ParseMail(mailHead + "\nSubject: s\n" + body + "\n" + rule)
	if !ok || mails[0].Body != body || len(mails[0].Details) != 0 {
		t.Fatalf("ok %v mails %+v", ok, mails)
	}
}
