package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// Polls bring the same data back many times a second (the focused chat
// every 400 ms). Each message used to draw a whole frame, so a busy machine
// spent its time repainting the same screen and fell behind the keyboard:
// an e2e shell line took over 30 s on a CI runner. A poll or a tick that
// changes nothing keeps the frame.
func TestUnchangedPollsDrawNoFrame(t *testing.T) {
	m, _ := newTestModel(t)
	m.View()
	drawn := m.framesDrawn
	same := []any{
		botsMsg{res: testBots()},
		statesMsg{states: map[string]string{"c-pluto-home": "working", "c-run": "done"}},
		convMsg{id: "c-pluto-home", conv: testConversation("c-pluto-home")},
		itemsMsg{botID: "pluto", res: testItems("pluto")},
		tickMsg{kind: tickChat}, tickMsg{kind: tickPanes}, tickMsg{kind: tickBots}, tickMsg{kind: tickTerm},
	}
	for id, chats := range testChats() {
		same = append(same, chatsMsg{botID: id, chats: chats})
	}
	for _, msg := range same {
		m = step(t, m, msg)
		m.View()
		if n := m.framesDrawn - drawn; n != 0 {
			t.Fatalf("%T with nothing new drew a frame", msg)
		}
	}
}

func TestAPollWithNewDataDraws(t *testing.T) {
	m, _ := newTestModel(t)
	m.View()
	conv := testConversation("c-pluto-home")
	conv.Entries = append(conv.Entries, orca.Entry{Kind: "message", Role: "assistant", Text: "A brand new reply."})
	m = step(t, m, convMsg{id: "c-pluto-home", conv: conv})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "A brand new reply.") {
		t.Fatalf("the new message is not on screen:\n%s", v)
	}
}

func TestAPollErrorDraws(t *testing.T) {
	m, _ := newTestModel(t)
	m.View()
	m = step(t, m, convMsg{id: "c-pluto-home", err: errors.New("runtime gone")})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "runtime gone") {
		t.Fatalf("the error is not on screen:\n%s", v)
	}
}

// What moves with time alone (the clock, "Nm ago", a status that goes away
// after a few seconds) still reaches the screen while polls change nothing.
func TestTimeStillMovesAKeptFrame(t *testing.T) {
	m, _ := newTestModel(t)
	now := testNow
	m.opts.Now = func() time.Time { return now }
	m.setStatus("hello there", false)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "hello there") || !strings.Contains(v, "09:12") {
		t.Fatalf("status and clock:\n%s", v)
	}
	now = now.Add(70 * time.Second)
	m = step(t, m, convMsg{id: "c-pluto-home", conv: testConversation("c-pluto-home")})
	v := ansi.Strip(m.View())
	if strings.Contains(v, "hello there") || !strings.Contains(v, "09:13") {
		t.Fatalf("the status must be gone and the clock at 09:13:\n%s", v)
	}
}

// A program may deliver several messages before it asks for a frame (tests
// do, and nothing in Bubble Tea's contract forbids it). A message that
// brings nothing new must not bring back the frame from before an earlier
// message that did.
func TestANewMessageStaysDrawnAfterAnUnchangedPoll(t *testing.T) {
	m, _ := newTestModel(t)
	m.View()
	conv := testConversation("c-pluto-home")
	conv.Entries = append(conv.Entries, orca.Entry{Kind: "message", Role: "assistant", Text: "A brand new reply."})
	m = step(t, m, convMsg{id: "c-pluto-home", conv: conv})
	m = step(t, m, tickMsg{kind: tickChat})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "A brand new reply.") {
		t.Fatalf("the new message is not on screen:\n%s", v)
	}
}
