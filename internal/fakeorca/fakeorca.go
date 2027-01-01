// Package fakeorca is a stand-in for the Orca app, for tests only: a
// Unix-socket runtime speaking the real line protocol, and a CLI runner
// that records every call. Both serve the same invented fixture data, which
// a test can change between polls. Nothing here talks to a real Orca.
package fakeorca

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// Token is the invented auth token the fake runtime accepts.
const Token = "fake-token-for-tests-only"

// Fixture is everything the fake runtime serves.
type Fixture struct {
	Bots        []orca.Bot
	NeedsYou    map[string]int
	SidebarView orca.BotSidebarView
	Chats       map[string][]orca.Chat         // bot id → chats
	Trees       map[string][]orca.ChatTreeChat // bot id → chat tree; a bot missing here gets method_not_found
	Convs       map[string]orca.Conversation   // chat id → agent.read
	States      map[string]string              // chat id → agent state (agent.list)
	Items       map[string][]orca.Item         // bot id → items
	Details     map[int]orca.ItemDetail        // item number → bots.items.show
	Work        map[string][]orca.Work         // bot id → bots.work.list
	Terminals   []orca.Terminal
	Screens     map[string][]string         // terminal handle → screen lines
	Models      map[string][]orca.ModelInfo // agent → catalog
	Workers     map[string][]string         // dispatch id → terminal lines
	Paths       map[string]string           // worktree selector → directory (worktree.show)
}

// Fault is how the runtime misbehaves for a method.
type Fault int

const (
	FaultNone  Fault = iota
	FaultDrop        // close the connection without a reply (a transport error)
	FaultHang        // never reply (until Release or Stop)
	FaultError       // reply ok:false
	FaultGone        // reply method_not_found, like an Orca without the method
)

// Call is one request the runtime received.
type Call struct {
	Method string
	Params map[string]any
}

// Runtime is the fake socket server.
type Runtime struct {
	Dir, Socket, MetaPath string

	mu       sync.Mutex
	fx       Fixture
	calls    []Call
	faults   map[string]Fault
	badToken int
	ln       net.Listener
	release  chan struct{}
}

// Start serves fx on a fresh socket and writes a 0600 metadata file for it.
// Everything is removed when the test ends.
func Start(t testing.TB, fx Fixture) *Runtime {
	t.Helper()
	// Unix socket paths are short: stay in /tmp rather than t.TempDir().
	dir, err := os.MkdirTemp("/tmp", "orca-e2e")
	if err != nil {
		t.Fatal(err)
	}
	r := &Runtime{Dir: dir, Socket: filepath.Join(dir, "rt.sock"), MetaPath: filepath.Join(dir, "orca-runtime.json"),
		fx: fx, faults: map[string]Fault{}, release: make(chan struct{})}
	meta := map[string]any{
		"runtimeId": "rt-fake", "pid": 1, "authToken": Token,
		"transports": []map[string]string{{"kind": "unix", "endpoint": r.Socket}},
	}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(r.MetaPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Stop()
		r.mu.Lock()
		select {
		case <-r.release:
		default:
			close(r.release)
		}
		r.mu.Unlock()
		os.RemoveAll(dir)
	})
	return r
}

func (r *Runtime) listen() error {
	ln, err := net.Listen("unix", r.Socket)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.ln = ln
	r.mu.Unlock()
	go r.serve(ln)
	return nil
}

// Stop takes the runtime down: new connections are refused.
func (r *Runtime) Stop() {
	r.mu.Lock()
	ln := r.ln
	r.ln = nil
	r.mu.Unlock()
	if ln != nil {
		ln.Close()
		os.Remove(r.Socket)
	}
}

// Restart brings the runtime back on the same socket path.
func (r *Runtime) Restart(t testing.TB) {
	t.Helper()
	if err := r.listen(); err != nil {
		t.Fatal(err)
	}
}

// Update changes the fixture (between polls).
func (r *Runtime) Update(f func(*Fixture)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(&r.fx)
}

// SetFault makes method (or "*" for every method) misbehave.
func (r *Runtime) SetFault(method string, f Fault) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f == FaultNone {
		delete(r.faults, method)
		return
	}
	r.faults[method] = f
}

// Release answers every hung request with a drop and stops hanging.
func (r *Runtime) Release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for m, f := range r.faults {
		if f == FaultHang {
			delete(r.faults, m)
		}
	}
	select {
	case <-r.release:
	default:
		close(r.release)
	}
	r.release = make(chan struct{})
}

// Calls returns the requests received so far.
func (r *Runtime) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// Count is how many times method was called.
func (r *Runtime) Count(method string) int {
	n := 0
	for _, c := range r.Calls() {
		if c.Method == method {
			n++
		}
	}
	return n
}

