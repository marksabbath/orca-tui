package orca

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	optionsWithClear = `{"conversationCommands":["clear","compact"]}`
	historyAtFence7  = `{"ok":true,"page":{"fence":7,"items":[]}}`
	clearCompleted   = `{"ok":true,"value":{"command":"clear","state":"completed"}}`
)

// clearServer answers ClearChat's three calls; replies overrides one. A
// reply starting with "error:" is that error code, "" drops the connection.
func clearServer(t *testing.T, replies map[string]string) (*CLIWriter, *fakeServer, *fakeRunner) {
	t.Helper()
	all := map[string]string{"agentSession.options": optionsWithClear, "agentSession.history": historyAtFence7, conversationCommand: clearCompleted}
	for k, v := range replies {
		all[k] = v
	}
	srv := newFakeServer(t, func(req map[string]any) string {
		r := all[req["method"].(string)]
		if code, ok := strings.CutPrefix(r, "error:"); ok {
			return `{"id":"x","ok":false,"error":{"code":"` + code + `","message":"runtime says ` + code + `"}}`
		}
		if r == "" {
			return ""
		}
		return okReply(req, r)
	})
	meta := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, meta, srv.path)
	run := &fakeRunner{}
	c := NewClient(meta)
	c.Timeout = 2 * time.Second
	return &CLIWriter{Runner: run, Socket: c}, srv, run
}

func (s *fakeServer) sent(method string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, r := range s.requests {
		if r["method"] == method {
			out = append(out, r["params"].(map[string]any))
		}
	}
	return out
}

func TestClearChatSendsTheAppsConversationCommand(t *testing.T) {
	w, srv, run := clearServer(t, nil)
	if err := w.ClearChat(context.Background(), "11111111-2222-4333-8444-555555555555"); err != nil {
		t.Fatal(err)
	}
	got := srv.sent(conversationCommand)
	if len(got) != 1 || got[0]["command"] != "clear" {
		t.Fatalf("sent %v", got)
	}
	env := got[0]["envelope"].(map[string]any)
	if env["sessionId"] != "11111111-2222-4333-8444-555555555555" || env["expectedRuntimeFence"] != 7.0 {
		t.Fatalf("envelope %v", env)
	}
	// Computed outside this package with the code that the real Orca
	// (1.4.329) accepted.
	if env["payloadFingerprint"] != "fecd458a0d7df4a2bc92cd8f724a44aff6110f5db819256e9e79a937dec28a25" {
		t.Fatalf("fingerprint %v", env["payloadFingerprint"])
	}
	if id, _ := env["clientOperationId"].(string); !regexp.MustCompile(`^\d{13}-[0-9a-f]{32}$`).MatchString(id) {
		t.Fatalf("operation id %q", id)
	}
	if len(run.calls) != 0 {
		t.Fatalf("CLI calls %q", run.calls)
	}
}

// An Orca that dropped or changed the method: a clear error, and no clear
// command (or no second one) and no CLI write in its place.
func TestClearChatOnAnotherOrcaVersion(t *testing.T) {
	for name, c := range map[string]struct {
		replies map[string]string
		clears  int
	}{
		"no options method":        {map[string]string{"agentSession.options": "error:method_not_found"}, 0},
		"clear not offered":        {map[string]string{"agentSession.options": `{"conversationCommands":["compact"]}`}, 0},
		"no conversation commands": {map[string]string{"agentSession.options": `{}`}, 0},
		"no history method":        {map[string]string{"agentSession.history": "error:method_not_found"}, 0},
		"no fence":                 {map[string]string{"agentSession.history": `{"ok":true,"page":{}}`}, 0},
		"no command":               {map[string]string{conversationCommand: "error:method_not_found"}, 1},
		"other params":             {map[string]string{conversationCommand: "error:invalid_argument"}, 1},
		"other fingerprint":        {map[string]string{conversationCommand: `{"ok":false,"refusal":{"code":"agent_session_operation_conflict","message":"m","details":{"reason":"fingerprintMismatch"}}}`}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w, srv, run := clearServer(t, c.replies)
			if err := w.ClearChat(context.Background(), "c1"); !errors.Is(err, ErrClearUnavailable) {
				t.Fatalf("err = %v", err)
			}
			if n := len(srv.sent(conversationCommand)); n != c.clears || len(run.calls) != 0 {
				t.Fatalf("%d clears, CLI calls %q", n, run.calls)
			}
		})
	}
}

// Orca refuses inside an ok:true envelope; its words are the error.
func TestClearChatRefusedByOrca(t *testing.T) {
	w, _, _ := clearServer(t, map[string]string{conversationCommand: `{"ok":false,"refusal":{"code":"agent_session_operation_invalid","message":"Wait for the current turn\u001b[31m to finish before using this command.","details":{"reason":"turnActive"}}}`})
	err := w.ClearChat(context.Background(), "c1")
	if err == nil || err.Error() != "Wait for the current turn to finish before using this command." {
		t.Fatalf("err = %v", err)
	}
	w, _, _ = clearServer(t, map[string]string{conversationCommand: `{"ok":false,"refusal":{"code":"some_code"}}`})
	if err := w.ClearChat(context.Background(), "c1"); err == nil || !strings.Contains(err.Error(), "some_code") {
		t.Fatalf("err = %v", err)
	}
	w, _, _ = clearServer(t, map[string]string{conversationCommand: "error:agent_session_identity_required"})
	if err := w.ClearChat(context.Background(), "c1"); err == nil || errors.Is(err, ErrClearUnavailable) || !strings.Contains(err.Error(), "identity_required") {
		t.Fatalf("err = %v", err)
	}
}

// Once the command may have arrived, a lost or unfinished reply cannot say
// "nothing sent". The client's retry repeats the same operation id, which
// Orca replays instead of clearing twice.
func TestClearChatWithoutAConfirmation(t *testing.T) {
	for _, reply := range []string{"", `{"ok":true,"value":{"command":"clear","state":"unknown"}}`, `{}`} {
		w, srv, _ := clearServer(t, map[string]string{conversationCommand: reply})
		err := w.ClearChat(context.Background(), "c1")
		if err == nil || errors.Is(err, ErrClearUnavailable) || !strings.Contains(err.Error(), "may or may not") {
			t.Fatalf("%q: err = %v", reply, err)
		}
		ids := map[any]bool{}
		for _, p := range srv.sent(conversationCommand) {
			ids[p["envelope"].(map[string]any)["clientOperationId"]] = true
		}
		if len(ids) != 1 {
			t.Fatalf("%q: %d operation ids", reply, len(ids))
		}
	}
}

func TestClearChatNeedsTheSocketAndAChat(t *testing.T) {
	run := &fakeRunner{}
	if err := (&CLIWriter{Runner: run}).ClearChat(context.Background(), "c1"); err == nil || !strings.Contains(err.Error(), "nothing sent") {
		t.Fatalf("no socket: %v", err)
	}
	w, srv, _ := clearServer(t, nil)
	if err := w.ClearChat(context.Background(), ""); err == nil {
		t.Fatal("no chat: must fail")
	}
	w.Socket = NewClient(filepath.Join(t.TempDir(), "missing.json"))
	if err := w.ClearChat(context.Background(), "c1"); err == nil || !strings.Contains(err.Error(), "nothing sent") {
		t.Fatalf("Orca not running: %v", err)
	}
	if len(run.calls) != 0 || len(srv.requests) != 0 {
		t.Fatal("something was sent")
	}
}
