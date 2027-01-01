package e2e

import (
	"strings"
	"testing"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// A synthetic worker report, as Orca delivers agent mail to a bot.
var e2eMail = strings.Join([]string{
	"──── From: STRUCTWORKER_00000000-0000-4000-8000-000000000009 (structworker_00000000-0000-4000-8000-000000000009) (worker_done) ────",
	"Subject: Launch checklist done",
	"Every launch check passed. Notes in **the checklist**.",
	`[Payload: {"taskId":"task_9","outcome":"succeeded"}]`,
	"[To give this worker more work: orca orchestration send --to dispatch:ctx_9 --subject '...' --body '...']",
	strings.Repeat("─", 60),
	"",
	"[Agent mail. Status never wakes: put where your work stands on your item (bot) or task (worker).]",
}, "\n")

// Mail read through the real socket path (sanitizing included) shows as
// the worker's, with its details behind d.
func TestAgentMailShowsAsMailFromTheWorker(t *testing.T) {
	fx := fixture()
	conv := fx.Convs["c-atlas-home"]
	conv.Entries = append(conv.Entries, orca.Entry{Kind: "message", Role: "user", Text: e2eMail})
	fx.Convs["c-atlas-home"] = conv
	h := newHarness(t, fx, setup{})
	h.expect("worker (structworker_00000000-0000-4000-8000-000000000009) · worker_done")
	h.expect("Launch checklist done")
	h.expect("▸ details")
	h.expectNot("Status never wakes")
	h.expectNot("[Payload:")
	h.expectNot("──── From:")
	t.Logf("collapsed:\n%s", h.text())
	h.keys("d")
	h.expect("▾ details")
	h.expect("[Payload:")
	h.expect("Status never wakes")
	t.Logf("expanded:\n%s", h.text())
}
