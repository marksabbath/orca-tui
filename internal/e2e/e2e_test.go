package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marksabbath/orca-tui/internal/fakeorca"
	"github.com/marksabbath/orca-tui/internal/orca"
)

// fixture is invented data: three bots, a few chats, one Needs you item, a
// worker, a terminal and a model catalog.
func fixture() fakeorca.Fixture {
	tab := true
	hourAgo := now.Add(-time.Hour).UnixMilli()
	atlas := orca.Bot{ID: "b-atlas", Name: "Atlas", Agent: "claude", ChatSessionID: "c-atlas-home", FolderWorkspaceID: "ws-atlas"}
	atlas.Launch.Model = "model-large"
	needs := orca.Item{Number: 12, Title: "Pick a launch date", Status: orca.StatusNeedsYou,
		Chat: &orca.ChatRef{ID: "c-atlas-home", Kind: "home"},
		Question: &orca.Question{EventID: "e7", Gist: "Pick a launch date?", Decisions: []orca.Decision{{
			Question: "Which day ships?", Replies: []orca.Reply{{Label: "Friday", Recommended: true}, {Label: "Monday"}}}}}}
	return fakeorca.Fixture{
		Bots: []orca.Bot{
			atlas,
			{ID: "b-beacon", Name: "Beacon", Agent: "claude", ChatSessionID: "c-beacon-home"},
			{ID: "b-cobalt", Name: "Cobalt", Agent: "codex", ChatSessionID: "c-cobalt-home"},
		},
		NeedsYou: map[string]int{"b-atlas": 1},
		Chats: map[string][]orca.Chat{
			"b-atlas":  {{ID: "c-atlas-home", Title: "Home", Home: true}, {ID: "c-atlas-notes", Title: "Release notes", LastActivityAt: hourAgo}},
			"b-beacon": {{ID: "c-beacon-home", Title: "Home", Home: true}, {ID: "c-beacon-garden", Title: "Garden plan", LastActivityAt: hourAgo}},
			"b-cobalt": {{ID: "c-cobalt-home", Title: "Home", Home: true}},
		},
		Trees: map[string][]orca.ChatTreeChat{
			"b-atlas": {{ChatID: "c-atlas-home", Origin: "home", Live: "idle"},
				{ChatID: "c-atlas-notes", Title: "Release notes", Origin: "side", Live: "idle", Tab: &tab, LastActiveAt: hourAgo}},
			"b-beacon": {{ChatID: "c-beacon-home", Origin: "home", Live: "idle"},
				{ChatID: "c-beacon-garden", Title: "Garden plan", Origin: "side", Live: "idle", Tab: &tab, LastActiveAt: hourAgo}},
			"b-cobalt": {{ChatID: "c-cobalt-home", Origin: "home", Live: "idle"}},
		},
		Convs: map[string]orca.Conversation{
			"c-atlas-home": {OrcaSessionID: "c-atlas-home", State: "idle", Entries: []orca.Entry{
				{Kind: "message", Role: "user", Text: "What is left for the launch?"},
				{Kind: "tool", Name: "Read", State: "completed"},
				{Kind: "message", Role: "assistant", Text: "Morning summary is ready. One decision waits on you: #12."},
			}},
			"c-atlas-notes": {OrcaSessionID: "c-atlas-notes", State: "idle", Entries: []orca.Entry{
				{Kind: "message", Role: "assistant", Text: "Notes drafted for version 2.1."},
			}},
			"c-beacon-home": {OrcaSessionID: "c-beacon-home", State: "idle", Entries: []orca.Entry{
				{Kind: "message", Role: "assistant", Text: "Beacon is standing by."},
			}},
			"c-beacon-garden": {OrcaSessionID: "c-beacon-garden", State: "idle", Entries: []orca.Entry{
				{Kind: "message", Role: "user", Text: "Plan the tomato beds"},
				{Kind: "message", Role: "assistant", Text: "Tomatoes go in the south bed."},
			}},
			"c-cobalt-home": {OrcaSessionID: "c-cobalt-home", State: "idle"},
		},
		States: map[string]string{"c-atlas-home": "idle", "c-beacon-home": "idle", "c-cobalt-home": "idle"},
		Items: map[string][]orca.Item{
			"b-atlas": {needs,
				{Number: 13, Title: "Draft the changelog", Status: orca.StatusWorking},
				{Number: 4, Title: "Old cleanup", Status: orca.StatusDone}},
		},
		Details: map[int]orca.ItemDetail{12: {Item: needs}},
		Work: map[string][]orca.Work{
			"b-atlas": {{ID: "w-1", Title: "changelog worker", State: "working", DispatchID: "ctx_w1", StartedAt: now.Add(-5 * time.Minute).UnixMilli()}},
		},
		Terminals: []orca.Terminal{{Handle: "term_build", Title: "build shell", Connected: true}},
		Screens:   map[string][]string{"term_build": {"$ make", "ok"}},
		Models: map[string][]orca.ModelInfo{"claude": {
			{ID: "model-large", Label: "Large", Efforts: []orca.Effort{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}},
			{ID: "model-small", Label: "Small"},
		}},
		Workers: map[string][]string{"ctx_w1": {"writing the changelog"}},
	}
}

