// Package e2ereal checks the real Orca runtime against what the TUI
// expects, read-only (`make e2e-real`, build tag e2ereal). Every socket
// method and CLI command goes through an explicit list of reads; anything
// else is refused before it reaches Orca. Reports name methods, field
// paths and JSON kinds only: never a value, a name, a text or a token.
package e2ereal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// ErrNotAllowed is a method or command outside the read lists.
var ErrNotAllowed = errors.New("not on the read-only list")

// readMethods are the socket methods the check may call: the TUI's reads.
var readMethods = map[string]bool{
	"status.get": true, "bots.list": true, "bots.chats": true, "bots.chatTree": true,
	"agent.read": true, "agent.list": true, "bots.items.list": true, "bots.items.show": true,
	"bots.work.list": true, "terminal.list": true, "terminal.read": true, "worktree.show": true,
	"agentSession.modelCatalog": true, "orchestration.workerRead": true,
}

// AllowedMethod refuses any socket method that is not a listed read.
func AllowedMethod(m string) error {
	if !readMethods[m] {
		return fmt.Errorf("socket method %q: %w", m, ErrNotAllowed)
	}
	return nil
}

// readCommand is one CLI read: its verb words, the flags that take a value,
// the flags that stand alone, and whether one numeric argument follows the
// verb (`bot item show <n>`).
type readCommand struct {
	verb    []string
	value   []string
	plain   []string
	numeric bool
}

var readCommands = []readCommand{
	{verb: []string{"status"}},
	{verb: []string{"bot", "list"}},
	{verb: []string{"bot", "chats"}, value: []string{"--bot"}},
	{verb: []string{"agent", "read"}, value: []string{"--id", "--limit"}},
	{verb: []string{"agent", "list"}},
	{verb: []string{"agent", "models"}, value: []string{"--agent"}},
	{verb: []string{"bot", "item", "list"}, value: []string{"--bot", "--status", "--limit"}, plain: []string{"--all"}},
	{verb: []string{"bot", "item", "show"}, numeric: true},
	{verb: []string{"bot", "work", "list"}, value: []string{"--bot"}},
	{verb: []string{"terminal", "list"}},
	{verb: []string{"terminal", "read"}, value: []string{"--terminal"}, plain: []string{"--screen"}},
	{verb: []string{"worktree", "show"}, value: []string{"--worktree"}},
	{verb: []string{"orchestration", "worker-read"}, value: []string{"--dispatch", "--limit"}},
}

// AllowedCommand refuses any argv that is not exactly a listed read
// ending in --json: unknown verbs (every write), unknown flags, a flag
// without its value and stray arguments.
func AllowedCommand(args []string) error {
	refuse := func() error { return fmt.Errorf("orca %s: %w", strings.Join(firstWords(args), " "), ErrNotAllowed) }
	if len(args) < 2 || args[len(args)-1] != "--json" {
		return refuse()
	}
	body := args[:len(args)-1]
	for _, c := range readCommands {
		if len(body) < len(c.verb) || !equal(body[:len(c.verb)], c.verb) {
			continue
		}
		rest := body[len(c.verb):]
		if c.numeric {
			if len(rest) == 0 {
				return refuse()
			}
			if _, err := strconv.Atoi(rest[0]); err != nil {
				return refuse()
			}
			rest = rest[1:]
		}
		for i := 0; i < len(rest); i++ {
			switch {
			case slices.Contains(c.plain, rest[i]):
			case slices.Contains(c.value, rest[i]) && i+1 < len(rest) && !strings.HasPrefix(rest[i+1], "--"):
				i++
			default:
				return refuse()
			}
		}
		return nil
	}
	return refuse()
}

// firstWords is the verb part of argv, for messages (never a value).
func firstWords(args []string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") || len(out) == 3 {
			break
		}
		out = append(out, a)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Runner wraps the real CLI runner: a command off the list is refused and
// never run. It keeps the last output for the shape check.
type Runner struct {
	Next orca.Runner

	mu   sync.Mutex
	last []byte
}

func (r *Runner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if err := AllowedCommand(args); err != nil {
		return nil, err
	}
	out, err := r.Next.Run(ctx, args...)
	r.mu.Lock()
	r.last = out
	r.mu.Unlock()
	return out, err
}

// Last is the stdout of the last command run.
func (r *Runner) Last() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Caller calls listed socket methods and returns the raw result.
type Caller struct {
	Client *orca.Client
}

func (c *Caller) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if err := AllowedMethod(method); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	var p any
	if params != nil {
		p = params
	}
	err := c.Client.Call(ctx, method, p, &raw)
	return raw, err
}
