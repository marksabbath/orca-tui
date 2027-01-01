package orca

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fakeRunner records CLI invocations and answers from a table keyed by the
// joined argument list. It never executes anything.
type fakeRunner struct {
	calls   [][]string
	replies map[string]string
	err     error
}

func (f *fakeRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}
	key := strings.Join(args, " ")
	if out, ok := f.replies[key]; ok {
		return []byte(out), nil
	}
	return []byte(`{"ok":false,"error":{"message":"unexpected: ` + key + `"}}`), nil
}

func envelope(result string) string { return `{"id":"x","ok":true,"result":` + result + `}` }

func TestCLIReaderBuildsCommandsAndParsesEnvelope(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"bot list --json":                                              envelope(cannedResults["bots.list"]),
		"bot chats --bot b2 --json":                                    envelope(cannedResults["bots.chats"]),
		"agent read --id c1 --limit 20 --json":                         envelope(cannedResults["agent.read"]),
		"agent list --json":                                            envelope(cannedResults["agent.list"]),
		"bot item list --bot b2 --json":                                envelope(cannedResults["bots.items.list"]),
		"bot item list --bot b2 --status done --limit 20 --json":       envelope(cannedResults["bots.items.list/done"]),
		"bot work list --bot b2 --json":                                envelope(cannedResults["bots.work.list"]),
		"terminal list --json":                                         envelope(cannedResults["terminal.list"]),
		"terminal read --terminal term_1 --screen --json":              envelope(cannedResults["terminal.read"]),
		"status --json":                                                envelope(cannedResults["status.get"]),
		"bot item show 25 --json":                                      envelope(cannedResults["bots.items.show"]),
		"orchestration worker-read --dispatch ctx_1 --limit 40 --json": envelope(cannedResults["orchestration.workerRead"]),
		"agent models --agent claude --json":                           envelope(cannedResults["agentSession.modelCatalog"]),
	}}
	r := &CLIReader{Runner: run}
	ctx := context.Background()

	if bots, err := r.Bots(ctx); err != nil || len(bots.Bots) != 2 {
		t.Fatalf("bots: %+v %v", bots, err)
	}
	if chats, err := r.Chats(ctx, "b2"); err != nil || len(chats) != 2 || !chats[0].Home {
		t.Fatalf("chats: %+v %v", chats, err)
	}
	if conv, err := r.AgentRead(ctx, "c1", 20); err != nil || len(conv.Entries) != 4 {
		t.Fatalf("agent read: %+v %v", conv, err)
	}
	if st, err := r.AgentStates(ctx); err != nil || st["c-home-2"] != "working" {
		t.Fatalf("agent states: %v %v", st, err)
	}
	if items, err := r.Items(ctx, "b2"); err != nil || items.Items[3].Status != StatusWorking || len(items.Items) != 5 {
		t.Fatalf("items: %+v %v", items, err)
	}
	if work, err := r.Work(ctx, "b2"); err != nil || len(work) != 2 {
		t.Fatalf("work: %+v %v", work, err)
	}
	if terms, err := r.Terminals(ctx); err != nil || len(terms) != 2 {
		t.Fatalf("terminals: %+v %v", terms, err)
	}
	if scr, err := r.TerminalScreen(ctx, "term_1"); err != nil || len(scr.Lines) != 2 {
		t.Fatalf("screen: %+v %v", scr, err)
	}
	if st, err := r.Status(ctx); err != nil || st.RuntimeID != "rt-1" {
		t.Fatalf("status: %+v %v", st, err)
	}
	if d, err := r.ItemShow(ctx, 25); err != nil || d.Item.Number != 25 {
		t.Fatalf("item show: %+v %v", d, err)
	}
	if w, err := r.WorkerRead(ctx, "ctx_1", 40); err != nil || len(w.Conv.Entries) != 3 {
		t.Fatalf("worker read: %+v %v", w, err)
	}
	if ms, err := r.AgentModels(ctx, "claude"); err != nil || len(ms) != 2 {
		t.Fatalf("agent models: %+v %v", ms, err)
	}
}

func TestCLIReaderSurfacesRunnerErrors(t *testing.T) {
	r := &CLIReader{Runner: &fakeRunner{err: errors.New("orca: not found")}}
	if _, err := r.Bots(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

type stubReader struct {
	Reader
	botsErr error
	bots    BotsResult
	calls   int
}

func (s *stubReader) Bots(ctx context.Context) (BotsResult, error) {
	s.calls++
	return s.bots, s.botsErr
}

func TestFallbackReaderUsesSecondaryWhenPrimaryFails(t *testing.T) {
	primary := &stubReader{botsErr: errors.New("connect: refused")}
	secondary := &stubReader{bots: BotsResult{Bots: []Bot{{ID: "from-cli"}}}}
	f := &FallbackReader{Primary: primary, Secondary: secondary}
	res, err := f.Bots(context.Background())
	if err != nil || len(res.Bots) != 1 || res.Bots[0].ID != "from-cli" {
		t.Fatalf("fallback failed: %+v %v", res, err)
	}
	if !f.UsingFallback() {
		t.Fatal("fallback flag should be set after a primary failure")
	}
}

func TestFallbackReaderPrefersPrimaryAndDoesNotFallBackOnRPCErrors(t *testing.T) {
	primary := &stubReader{botsErr: &RPCError{Message: "bad params"}}
	secondary := &stubReader{}
	f := &FallbackReader{Primary: primary, Secondary: secondary}
	if _, err := f.Bots(context.Background()); err == nil {
		t.Fatal("rpc error should surface")
	}
	if secondary.calls != 0 {
		t.Fatal("an RPC rejection is not a transport failure; CLI must not be tried")
	}
}

func TestCLIWriterSendsMessageThroughAgentSend(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"agent send --id=c1 --text=hello there --json": envelope(`{"accepted":true}`),
	}}
	w := &CLIWriter{Runner: run}
	if err := w.SendMessage(context.Background(), "c1", "hello there"); err != nil {
		t.Fatal(err)
	}
	want := []string{"agent", "send", "--id=c1", "--text=hello there", "--json"}
	if !reflect.DeepEqual(run.calls[0], want) {
		t.Fatalf("args = %q, want %q", run.calls[0], want)
	}
}