func TestStartAndFirstPaint(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	for _, s := range []string{"BOTS", "Atlas", "Beacon", "Cobalt", "ATLAS · HOME", "Morning summary is ready",
		"HOME · ATLAS", "Pick a launch date", "Release notes", "changelog worker"} {
		h.expect(s)
	}
	if got := len(h.screen()); got != h.h {
		t.Fatalf("frame has %d rows, want %d", got, h.h)
	}
	for _, m := range []string{"bots.list", "agent.list", "bots.chatTree", "agent.read", "bots.items.list", "bots.work.list"} {
		if h.rt.Count(m) == 0 {
			t.Errorf("%s was never called", m)
		}
	}
	if h.rt.BadTokens() != 0 {
		t.Fatal("a request came with the wrong token")
	}
	if c := h.cli.Calls(); len(c) != 0 {
		t.Fatalf("the CLI must not run while the socket works: %q", c)
	}
	if strings.Contains(h.raw(), fakeorca.Token) {
		t.Fatal("the token is on screen")
	}
}

func TestPickABotAndAChat(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	x, y := h.mustFind("Garden plan")
	h.click(x, y)
	h.keys("enter")
	h.expect("BEACON · GARDEN PLAN")
	h.expect("Tomatoes go in the south bed.")
	h.expect("HOME · BEACON")
	read := false
	for _, c := range h.rt.Calls() {
		if c.Method == "agent.read" && c.Params["id"] == "c-beacon-garden" {
			read = true
		}
	}
	if !read {
		t.Fatal("agent.read was not called for the chosen chat")
	}
	// Keyboard: up one row is Beacon's Home.
	h.keys("k", "enter")
	h.expect("BEACON · HOME")
	h.expect("Beacon is standing by.")
}

func TestSendAMessageAndGetItBackOnFailure(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.keys("i", "ship it today", "enter")
	if got := h.lastWrite(); got != "agent send --id=c-atlas-home --text=ship it today --json" {
		t.Fatalf("write = %q", got)
	}
	h.expect("message sent")

	h.cli.SetFail("agent send", errors.New("orca agent send: exit status 1"))
	h.keys("second try", "enter") // still in INSERT after a send
	h.expect("write failed")
	_, y := h.mustFind("› second try")
	if !strings.Contains(h.row(y), "second try") {
		t.Fatal("the failed text should be back in the input")
	}
	if n := len(h.cli.Writes()); n != 2 {
		t.Fatalf("%d writes: a failed send must not be retried", n)
	}
}

func TestAnswerANeedsYouItem(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.keys("r", "1")
	h.expect("CONFIRM")
	h.expect("Answer #12 with “Friday”?")
	h.keys("n")
	if len(h.cli.Writes()) != 0 {
		t.Fatal("n must send nothing")
	}
	h.keys("1", "y")
	want := "agent send --id=c-atlas-home --text=#12 → Which day ships?: Friday --json"
	if got := h.lastWrite(); got != want {
		t.Fatalf("write = %q, want %q", got, want)
	}
	h.expect("answer sent")
}

// insertColumn is where the INSERT badge shows: the focused chat pane.
func insertColumn(h *harness) int {
	h.t.Helper()
	h.keys("i")
	x, _ := h.mustFind("INSERT")
	h.keys("esc")
	return x
}

