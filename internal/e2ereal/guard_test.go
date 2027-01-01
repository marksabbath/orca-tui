package e2ereal

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/marksabbath/orca-tui/internal/orca"
)

func TestOnlyListedReadMethodsPass(t *testing.T) {
	for _, m := range []string{"status.get", "bots.list", "agent.read", "bots.chatTree", "worktree.show"} {
		if err := AllowedMethod(m); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
	for _, m := range []string{"agent.send", "agentSession.conversationCommand", "bots.items.owner.comment", "bots.set", "terminal.send", "terminal.create", "", "status.get.x"} {
		if AllowedMethod(m) == nil {
			t.Errorf("%q must be refused", m)
		}
	}
}

func TestOnlyListedReadCommandsPass(t *testing.T) {
	ok := [][]string{
		{"status", "--json"},
		{"bot", "list", "--json"},
		{"bot", "chats", "--bot", "b1", "--json"},
		{"agent", "read", "--id", "c1", "--limit", "20", "--json"},
		{"bot", "item", "list", "--bot", "b1", "--status", "done", "--json"},
		{"bot", "item", "show", "12", "--json"},
		{"terminal", "read", "--terminal", "t1", "--screen", "--json"},
		{"worktree", "show", "--worktree", "folder:w", "--json"},
	}
	for _, a := range ok {
		if err := AllowedCommand(a); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	bad := [][]string{
		{"agent", "send", "--id=c1", "--text=hi", "--json"},
		{"bot", "set", "--bot", "x", "--model", "m", "--json"},
		{"terminal", "send", "--terminal", "t", "--text=ls", "--enter", "--json"},
		{"terminal", "create", "--json"},
		{"orchestration", "send", "--json"},
		{"bot", "list"},                               // no --json
		{"bot", "list", "--json", "--text", "x"},      // unknown flag
		{"agent", "read", "--id", "c", "--json", "x"}, // stray argument
		{"bot", "item", "show", "12; rm", "--json"},   // not a number
		{"agent", "read", "--id", "--json"},           // flag without its value
		{},
	}
	for _, a := range bad {
		if AllowedCommand(a) == nil {
			t.Errorf("%q must be refused", a)
		}
	}
}

type recorder struct{ calls [][]string }

func (r *recorder) Run(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, args)
	return []byte(`{"ok":true,"result":{}}`), nil
}

func TestRunnerRefusesBeforeRunning(t *testing.T) {
	rec := &recorder{}
	r := &Runner{Next: rec}
	if _, err := r.Run(context.Background(), "agent", "send", "--id=c", "--text=x", "--json"); err == nil {
		t.Fatal("a write must be refused")
	}
	if len(rec.calls) != 0 {
		t.Fatal("a refused command must never run")
	}
	out, err := r.Run(context.Background(), "bot", "list", "--json")
	if err != nil || len(rec.calls) != 1 || string(out) == "" {
		t.Fatalf("an allowed read runs: %v %q", err, rec.calls)
	}
	if string(r.Last()) != `{"ok":true,"result":{}}` {
		t.Fatal("the last output is kept for the shape check")
	}
}

func TestCallerRefusesBeforeConnecting(t *testing.T) {
	c := &Caller{Client: orca.NewClient("/nonexistent/orca-runtime.json")}
	_, err := c.Call(context.Background(), "bots.items.owner.comment", nil)
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("want ErrNotAllowed, got %v", err)
	}
}

type shapeFixture struct {
	Bots []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Age  int    `json:"age"`
	} `json:"bots"`
	NeedsYou map[string]int `json:"needsYou"`
	Tail     []string       `json:"tail"`
	Ref      *struct {
		ID string `json:"id"`
	} `json:"ref"`
	Skip string `json:"-"`
}

func TestShapeKeepsOnlyPathsAndKinds(t *testing.T) {
	raw := `{"bots":[{"id":"b-SECRET","name":"Atlas","age":3,"extra":{"x":1}},{"id":"b2","name":null}],
		"needsYou":{"b-SECRET":2},"tail":["line"],"ref":null,"unknown":"v"}`
	s, err := Shape(reflect.TypeFor[shapeFixture](), []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := Shapes{
		"bots":        {"array": true},
		"bots[]":      {"object": true},
		"bots[].id":   {"string": true},
		"bots[].name": {"string": true, "null": true},
		"bots[].age":  {"number": true},
		"needsYou":    {"object": true},
		"needsYou.*":  {"number": true},
		"tail":        {"array": true},
		"tail[]":      {"string": true},
		"ref":         {"null": true},
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("shape:\n%v\nwant\n%v", s, want)
	}
	for path := range s {
		if strings.Contains(path, "SECRET") || strings.Contains(path, "extra") || strings.Contains(path, "unknown") {
			t.Fatalf("a value or an undeclared field leaked into the paths: %q", path)
		}
	}
}

func TestCompareReportsKindsAndMissingFieldsWithoutValues(t *testing.T) {
	real, _ := Shape(reflect.TypeFor[shapeFixture](), []byte(`{"bots":[{"id":7,"age":1}],"needsYou":{}}`))
	fake, _ := Shape(reflect.TypeFor[shapeFixture](), []byte(`{"bots":[{"id":"b1","name":"n","age":2}],"needsYou":{"b1":1},"tail":[]}`))
	got := Compare("bots.list", real, fake, []string{"bots", "bots[].id", "bots[].name", "needsYou.*", "tail[]"})
	joined := strings.Join(got, "\n")
	for _, w := range []string{
		"bots.list bots[].id: the runtime sends number, the fake sends string",
		"bots.list bots[].name: missing from the runtime's reply",
	} {
		if !strings.Contains(joined, w) {
			t.Errorf("missing %q in:\n%s", w, joined)
		}
	}
	// needsYou is empty and tail absent in the real reply: nothing to say
	// about their elements.
	if strings.Contains(joined, "needsYou.*") || strings.Contains(joined, "tail") {
		t.Errorf("an empty container is not a missing field:\n%s", joined)
	}
	if strings.Contains(joined, "b1") || strings.Contains(joined, `"n"`) {
		t.Fatalf("a value leaked: %s", joined)
	}
}

func TestCompareFlagsAFakeThatLacksARequiredField(t *testing.T) {
	real, _ := Shape(reflect.TypeFor[shapeFixture](), []byte(`{"bots":[{"id":"x","name":"y"}]}`))
	fake, _ := Shape(reflect.TypeFor[shapeFixture](), []byte(`{"bots":[{"id":"b1"}]}`))
	got := strings.Join(Compare("bots.list", real, fake, []string{"bots[].name"}), "\n")
	if !strings.Contains(got, "bots.list bots[].name: missing from the fake's reply") {
		t.Fatalf("got:\n%s", got)
	}
}