func TestCLIWriterAnswersNeedsYouInTheItemChat(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"agent send --id=c-home --text=#21 → Which color?: Teal --json": envelope(`{}`),
	}}
	w := &CLIWriter{Runner: run}
	item := Item{Number: 21, Chat: &ChatRef{ID: "c-home"}, Question: &Question{Decisions: []Decision{{Question: "Which color?"}}}}
	if err := w.AnswerItem(context.Background(), item, 0, "Teal"); err != nil {
		t.Fatal(err)
	}
}

func TestCLIWriterAnswerNeedsAChat(t *testing.T) {
	w := &CLIWriter{Runner: &fakeRunner{}}
	if err := w.AnswerItem(context.Background(), Item{Number: 1}, 0, "x"); err == nil {
		t.Fatal("want error for item without chat")
	}
}

func TestCLIWriterReportsRejectedWrites(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{}}
	w := &CLIWriter{Runner: run}
	if err := w.SendMessage(context.Background(), "c1", "x"); err == nil {
		t.Fatal("ok:false must be an error")
	}
}

func TestCLIWriterTerminalSend(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"terminal send --terminal term_1 --text=ls --enter --json": envelope(`{}`),
	}}
	w := &CLIWriter{Runner: run}
	if err := w.TerminalSend(context.Background(), "term_1", "ls", true); err != nil {
		t.Fatal(err)
	}
}

// The text is one argv element (no shell), joined to the flag with `=` so a
// line starting with `--` is not read as another flag by the CLI's parser.
func TestCLIWriterTerminalSendPassesTextVerbatim(t *testing.T) {
	line := `echo "it's $HOME" --json`
	run := &fakeRunner{replies: map[string]string{
		"terminal send --terminal term_1 --text=" + line + " --enter --json": envelope(`{}`),
	}}
	w := &CLIWriter{Runner: run}
	if err := w.TerminalSend(context.Background(), "term_1", line, true); err != nil {
		t.Fatal(err)
	}
	want := []string{"terminal", "send", "--terminal", "term_1", "--text=" + line, "--enter", "--json"}
	if !reflect.DeepEqual(run.calls[0], want) {
		t.Fatalf("args = %q, want %q", run.calls[0], want)
	}
}

// Ctrl+C is the ETX byte written verbatim (no --enter), which the CLI notes
// document as passing control bytes through to the PTY.
func TestCLIWriterTerminalInterruptSendsETX(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"terminal send --terminal term_1 --text=\x03 --json": envelope(`{}`),
	}}
	w := &CLIWriter{Runner: run}
	if err := w.TerminalInterrupt(context.Background(), "term_1"); err != nil {
		t.Fatal(err)
	}
	want := []string{"terminal", "send", "--terminal", "term_1", "--text=\x03", "--json"}
	if !reflect.DeepEqual(run.calls[0], want) {
		t.Fatalf("args = %q, want %q", run.calls[0], want)
	}
}

func TestBotWorkspaceSelector(t *testing.T) {
	if got := (Bot{FolderWorkspaceID: "f-1"}).WorkspaceSelector(); got != "folder:f-1" {
		t.Fatalf("selector = %q", got)
	}
	if got := (Bot{}).WorkspaceSelector(); got != "" {
		t.Fatalf("no workspace should give an empty selector, got %q", got)
	}
}

func TestCLIWriterBotSet(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"bot set --bot Pluto --model claude-opus-5-5 --effort high --json": envelope(`{"bot":{"id":"b1","name":"Pluto","agent":"claude","launch":{"model":"claude-opus-5-5","options":{"effort":"high"}}}}`),
		"bot set --bot Pluto --model claude-haiku-4-5 --json":              envelope(`{"bot":{"id":"b1","name":"Pluto","launch":{"model":"claude-haiku-4-5"}}}`),
	}}
	w := &CLIWriter{Runner: run}
	ctx := context.Background()
	b, err := w.BotSet(ctx, "Pluto", "claude-opus-5-5", "high")
	if err != nil || b.Launch.Model != "claude-opus-5-5" || b.Launch.Options.Effort != "high" {
		t.Fatalf("bot = %+v, err = %v", b, err)
	}
	want := []string{"bot", "set", "--bot", "Pluto", "--model", "claude-opus-5-5", "--effort", "high", "--json"}
	if !reflect.DeepEqual(run.calls[0], want) {
		t.Fatalf("args = %q, want %q", run.calls[0], want)
	}
	// No effort: the flag is left out (the bot keeps its current one).
	if b, err := w.BotSet(ctx, "Pluto", "claude-haiku-4-5", ""); err != nil || b.Launch.Model != "claude-haiku-4-5" {
		t.Fatalf("no effort: %+v %v", b, err)
	}
	// Refusals surface; nothing runs without a bot or a model.
	if _, err := w.BotSet(ctx, "Pluto", "nope", ""); err == nil {
		t.Fatal("ok:false must be an error")
	}
	n := len(run.calls)
	if _, err := w.BotSet(ctx, "", "claude-opus-5-5", ""); err == nil || len(run.calls) != n {
		t.Fatal("no bot: refuse before running")
	}
	if _, err := w.BotSet(ctx, "Pluto", "", ""); err == nil || len(run.calls) != n {
		t.Fatal("no model: refuse before running")
	}
}
