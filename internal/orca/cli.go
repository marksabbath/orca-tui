package orca

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Runner runs the `orca` CLI with the given arguments and returns stdout.
// Tests use a fake; ExecRunner is the real one.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// ExecRunner runs the real `orca` binary.
type ExecRunner struct {
	Binary string // defaults to "orca" on PATH
}

// Run executes the CLI. A non-zero exit with JSON on stdout is still
// returned so the envelope's error message can be surfaced.
func (e ExecRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	bin := e.Binary
	if bin == "" {
		bin = defaultBinary()
	}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("orca %s: %w", firstArgs(args), err)
	}
	return out, nil
}

// appBundleCLI is where the macOS app ships its CLI.
const appBundleCLI = "/Applications/Orca.app/Contents/Resources/bin/orca"

var defaultBinary = sync.OnceValue(findBinary)

func findBinary() string {
	return resolveBinary(os.Getenv("ORCA_CLI_COMMAND"), exec.LookPath, func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && !info.IsDir()
	})
}

// resolveBinary picks the CLI to run: an absolute ORCA_CLI_COMMAND that
// exists, then `orca` on PATH, then the app bundle (a terminal outside Orca
// often has no `orca` on PATH), then plain "orca" so the error names it.
func resolveBinary(env string, lookPath func(string) (string, error), exists func(string) bool) string {
	if filepath.IsAbs(env) && exists(env) {
		return env
	}
	if p, err := lookPath("orca"); err == nil {
		return p
	}
	if exists(appBundleCLI) {
		return appBundleCLI
	}
	return "orca"
}

func firstArgs(args []string) string {
	if len(args) >= 2 {
		return args[0] + " " + args[1]
	}
	if len(args) == 1 {
		return args[0]
	}
	return ""
}

// CLIReader reads through `orca <cmd> --json`. Slower than the socket
// (a process per call) but independent of protocol details.
type CLIReader struct {
	Runner Runner
}

// cliArgs maps a runtime method + params onto the equivalent CLI command.
func cliArgs(method string, params map[string]any) ([]string, error) {
	str := func(k string) string { s, _ := params[k].(string); return s }
	// --limit only for a positive limit: the CLI reads 0 as "nothing".
	limit := func(args []string) []string {
		if n, ok := params["limit"].(int); ok && n > 0 {
			return append(args, "--limit", strconv.Itoa(n))
		}
		return args
	}
	switch method {
	case "status.get":
		return []string{"status", "--json"}, nil
	case "bots.list":
		return []string{"bot", "list", "--json"}, nil
	case "bots.chats":
		return []string{"bot", "chats", "--bot", str("botId"), "--json"}, nil
	case "agent.read":
		args := []string{"agent", "read", "--id", str("id")}
		args = limit(args)
		return append(args, "--json"), nil
	case "agent.list":
		return []string{"agent", "list", "--json"}, nil
	case "bots.items.list":
		args := []string{"bot", "item", "list", "--bot", str("botId")}
		if all, _ := params["all"].(bool); all {
			args = append(args, "--all")
		}
		if st, ok := params["statuses"].([]string); ok && len(st) > 0 {
			args = append(args, "--status", cliStatuses(st))
		}
		args = limit(args)
		return append(args, "--json"), nil
	case "bots.work.list":
		return []string{"bot", "work", "list", "--bot", str("botId"), "--json"}, nil
	case "terminal.list":
		return []string{"terminal", "list", "--json"}, nil
	case "terminal.read":
		return []string{"terminal", "read", "--terminal", str("terminal"), "--screen", "--json"}, nil
	case "worktree.show":
		return []string{"worktree", "show", "--worktree", str("worktree"), "--json"}, nil
	case "agentSession.modelCatalog":
		return []string{"agent", "models", "--agent", str("agent"), "--json"}, nil
	case "bots.items.show":
		return []string{"bot", "item", "show", str("item"), "--json"}, nil
	case "orchestration.workerRead":
		args := []string{"orchestration", "worker-read", "--dispatch", str("dispatch")}
		args = limit(args)
		return append(args, "--json"), nil
	}
	return nil, fmt.Errorf("no CLI equivalent for %s", method)
}

// cliStatuses spells stored statuses the way `--status` expects them.
func cliStatuses(st []string) string {
	out := make([]string, len(st))
	for i, s := range st {
		switch s {
		case StatusWorking:
			out[i] = "in-progress"
		case StatusNeedsYou:
			out[i] = "needs-you"
		default:
			out[i] = s
		}
	}
	return strings.Join(out, ",")
}

