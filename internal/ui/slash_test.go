package ui

import (
	"errors"
	"strings"
	"testing"
)

// sendLine types s in the focused chat's input and presses Enter, running
// whatever that leads to.
func sendLine(t *testing.T, m *Model, s string) *Model {
	t.Helper()
	m = step(t, m, runes("i"))
	m = typeText(t, m, s)
	m, cmd := stepCmd(t, m, keyEnter)
	return runCmd(t, m, cmd)
}

// /clear does what it does in Orca's app: it clears this chat at once,
// without a question, and the pane stays on the same chat.
func TestClearClearsTheSameChatWithoutAsking(t *testing.T) {
	m, w := newTestModel(t)
	before := m.tree.Focused().Content
	m = sendLine(t, m, "/clear")
	if m.confirm != nil || len(w.cleared) != 1 || w.cleared[0] != "c-pluto-home" || len(w.sent) != 0 {
		t.Fatalf("confirm=%v cleared=%v sent=%v", m.confirm, w.cleared, w.sent)
	}
	if c := m.tree.Focused().Content; c != before {
		t.Fatalf("the pane changed: %+v", c)
	}
	if m.input != "" || m.statusBad || !strings.Contains(m.status, "context cleared") || !strings.Contains(m.status, "Orca's app keeps") {
		t.Fatalf("input=%q status=%q bad=%v", m.input, m.status, m.statusBad)
	}
}

func TestClearWorksInAnyChat(t *testing.T) {
	m, w := newTestModel(t)
	m = runCmd(t, m, m.open(m.chatContent("mercury", "c-run")))
	sendLine(t, m, "/CLEAR")
	if len(w.cleared) != 1 || w.cleared[0] != "c-run" || len(w.sent) != 0 {
		t.Fatalf("cleared=%v sent=%v", w.cleared, w.sent)
	}
}

// A refusal is shown whole and the line comes back, as in the app.
func TestClearFailureSaysWhyAndKeepsTheLine(t *testing.T) {
	m, w := newTestModel(t)
	w.clearErr = errors.New("Wait for pending work and messages to finish before using this command.")
	m = sendLine(t, m, "/clear")
	if !m.statusBad || m.status != "/clear: "+w.clearErr.Error() {
		t.Fatalf("status=%q bad=%v", m.status, m.statusBad)
	}
	if m.input != "/clear" {
		t.Fatalf("input=%q", m.input)
	}
}

// The agent ignores these as messages (no reply, no error): say so instead
// of sending them into silence.
func TestResetLikeCommandsAreNotSent(t *testing.T) {
	for _, line := range []string{"/reset", "/new", "/NEW", "/clear now"} {
		m, w := newTestModel(t)
		m = sendLine(t, m, line)
		if m.confirm != nil || len(w.cleared) != 0 || len(w.sent) != 0 {
			t.Fatalf("%s: confirm=%v cleared=%v sent=%v", line, m.confirm, w.cleared, w.sent)
		}
		if !strings.Contains(m.status, "nothing sent") {
			t.Fatalf("%s: status %q", line, m.status)
		}
	}
}

// /compact and /model work through `orca agent send` (Orca compacts; the
// agent answers /model), and anything else starting with / is the agent's
// business: they still go out as messages.
func TestOtherSlashCommandsStillGoOut(t *testing.T) {
	for _, line := range []string{"/compact", "/compact keep the plan", "/model", "/help", "/clearly not a command"} {
		m, w := newTestModel(t)
		m = sendLine(t, m, line)
		if len(w.sent) != 1 || w.sent[0] != "c-pluto-home|"+line || m.confirm != nil {
			t.Fatalf("%s: sent=%v confirm=%v", line, w.sent, m.confirm)
		}
	}
}