// BadTokens counts requests that came with a wrong token.
func (r *Runtime) BadTokens() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.badToken
}

func (r *Runtime) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go r.handle(conn)
	}
}

func (r *Runtime) handle(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		ID        string         `json:"id"`
		AuthToken string         `json:"authToken"`
		Method    string         `json:"method"`
		Params    map[string]any `json:"params"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	r.mu.Lock()
	r.calls = append(r.calls, Call{Method: req.Method, Params: req.Params})
	fault := r.faults[req.Method]
	if f, ok := r.faults["*"]; ok && fault == FaultNone {
		fault = f
	}
	if req.AuthToken != Token {
		r.badToken++
	}
	release := r.release
	r.mu.Unlock()

	if req.AuthToken != Token {
		conn.Write(errorReply(req.ID, "unauthorized", "Invalid auth token"))
		return
	}
	switch fault {
	case FaultDrop:
		return
	case FaultHang:
		<-release
		return
	case FaultError:
		conn.Write(errorReply(req.ID, "internal", "the fake runtime was told to fail"))
		return
	case FaultGone:
		conn.Write(errorReply(req.ID, "method_not_found", "Unknown method: "+req.Method))
		return
	}
	result, err := r.result(req.Method, req.Params)
	if err != nil {
		conn.Write(errorReply(req.ID, "method_not_found", err.Error()))
		return
	}
	b, _ := json.Marshal(map[string]any{"id": req.ID, "ok": true, "result": result})
	conn.Write(append(b, '\n'))
}

func errorReply(id, code, msg string) []byte {
	b, _ := json.Marshal(map[string]any{"id": id, "ok": false, "error": map[string]string{"code": code, "message": msg}})
	return append(b, '\n')
}

// result answers a method from the fixture, in the runtime's shapes.
func (r *Runtime) result(method string, p map[string]any) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fx := &r.fx
	str := func(k string) string { s, _ := p[k].(string); return s }
	switch method {
	case "status.get":
		return map[string]any{"runtimeId": "rt-fake", "graphStatus": "ready", "runtimeProtocolVersion": 1}, nil
	case "bots.list":
		return map[string]any{"bots": fx.Bots, "needsYou": fx.NeedsYou, "botSidebarView": fx.SidebarView}, nil
	case "bots.chats":
		return map[string]any{"chats": fx.Chats[str("botId")]}, nil
	case "bots.chatTree":
		tree, ok := fx.Trees[str("botId")]
		if !ok {
			return nil, fmt.Errorf("unknown method %s", method)
		}
		return map[string]any{"chats": tree}, nil
	case "agent.read":
		conv, ok := fx.Convs[str("id")]
		if !ok {
			return nil, fmt.Errorf("no agent %s", str("id"))
		}
		return conv, nil
	case "agent.list":
		var agents []orca.AgentSummary
		for id, st := range fx.States {
			agents = append(agents, orca.AgentSummary{OrcaSessionID: id, State: st})
		}
		return map[string]any{"agents": agents}, nil
	case "bots.items.list":
		return r.items(str("botId"), p["statuses"] != nil), nil
	case "bots.items.show":
		n, _ := strconv.Atoi(str("item"))
		d, ok := fx.Details[n]
		if !ok {
			return nil, fmt.Errorf("no item %d", n)
		}
		return d, nil
	case "bots.work.list":
		return map[string]any{"items": fx.Work[str("botId")]}, nil
	case "terminal.list":
		return map[string]any{"terminals": fx.Terminals}, nil
	case "terminal.read":
		h := str("terminal")
		return map[string]any{"terminal": map[string]any{"handle": h, "status": "running", "tail": fx.Screens[h]}}, nil
	case "agentSession.modelCatalog":
		return map[string]any{"models": fx.Models[str("agent")]}, nil
	case "agentSession.options":
		return map[string]any{"models": []any{}, "conversationCommands": []string{"clear", "compact"}}, nil
	case "agentSession.history":
		return map[string]any{"ok": true, "page": map[string]any{"sessionId": str("sessionId"), "fence": fakeFence, "items": []any{}}}, nil
	case "agentSession.conversationCommand":
		return conversationCommand(fx, p), nil
	case "worktree.show":
		path, ok := fx.Paths[str("worktree")]
		if !ok {
			return nil, fmt.Errorf("selector_not_found")
		}
		return map[string]any{"worktree": map[string]any{"id": str("worktree"), "path": path}}, nil
	case "orchestration.workerRead":
		return map[string]any{"source": "terminal", "status": map[string]string{"worker": "working"},
			"terminal": map[string]any{"tail": fx.Workers[str("dispatch")]}}, nil
	}
	return nil, fmt.Errorf("unknown method %s", method)
}

// fakeFence is the runtime fence of every fake chat.
const fakeFence = 2

// conversationCommand is the app's /clear, with the replies seen on Orca
// 1.4.329: a working chat and a wrong fingerprint are refused inside an
// ok:true envelope; otherwise agent.read has only "Context cleared" left.
func conversationCommand(fx *Fixture, p map[string]any) any {
	refuse := func(code, reason, msg string) any {
		return map[string]any{"ok": false, "refusal": map[string]any{"code": code, "message": msg, "details": map[string]string{"reason": reason}}}
	}
	env, _ := p["envelope"].(map[string]any)
	id, _ := env["sessionId"].(string)
	sum := sha256.Sum256([]byte(fmt.Sprintf(`{"fields":{"command":%q},"method":"agentSession.conversationCommand","sessionId":%q}`, p["command"], id)))
	if env["payloadFingerprint"] != hex.EncodeToString(sum[:]) {
		return refuse("agent_session_operation_conflict", "fingerprintMismatch", "The payload does not match the fingerprint the client declared for this operation.")
	}
	conv := fx.Convs[id]
	if conv.State == "working" {
		return refuse("agent_session_operation_invalid", "turnActive", "Wait for the current turn to finish before using this command.")
	}
	conv.State, conv.Entries = "", []orca.Entry{{Kind: orca.EntryMessage, Role: "system", Text: "Context cleared"}}
	fx.Convs[id] = conv
	return map[string]any{"ok": true, "replayed": false, "fence": fakeFence + 1,
		"value": map[string]any{"command": "clear", "phase": "committed", "state": "completed"}}
}

// items is bots.items.list: open items by default, done ones when asked.
func (r *Runtime) items(botID string, doneOnly bool) orca.ItemsResult {
	res := orca.ItemsResult{BotID: botID, Items: []orca.Item{}}
	for _, it := range r.fx.Items[botID] {
		if (it.Status == orca.StatusDone) == doneOnly {
			res.Items = append(res.Items, it)
		}
	}
	return res
}

// CLI is a fake `orca` runner: it records every call, answers reads from
// the runtime's fixture (even while the runtime is stopped: that is the
// fallback path) and acknowledges writes.
type CLI struct {
	rt *Runtime

	mu    sync.Mutex
	calls [][]string
	// Fail makes a command ("agent send", "terminal send", …) return an error.
	Fail map[string]error
}

// NewCLI returns a runner serving reads from rt.
func NewCLI(rt *Runtime) *CLI {
	return &CLI{rt: rt, Fail: map[string]error{}}
}

// Calls returns every argv the runner received.
func (c *CLI) Calls() [][]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([][]string, len(c.calls))
	for i, a := range c.calls {
		out[i] = slices.Clone(a)
	}
	return out
}

// writeVerbs are the commands that change something in Orca. `terminal
// create` is not served (the TUI no longer creates Orca terminals) but is
// still recorded as a write, so a test can prove it never happens.
var writeVerbs = map[string]bool{"agent send": true, "terminal create": true, "terminal send": true, "bot set": true}

// Writes returns the recorded calls that would change Orca.
func (c *CLI) Writes() [][]string {
	var out [][]string
	for _, a := range c.Calls() {
		if len(a) >= 2 && writeVerbs[a[0]+" "+a[1]] {
			out = append(out, a)
		}
	}
	return out
}

// Reads returns the recorded read calls (the CLI fallback).
func (c *CLI) Reads() [][]string {
	var out [][]string
	for _, a := range c.Calls() {
		if len(a) < 2 || !writeVerbs[a[0]+" "+a[1]] {
			out = append(out, a)
		}
	}
	return out
}

// SetFail makes verb fail (nil clears it).
func (c *CLI) SetFail(verb string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		delete(c.Fail, verb)
		return
	}
	c.Fail[verb] = err
}

func flagValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

func envelope(result any) []byte {
	b, _ := json.Marshal(map[string]any{"id": "cli", "ok": true, "result": result})
	return b
}

// Run implements orca.Runner.
func (c *CLI) Run(_ context.Context, args ...string) ([]byte, error) {
	c.mu.Lock()
	c.calls = append(c.calls, slices.Clone(args))
	verb := ""
	if len(args) >= 2 {
		verb = args[0] + " " + args[1]
	}
	failErr := c.Fail[verb]
	c.mu.Unlock()
	if failErr != nil {
		return nil, failErr
	}
	switch verb {
	case "agent send":
		return envelope(map[string]bool{"accepted": true}), nil
	case "terminal send":
		h, text := flagValue(args, "--terminal"), flagValue(args, "--text")
		c.rt.Update(func(fx *Fixture) {
			if fx.Screens == nil {
				fx.Screens = map[string][]string{}
			}
			for _, l := range strings.Split(strings.TrimSuffix(text, "\r"), "\r") {
				fx.Screens[h] = append(fx.Screens[h], "$ "+l)
			}
		})
		return envelope(map[string]bool{"sent": true}), nil
	case "bot set":
		name, model, effort := flagValue(args, "--bot"), flagValue(args, "--model"), flagValue(args, "--effort")
		var out orca.Bot
		c.rt.Update(func(fx *Fixture) {
			for i := range fx.Bots {
				if fx.Bots[i].Name == name {
					fx.Bots[i].Launch.Model = model
					if effort != "" {
						fx.Bots[i].Launch.Options.Effort = effort
					}
					out = fx.Bots[i]
				}
			}
		})
		return envelope(map[string]any{"bot": out}), nil
	}
	switch verb {
	case "status --json":
		return envelope(cliStatus()), nil
	case "bot list":
		return envelope(c.rt.cliBots()), nil
	}
	method, params, err := cliMethod(args)
	if err != nil {
		return nil, err
	}
	res, err := c.rt.result(method, params)
	if err != nil {
		b, _ := json.Marshal(map[string]any{"id": "cli", "ok": false, "error": map[string]string{"code": "not_found", "message": err.Error()}})
		return b, nil
	}
	return envelope(res), nil
}

