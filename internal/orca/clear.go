package orca

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// conversationCommand is the runtime method behind /clear in the app's
// composer. It is internal to Orca: no CLI command wraps it, and it can
// change in any version (read from and tested on 1.4.329).
const conversationCommand = "agentSession.conversationCommand"

// ErrClearUnavailable means this Orca has no /clear the TUI knows how to
// call: the method is gone, or takes or offers something else.
var ErrClearUnavailable = errors.New("this Orca version doesn't offer it here; use the app · nothing sent")

// ClearChat clears a chat in place, as /clear does in the app: the agent
// starts from an empty context, the chat keeps its id, and the app keeps
// the earlier messages above a "Context cleared" line. Orca refuses while
// the agent works or has work pending.
//
// It is the one write that does not go through the CLI, which has no
// command for it. It uses the socket as the reads do, with the same token,
// and never falls back to another command.
func (w *CLIWriter) ClearChat(ctx context.Context, chatID string) error {
	if chatID == "" {
		return errors.New("no chat to clear · nothing sent")
	}
	if w.Socket == nil {
		return errors.New("needs Orca's socket, which --cli turns off · nothing sent")
	}

	// The app offers /clear only where the chat lists it.
	var opts struct {
		Commands []string `json:"conversationCommands"`
	}
	if err := w.Socket.Call(ctx, "agentSession.options", map[string]any{"sessionId": chatID}, &opts); err != nil {
		return clearNotSent(err)
	}
	if !slices.Contains(opts.Commands, "clear") {
		return ErrClearUnavailable
	}
	var hist struct {
		Page struct {
			Fence *int64 `json:"fence"`
		} `json:"page"`
	}
	if err := w.Socket.Call(ctx, "agentSession.history", map[string]any{"sessionId": chatID, "direction": "tail", "limit": 1}, &hist); err != nil {
		return clearNotSent(err)
	}
	if hist.Page.Fence == nil {
		return ErrClearUnavailable
	}

	fingerprint, err := clearFingerprint(chatID)
	if err != nil {
		return err
	}
	params := map[string]any{
		"envelope": map[string]any{
			"sessionId": chatID,
			// Call repeats a request whose reply was lost; Orca replays an
			// operation id it has seen instead of clearing again.
			"clientOperationId":    fmt.Sprintf("%013d-%s", time.Now().UnixMilli(), strings.ReplaceAll(newID(), "-", "")),
			"expectedRuntimeFence": *hist.Page.Fence,
			"payloadFingerprint":   fingerprint,
		},
		"command": "clear",
	}
	var res struct {
		OK    bool `json:"ok"`
		Value struct {
			State string `json:"state"`
		} `json:"value"`
		Refusal *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"refusal"`
	}
	if err := w.Socket.Call(ctx, conversationCommand, params, &res); err != nil {
		if IsRPCError(err) {
			return clearNotSent(err)
		}
		return fmt.Errorf("no confirmation from Orca, the chat may or may not be cleared: %w", err)
	}
	switch r := res.Refusal; {
	case r != nil && r.Details.Reason == "fingerprintMismatch":
		return ErrClearUnavailable
	case r != nil && r.Message != "":
		return errors.New(r.Message)
	case r != nil:
		return fmt.Errorf("refused by Orca (%s)", r.Code)
	case !res.OK || res.Value.State != "completed":
		return errors.New("no confirmation from Orca, the chat may or may not be cleared")
	}
	return nil
}

// clearNotSent is the error for a call that changed nothing.
func clearNotSent(err error) error {
	var e *RPCError
	if !errors.As(err, &e) {
		return fmt.Errorf("can't reach Orca · nothing sent: %w", err)
	}
	if e.Code == "method_not_found" || e.Code == "invalid_argument" {
		return ErrClearUnavailable
	}
	return fmt.Errorf("refused by Orca: %s", e.Message)
}

// clearFingerprint is the sha256 Orca checks the request against: compact
// JSON with sorted keys, which is how Go encodes a map.
func clearFingerprint(chatID string) (string, error) {
	b, err := json.Marshal(map[string]any{
		"method":    conversationCommand,
		"sessionId": chatID,
		"fields":    map[string]any{"command": "clear"},
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