func (r *CLIReader) call(ctx context.Context, method string, params map[string]any, out any) error {
	args, err := cliArgs(method, params)
	if err != nil {
		return err
	}
	b, err := r.Runner.Run(ctx, args...)
	if err != nil {
		return err
	}
	raw, err := parseEnvelope(method, b)
	if err != nil {
		return err
	}
	return decodeResult(method, raw, out)
}

func (r *CLIReader) Status(ctx context.Context) (Status, error)   { return getStatus(ctx, r) }
func (r *CLIReader) Bots(ctx context.Context) (BotsResult, error) { return getBots(ctx, r) }
func (r *CLIReader) Chats(ctx context.Context, botID string) ([]Chat, error) {
	return getChats(ctx, r, botID)
}
func (r *CLIReader) AgentRead(ctx context.Context, chatID string, limit int) (Conversation, error) {
	return getAgentRead(ctx, r, chatID, limit)
}
func (r *CLIReader) AgentStates(ctx context.Context) (map[string]string, error) {
	return getAgentStates(ctx, r)
}
func (r *CLIReader) Items(ctx context.Context, botID string) (ItemsResult, error) {
	return getItems(ctx, r, botID)
}
func (r *CLIReader) Work(ctx context.Context, botID string) ([]Work, error) {
	return getWork(ctx, r, botID)
}
func (r *CLIReader) Terminals(ctx context.Context) ([]Terminal, error) { return getTerminals(ctx, r) }
func (r *CLIReader) TerminalScreen(ctx context.Context, handle string) (Screen, error) {
	return getTerminalScreen(ctx, r, handle)
}
func (r *CLIReader) ItemShow(ctx context.Context, number int) (ItemDetail, error) {
	return getItemShow(ctx, r, number)
}
func (r *CLIReader) WorkerRead(ctx context.Context, dispatch string, limit int) (WorkerOutput, error) {
	return getWorkerRead(ctx, r, dispatch, limit)
}

// FallbackReader tries Primary (socket) and, on a transport or parse
// failure, Secondary (CLI). An RPC rejection is returned as-is: the CLI
// would hit the same runtime and get the same answer.
type FallbackReader struct {
	Primary   Reader
	Secondary Reader
	fellBack  atomic.Bool
}

// UsingFallback reports whether the last call needed the secondary reader.
func (f *FallbackReader) UsingFallback() bool { return f.fellBack.Load() }

func fallback[T any](f *FallbackReader, primary func() (T, error), secondary func() (T, error)) (T, error) {
	v, err := primary()
	if err == nil {
		f.fellBack.Store(false)
		return v, nil
	}
	var rpc *RPCError
	if errors.As(err, &rpc) || f.Secondary == nil {
		return v, err
	}
	f.fellBack.Store(true)
	return secondary()
}

func (f *FallbackReader) Status(ctx context.Context) (Status, error) {
	return fallback(f, func() (Status, error) { return f.Primary.Status(ctx) },
		func() (Status, error) { return f.Secondary.Status(ctx) })
}
func (f *FallbackReader) Bots(ctx context.Context) (BotsResult, error) {
	return fallback(f, func() (BotsResult, error) { return f.Primary.Bots(ctx) },
		func() (BotsResult, error) { return f.Secondary.Bots(ctx) })
}
func (f *FallbackReader) Chats(ctx context.Context, botID string) ([]Chat, error) {
	return fallback(f, func() ([]Chat, error) { return f.Primary.Chats(ctx, botID) },
		func() ([]Chat, error) { return f.Secondary.Chats(ctx, botID) })
}
func (f *FallbackReader) AgentRead(ctx context.Context, chatID string, limit int) (Conversation, error) {
	return fallback(f, func() (Conversation, error) { return f.Primary.AgentRead(ctx, chatID, limit) },
		func() (Conversation, error) { return f.Secondary.AgentRead(ctx, chatID, limit) })
}
func (f *FallbackReader) AgentStates(ctx context.Context) (map[string]string, error) {
	return fallback(f, func() (map[string]string, error) { return f.Primary.AgentStates(ctx) },
		func() (map[string]string, error) { return f.Secondary.AgentStates(ctx) })
}
func (f *FallbackReader) Items(ctx context.Context, botID string) (ItemsResult, error) {
	return fallback(f, func() (ItemsResult, error) { return f.Primary.Items(ctx, botID) },
		func() (ItemsResult, error) { return f.Secondary.Items(ctx, botID) })
}
func (f *FallbackReader) Work(ctx context.Context, botID string) ([]Work, error) {
	return fallback(f, func() ([]Work, error) { return f.Primary.Work(ctx, botID) },
		func() ([]Work, error) { return f.Secondary.Work(ctx, botID) })
}
func (f *FallbackReader) Terminals(ctx context.Context) ([]Terminal, error) {
	return fallback(f, func() ([]Terminal, error) { return f.Primary.Terminals(ctx) },
		func() ([]Terminal, error) { return f.Secondary.Terminals(ctx) })
}
func (f *FallbackReader) TerminalScreen(ctx context.Context, handle string) (Screen, error) {
	return fallback(f, func() (Screen, error) { return f.Primary.TerminalScreen(ctx, handle) },
		func() (Screen, error) { return f.Secondary.TerminalScreen(ctx, handle) })
}