func TestSplitMoveFocusWithArrowsAndClose(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.keys("ctrl+b", "%")
	h.expect("OPEN IN PANE")
	h.keys("garden", "enter")
	lx, _ := h.mustFind("ATLAS · HOME")
	rx, _ := h.mustFind("BEACON · GARDEN PLAN")
	if rx <= lx {
		t.Fatalf("the new pane should be on the right (%d vs %d)", rx, lx)
	}
	if x := insertColumn(h); x < rx {
		t.Fatalf("focus should be on the new right pane, INSERT at %d", x)
	}
	h.keys("left")
	if x := insertColumn(h); x > rx {
		t.Fatalf("← should focus the left pane, INSERT at %d", x)
	}
	h.keys("right")
	if x := insertColumn(h); x < rx {
		t.Fatalf("→ should focus the right pane again, INSERT at %d", x)
	}
	h.keys("ctrl+b", "x")
	h.expectNot("BEACON · GARDEN PLAN")
	h.expect("ATLAS · HOME")
}

func TestCopyAndPaste(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	x, y := h.mustFind("Morning summary")
	h.drag(x, y, x+len("Morning summary")-1, y)
	if got := h.clip.text; got != "Morning summary" {
		t.Fatalf("clipboard %q", got)
	}
	h.expect("copied 15 chars")

	// Copy mode: V selects the cursor's line, y yanks.
	h.keys("v")
	h.expect("COPY")
	h.keys("V", "y")
	if h.clip.text == "" || h.clip.text == "Morning summary" {
		t.Fatalf("copy mode yanked %q", h.clip.text)
	}

	// ctrl+b ] pastes the clipboard into the chat input.
	h.clip.text = "pasted words"
	h.keys("ctrl+b", "]")
	h.expect("› pasted words")
	h.keys("enter")
	if got := h.lastWrite(); got != "agent send --id=c-atlas-home --text=pasted words --json" {
		t.Fatalf("write = %q", got)
	}

	// A bracketed paste into a local terminal goes to the shell as is:
	// both lines run (no y/n: the shell sees a real paste).
	h.keys("esc", "ctrl+b", "c")
	h.waitText("$")
	h.paste("echo P$((2+3))Q\necho R$((3+4))S\n")
	h.waitText("P5Q")
	h.waitText("R7S")
	if len(h.cli.Writes()) != 1 {
		t.Fatalf("only the chat message was written to Orca: %q", h.cli.Writes())
	}
}

func TestThemePickerAndModelPicker(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.keys("t")
	h.expect("THEME")
	h.keys("green", "enter")
	h.expect("theme Green Rain saved")
	cfg, err := os.ReadFile(filepath.Join(h.dir, "config.toml"))
	if err != nil || !strings.Contains(string(cfg), `theme = "green-rain"`) {
		t.Fatalf("config: %q %v", cfg, err)
	}
	for _, r := range ansiStripRunes(h.raw()) {
		if r >= 0x2500 && r <= 0x257f {
			t.Fatalf("an ASCII theme drew %q", r)
		}
	}

	h.keys("m")
	h.expect("MODEL")
	h.expect("Large")
	h.expect("Small")
	if h.rt.Count("agentSession.modelCatalog") == 0 {
		t.Fatal("the catalog comes from the socket")
	}
	h.keys("enter", "j", "enter")
	h.expect("Set Atlas to Large (model-large), effort low?")
	h.keys("y")
	if got := h.lastWrite(); got != "bot set --bot Atlas --model model-large --effort low --json" {
		t.Fatalf("write = %q", got)
	}
	h.expect("applies on next turn")
}

func TestResizeColumnsAndCollapseTheSidebar(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	right := func() int {
		r := []rune(h.row(0))
		for i := 1; i < len(r); i++ {
			if r[i] == '╮' {
				return i
			}
		}
		t.Fatal("no top-right corner")
		return 0
	}
	x := right()
	h.drag(x, 5, x+6, 5)
	if got := right(); got != x+6 {
		t.Fatalf("sidebar edge at %d after the drag, want %d", got, x+6)
	}
	state, err := os.ReadFile(filepath.Join(h.dir, "state.json"))
	if err != nil || !strings.Contains(string(state), "sidebar") {
		t.Fatalf("state not saved: %q %v", state, err)
	}
	// Keyboard: ctrl+b < shrinks the focused column (the center); the home
	// column takes the cells, so its left edge moves left.
	homeTitle := func() int { x, _ := h.mustFind("HOME · ATLAS"); return x }
	before := homeTitle()
	h.keys("ctrl+b", "<")
	if after := homeTitle(); after != before-2 {
		t.Fatalf("home column did not move: %d → %d", before, after)
	}
	h.keys("b")
	if got := right(); got > 6 {
		t.Fatalf("collapsed sidebar is %d cells wide", got+1)
	}
	h.expectNot("BOTS")
	h.keys("b")
	h.expect("BOTS")
}