// The real CLI's own shapes where they differ from the socket's (checked by
// `make e2e-real`): `status --json` nests the runtime id under `runtime`,
// and `bot list --json` has no home chat id, workspace, launch settings,
// needs-you counts, waits or sidebar view; it counts each bot's chats.

func cliStatus() any {
	return map[string]any{
		"app":     map[string]any{"running": true},
		"runtime": map[string]any{"runtimeId": "rt-fake", "state": "ready", "reachable": true},
		"graph":   map[string]any{"state": "ready"},
	}
}

func (r *Runtime) cliBots() any {
	r.mu.Lock()
	defer r.mu.Unlock()
	bots := []map[string]any{}
	for _, b := range r.fx.Bots {
		home := false
		for _, c := range r.fx.Chats[b.ID] {
			home = home || c.Home
		}
		bots = append(bots, map[string]any{
			"id": b.ID, "name": b.Name, "agent": b.Agent, "paused": b.Paused, "specialty": "",
			"chats": map[string]any{"count": len(r.fx.Chats[b.ID]), "home": home}, "linked": []any{},
		})
	}
	return map[string]any{"bots": bots, "unreachable": []any{}}
}

// cliMethod maps a read command back onto the runtime method it wraps.
func cliMethod(args []string) (string, map[string]any, error) {
	if len(args) < 2 {
		return "", nil, fmt.Errorf("orca %v: unknown command", args)
	}
	p := map[string]any{}
	switch args[0] + " " + args[1] {
	case "status --json":
		return "status.get", p, nil
	case "bot list":
		return "bots.list", p, nil
	case "bot chats":
		p["botId"] = flagValue(args, "--bot")
		return "bots.chats", p, nil
	case "agent read":
		p["id"] = flagValue(args, "--id")
		return "agent.read", p, nil
	case "agent list":
		return "agent.list", p, nil
	case "agent models":
		p["agent"] = flagValue(args, "--agent")
		return "agentSession.modelCatalog", p, nil
	case "bot item":
		switch args[2] {
		case "list":
			p["botId"] = flagValue(args, "--bot")
			if flagValue(args, "--status") != "" {
				p["statuses"] = []string{orca.StatusDone}
			}
			return "bots.items.list", p, nil
		case "show":
			p["item"] = args[3]
			return "bots.items.show", p, nil
		}
	case "bot work":
		p["botId"] = flagValue(args, "--bot")
		return "bots.work.list", p, nil
	case "terminal list":
		return "terminal.list", p, nil
	case "terminal read":
		p["terminal"] = flagValue(args, "--terminal")
		return "terminal.read", p, nil
	case "orchestration worker-read":
		p["dispatch"] = flagValue(args, "--dispatch")
		return "orchestration.workerRead", p, nil
	case "worktree show":
		p["worktree"] = flagValue(args, "--worktree")
		return "worktree.show", p, nil
	}
	return "", nil, fmt.Errorf("orca %s: no such command in the fake CLI", strings.Join(args, " "))
}