func (f *FallbackReader) ItemShow(ctx context.Context, number int) (ItemDetail, error) {
	return fallback(f, func() (ItemDetail, error) { return f.Primary.ItemShow(ctx, number) },
		func() (ItemDetail, error) { return f.Secondary.ItemShow(ctx, number) })
}
func (f *FallbackReader) WorkerRead(ctx context.Context, dispatch string, limit int) (WorkerOutput, error) {
	return fallback(f, func() (WorkerOutput, error) { return f.Primary.WorkerRead(ctx, dispatch, limit) },
		func() (WorkerOutput, error) { return f.Secondary.WorkerRead(ctx, dispatch, limit) })
}

// Writer is every write the TUI can perform. All go through the CLI except
// ClearChat, which no CLI command offers (see clear.go).
type Writer interface {
	SendMessage(ctx context.Context, chatID, text string) error
	AnswerItem(ctx context.Context, item Item, decision int, label string) error
	TerminalSend(ctx context.Context, handle, text string, enter bool) error
	TerminalInterrupt(ctx context.Context, handle string) error
	BotSet(ctx context.Context, bot, model, effort string) (Bot, error)
	ClearChat(ctx context.Context, chatID string) error
}

// CLIWriter performs writes with `orca ... --json`.
type CLIWriter struct {
	Runner Runner
	// Socket is for ClearChat only. Nil (--cli): ClearChat refuses.
	Socket *Client
}

func (w *CLIWriter) run(ctx context.Context, what string, args ...string) error {
	b, err := w.Runner.Run(ctx, args...)
	if err != nil {
		return err
	}
	_, err = parseEnvelope(what, b)
	return err
}

// SendMessage queues a message to a chat, as the owner typing it would.
func (w *CLIWriter) SendMessage(ctx context.Context, chatID, text string) error {
	return w.run(ctx, "agent send", "agent", "send", "--id="+chatID, "--text="+text, "--json")
}

// AnswerItem answers a Needs you decision by sending the chosen option to
// the chat the item belongs to, prefixed with the item number so the bot
// can match it. The owner-side "click a reply" path has no CLI verb in Orca
// 1.4.313, so this is the closest equivalent.
func (w *CLIWriter) AnswerItem(ctx context.Context, item Item, decision int, label string) error {
	if item.Chat == nil || item.Chat.ID == "" {
		return fmt.Errorf("item #%d has no chat to answer in", item.Number)
	}
	text := fmt.Sprintf("#%d → %s", item.Number, label)
	if item.Question != nil && decision >= 0 && decision < len(item.Question.Decisions) {
		if q := item.Question.Decisions[decision].Question; q != "" {
			text = fmt.Sprintf("#%d → %s: %s", item.Number, q, label)
		}
	}
	return w.SendMessage(ctx, item.Chat.ID, text)
}

// TerminalSend types a line into an Orca terminal (Enter appended when
// enter is set). The text is a single argv element, so quotes and `$` reach
// the terminal unchanged; `--text=` keeps a line that starts with `--` from
// being parsed as another flag.
func (w *CLIWriter) TerminalSend(ctx context.Context, handle, text string, enter bool) error {
	args := []string{"terminal", "send", "--terminal", handle, "--text=" + text}
	if enter {
		args = append(args, "--enter")
	}
	return w.run(ctx, "terminal send", append(args, "--json")...)
}

// TerminalInterrupt sends Ctrl+C: the ETX byte written verbatim (without
// --enter the CLI passes control bytes through to the PTY).
func (w *CLIWriter) TerminalInterrupt(ctx context.Context, handle string) error {
	return w.TerminalSend(ctx, handle, "\x03", false)
}