func TestSocketDownFallsBackToTheCLIAndBack(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.expectNot("via cli")
	h.rt.Stop()
	h.poll()
	h.expect("via cli")
	h.expect("Morning summary is ready")
	reads := 0
	for _, c := range h.cli.Reads() {
		if strings.Join(c, " ") == "bot list --json" {
			reads++
		}
	}
	if reads == 0 {
		t.Fatalf("bots were not read through the CLI: %q", h.cli.Reads())
	}
	if len(h.cli.Writes()) != 0 {
		t.Fatal("the fallback must never write")
	}
	// New data while the socket is down still shows (through the CLI).
	h.rt.Update(func(fx *fakeorca.Fixture) {
		c := fx.Convs["c-atlas-home"]
		c.Entries = append(c.Entries, orca.Entry{Kind: "message", Role: "assistant", Text: "Read through the fallback."})
		fx.Convs["c-atlas-home"] = c
	})
	h.poll()
	h.expect("Read through the fallback.")

	h.rt.Restart(t)
	before := len(h.cli.Calls())
	h.poll()
	h.expectNot("via cli")
	if after := len(h.cli.Calls()); after != before {
		t.Fatalf("the CLI still ran after the socket came back: %q", h.cli.Calls()[before:])
	}
}

func TestRuntimeErrorsHangsAndChangingData(t *testing.T) {
	h := newHarness(t, fixture(), setup{})

	// Data changes between polls.
	h.rt.Update(func(fx *fakeorca.Fixture) {
		c := fx.Convs["c-atlas-home"]
		c.Entries = append(c.Entries, orca.Entry{Kind: "message", Role: "assistant", Text: "A fresh reply arrived."})
		fx.Convs["c-atlas-home"] = c
		fx.Bots = append(fx.Bots, orca.Bot{ID: "b-delta", Name: "Delta", ChatSessionID: "c-delta-home"})
	})
	h.poll()
	h.expect("A fresh reply arrived.")
	h.expect("Delta")

	// A runtime rejection is shown as-is and not retried through the CLI.
	h.rt.SetFault("bots.list", fakeorca.FaultError)
	h.poll()
	h.expect("offline: bots.list: the fake runtime was told to fail")
	for _, c := range h.cli.Calls() {
		if strings.Join(c, " ") == "bot list --json" {
			t.Fatal("an RPC error must not fall back to the CLI")
		}
	}
	h.rt.SetFault("bots.list", fakeorca.FaultNone)
	h.poll()
	h.expectNot("offline")

	// A hung socket times out and the read goes through the CLI instead.
	h.client.Timeout = 150 * time.Millisecond
	h.rt.SetFault("agent.read", fakeorca.FaultHang)
	start := time.Now()
	h.poll()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("a hung runtime blocked for %v", d)
	}
	found := false
	for _, c := range h.cli.Reads() {
		if len(c) > 1 && c[0] == "agent" && c[1] == "read" {
			found = true
		}
	}
	if !found {
		t.Fatal("the hung read did not fall back to the CLI")
	}
	h.expect("A fresh reply arrived.")
	h.rt.Release()

	// Everything down (socket refused, CLI failing): offline, no crash.
	h.rt.Stop()
	h.cli.SetFail("bot list", errors.New("orca bot list: exit status 1"))
	h.poll()
	h.expect("offline")
}

func TestHostileTextFromTheRuntimeNeverReachesTheScreen(t *testing.T) {
	fx := fixture()
	evil := "click \x1b]8;;https://evil.example\x1b\\here\x1b]8;;\x1b\\ then \x1b]52;c;cHduZWQ=\x07 and \x1b[2J\x1b[Hwiped \u202egnp.exe \x1b[31mred\x1b[0m \x1bP+q\x1b\\ done"
	fx.Bots[1].Name = "Bea\x1b[5mcon\x07"
	fx.Chats["b-atlas"][1].Title = "Notes\x1b]0;owned\x07"
	fx.Trees["b-atlas"][1].Title = "Notes\x1b]0;owned\x07"
	c := fx.Convs["c-atlas-home"]
	c.Entries = append(c.Entries, orca.Entry{Kind: "message", Role: "assistant", Text: evil},
		orca.Entry{Kind: "message", Role: "user", Text: evil})
	fx.Convs["c-atlas-home"] = c
	fx.Screens["term_build"] = []string{"\x1b[H\x1b[2J$ cat log", evil}
	fx.Items["b-atlas"][0].Title = "Pick\x1b[8m a date\u202e"
	fx.Workers["ctx_w1"] = []string{evil}

	h := newHarness(t, fx, setup{})
	frames := map[string]string{"chat": h.raw()}
	h.expect("wiped")
	h.expect("Beacon")
	h.keys("ctrl+b", "%")
	h.keys("build", "enter")
	frames["terminal split"] = h.raw()
	h.expect("$ cat log")
	x, y := h.mustFind("changelog worker")
	h.click(x, y)
	frames["worker split"] = h.raw()
	x, y = h.mustFind("Pick a date")
	h.click(x, y)
	frames["item card"] = h.raw()

	for name, f := range frames {
		rest := sgrOnly.ReplaceAllString(f, "")
		if i := strings.IndexAny(rest, "\x1b\x07\u202e\u202d\u2066\u2067\u2068\u2069"); i >= 0 {
			t.Fatalf("%s: a control sequence from the runtime reached the screen near %q", name, rest[max(0, i-20):min(len(rest), i+20)])
		}
	}
	if h.clip.text != "" || len(h.opener.opened) != 0 {
		t.Fatal("hostile text must not touch the clipboard or open links")
	}
}

func TestWorkerOutputAndQuit(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	x, y := h.mustFind("changelog worker")
	h.click(x, y)
	h.expect("WORKER · CHANGELOG WORKER")
	h.expect("writing the changelog")
	h.keys("q")
	if !h.quit {
		t.Fatal("q quits")
	}
	if len(h.cli.Writes()) != 0 {
		t.Fatal("nothing was written to Orca")
	}
}

func ansiStripRunes(s string) []rune { return []rune(sgrOnly.ReplaceAllString(s, "")) }

// /clear empties the same chat, as in Orca's app: no question, no CLI
// write, and the pane keeps its chat.
func TestClearEmptiesTheSameChat(t *testing.T) {
	h := newHarness(t, fixture(), setup{})
	h.expect("Morning summary is ready")
	h.keys("i", "/clear", "enter")
	h.expect("Context cleared")
	h.expect("ATLAS · HOME")
	if _, _, ok := h.find("Morning summary is ready"); ok {
		t.Fatal("the cleared conversation is still shown")
	}
	if n, w := h.rt.Count("agentSession.conversationCommand"), h.cli.Writes(); n != 1 || len(w) != 0 {
		t.Fatalf("%d clears, CLI writes %q", n, w)
	}

	// Any chat, not only a Home Chat.
	h.keys("esc")
	x, y := h.mustFind("Release notes")
	h.click(x, y)
	h.keys("enter")
	h.expect("Notes drafted for version 2.1.")
	h.keys("i", "/clear", "enter")
	h.expect("Context cleared")
	if _, _, ok := h.find("Notes drafted for version 2.1."); ok {
		t.Fatal("the cleared conversation is still shown")
	}
}

// An Orca without the internal method: say so, and write nothing at all.
func TestClearOnAnOrcaWithoutTheMethod(t *testing.T) {
	for _, method := range []string{"agentSession.options", "agentSession.conversationCommand"} {
		h := newHarness(t, fixture(), setup{})
		h.rt.SetFault(method, fakeorca.FaultGone)
		h.expect("Morning summary is ready")
		h.keys("i", "/clear", "enter")
		h.expect("nothing sent")
		h.expect("Morning summary is ready")
		if w := h.cli.Writes(); len(w) != 0 {
			t.Fatalf("%s: CLI writes %q", method, w)
		}
	}
}
