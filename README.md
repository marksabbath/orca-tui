# orca-tui

This is a TUI for [orca.dev](https://orca.dev). Why not???

A terminal UI for Orca, written in Go with Bubble Tea. It shows your bots, their chats, each bot's Home (Needs you, in progress, waiting, workers, done) and provider usage, all read live from the Orca app running on the same Mac. The original design mock is `docs/mock.html`.

Orca keeps running when you quit. The TUI is a second window onto the same runtime: what you do in the Orca app shows up here on the next poll.

```
╭─ BOTS ───────────── 3 « ─╮╭─ ATLAS · HOME ───── ○ idle · model-large ─╮╭─ HOME · ATLAS ──────────── 2 open ─╮
│  ▾ ◐ Atlas            1  ││                                           ││ ⚑ NEEDS YOU 1                      │
│    ├ Home                ││                                           ││  Pick a launch date                │
│    └ Release notes       ││                                           ││  ┆ Pick a launch date?             │
│  ▾ ○ Beacon              ││                                           ││  ┆ Which day ships?                │
│    ├ Home                ││ you                                       ││  ┆ [1 Friday ★] [2 Monday]         │
│    └ Garden plan         ││ │ What is left for the launch?            ││                                    │
│  ▾ ○ Cobalt              ││   (✓ Read)                                ││ ◷ IN PROGRESS 1                    │
│    └ Home                ││                                           ││  Draft the changelog               │
│                          ││ atlas                                     ││                                    │
│ ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄ ││ │ Morning summary is ready. One decision  ││ ⚙ WORKERS 1                        │
│ ● working  ○ idle        ││ │ waits on you: #12.                      ││  ● changelog worker · 5m           │
│ ◐ needs you              ││ ───────────────────────────────────────── ││                                    │
│ space · -/+ all · b bar  ││ › i to write…                     NORMAL  ││ ✦ SUGGESTIONS                      │
╰──────────────────────────╯╰───────────────────────────────────────────╯╰────────────────────────────────────╯
 C Claude ━━━━━━━━━━ 24%/61%   C Codex ━━━━━━━━━━ 8%   G Gemini ━━━━━━━━━━ 3%/17%       5h/wk · updated 5m ago
 orca   0:bots   1:chat*   2:home                                                   ^b prefix · ? help · 08:19
```

## Install

Requirements: macOS or Linux with Orca running on the same machine (tested on Orca 1.4.313 on macOS), and a Nerd Font in the terminal for the provider icons (optional, see `nerd_font`). Building from source needs Go 1.26+ (`brew install go`).

**Homebrew** (macOS; builds from source on your Mac, with Go from Homebrew, so there is nothing unsigned to allow in Gatekeeper):

```sh
brew install marksabbath/tap/orca-tui
```

The formula lives in [marksabbath/homebrew-tap](https://github.com/marksabbath/homebrew-tap) and follows the latest stable release. `brew upgrade orca-tui` updates it.

**Release binaries** (from v0.1.1, the first release with binaries; v0.1.0 is a tag without a release): download the archive for your system from [GitHub Releases](https://github.com/marksabbath/orca-tui/releases) (`darwin` for macOS or `linux`, `arm64` or `amd64`), check it against `checksums.txt`, unpack it and put `orca-tui` on your `PATH`:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
tar xzf orca-tui_<version>_darwin_arm64.tar.gz
```

A binary downloaded with a browser may be quarantined by macOS Gatekeeper (it is not signed): `xattr -d com.apple.quarantine orca-tui`.

**With Go:**

```sh
go install github.com/marksabbath/orca-tui/cmd/orca-tui@latest
```

**From a clone:**

```sh
go run ./cmd/orca-tui                 # interactive
go build -o orca-tui ./cmd/orca-tui   # binary
go install ./cmd/orca-tui             # into $(go env GOPATH)/bin
```

`orca-tui --version` prints the version, commit and commit date. A release binary shows the tag's version; `go install …@v0.1.1` shows `0.1.1` (no commit: the module download carries none); a build in a clone shows Go's pseudo-version (`0.0.0-<date>-<commit>`, `+dirty` with local changes); `go run` shows `dev`.

**Where it finds Orca.** The runtime file (`orca-runtime.json`) and the usage readings are read from Orca's data directory, resolved as the `orca` CLI does: `$ORCA_USER_DATA_PATH` when set, else `~/Library/Application Support/orca` on macOS and `$XDG_CONFIG_HOME/orca` (`~/.config/orca`) on Linux. `--runtime` points somewhere else.

**Linux.** Copy and paste use `wl-copy`/`wl-paste` (wl-clipboard) in a Wayland session, else `xclip` or `xsel` on an X display; without any of them (or without a display, as over SSH) copying reports what to install, and `clipboard = "osc52"` copies through the terminal instead. Links open with `xdg-open`. The Linux builds pass the whole test suite, but have not been run against a real Orca on Linux yet. Windows is not supported: the app needs Unix sockets, a PTY and termios.

## Run

```sh
orca-tui                              # interactive (or: go run ./cmd/orca-tui)

# One frame to stdout and exit (read-only), handy for screenshots and checks:
go run ./cmd/orca-tui --screen --width 160 --height 45 --bot <name>
go run ./cmd/orca-tui --screen --color   # keep ANSI colors when piping
go run ./cmd/orca-tui --screen --bot <name> --terminal <handle>   # a terminal split beside the chat
```

Flags: `--theme <name>` (this run only), `--cli` (read through `orca … --json` instead of the socket), `--config <path>`, `--runtime <path to orca-runtime.json>`, `--version`.

## Keys

Normal mode (vim-like; `i` writes, `Esc` returns):

| Key | Action |
|---|---|
| `h` / `l`, `←` / `→` | move focus left / right across every pane on screen: sidebar, each center split, home (only the leftmost split goes on to the sidebar) |
| `↑` / `↓` | move focus between stacked splits; with no split that way, move in the list or scroll, like `j` / `k` |
| `Tab` / `Shift+Tab` | cycle through every pane: sidebar, each split (left/top first), home |
| `j` / `k`, `g` / `G` (`Home` / `End`) | move in a list; scroll the chat in the center |
| `Ctrl+d` / `Ctrl+u` (`PgDn` / `PgUp`) | move or scroll 10 rows |
| `Enter` | sidebar: open the chat (a bot row opens its Home) in the focused center pane; home: open the item (see Home items below), open a worker's output, or expand DONE |
| `space` | open / close a bot's chat list |
| `-` / `+` | collapse / expand all bots |
| `c` | sidebar: what the Orca GUI lists (default) / every bot and every chat Orca still keeps |
| `b` | collapse the sidebar to a rail of initials and state dots |
| `z` | zoom the center |
| `i` (or `a`) | write in the focused chat (`Enter` sends, `Esc` back to NORMAL), or type a line into the focused Orca terminal (see below). A local terminal needs no `i`: keys go straight to it |
| `r`, `1`–`9` | jump to Needs you; answer with option n (asks `y`/`n` first, showing the whole answer that will be sent, wrapped; when it does not fit, `j`/`k` scroll and `y` only works once the end was shown); with an item card open, `1`–`9` answer from the card |
| `Esc` | close the item card (the chat stays open); clear the selection and status |
| `o` | picker: what the focused center pane shows |
| `v` | copy mode in the focused pane (same as `ctrl+b [`) |
| `u` | links on screen in the focused pane, newest first (same as `ctrl+b u`) |
| `d` | agent mail on screen in the focused pane: open its details, or close them when all are open (see Agent mail below) |
| `t` | theme picker: type to filter, `↑`/`↓` preview, `Enter` saves, `Esc` cancels |
| `m` | with a chat focused: model and effort of its bot (same as `ctrl+b m`, see Model below) |
| `?` | help overlay |
| `q` | quit (Orca keeps running). Every local terminal is stopped; if one is running something other than an idle shell, `y`/`n` first (`Ctrl+C` twice also quits) |

tmux-style, after the prefix `Ctrl+b`:

| Key | Action |
|---|---|
| `"` / `%` | split the focused center pane stacked / side by side (opens the picker) |
| `←↓↑→` or `hjkl` | move focus between splits; past the edge, to the sidebar or home (coming back lands on the split focused last) |
| `c` | new terminal: your shell on a local PTY, in the selected bot's workspace directory, in a side-by-side split, focused (see Local terminals) |
| `x` | close the focused split, focus goes to its neighbour. A local terminal is stopped (asks first when something runs in it); an Orca terminal keeps running in Orca |
| `o` | picker: a bot chat or an Orca terminal (over a running local terminal it opens in a new split beside it, so nothing is stopped) |
| `[` | copy mode: `hjkl`/arrows move, `0` `$` `g` `G` `Ctrl+u` `Ctrl+d` jump, `v` selects, `V` selects lines, `y` (or `Enter`) yanks and leaves, `Esc` cancels |
| `]` | paste the clipboard into the focused chat input or Orca terminal line (enters INSERT), or into a local terminal as a bracketed paste |
| `Ctrl+b` | in a local terminal: send a literal `Ctrl+b` |
| `u` | link picker: `1`–`9` or `Enter` opens, `y` copies the URL, `j`/`k` move, `Esc` closes |
| `m` | model selector for the focused chat's bot (or the bot Home shows) |
| `<` / `>` (or `Alt+←` / `Alt+→` without prefix) | shrink / grow the focused column |
| `=` | reset column widths |
| `H` `J` `K` `L` | resize the focused split |
| `z`, `t`, `?` | zoom, themes, help |

**Orca terminal** splits (opened with the picker) work in **line mode**. In INSERT the line you type is shown at the bottom of the split and only sent on `Enter` (`orca terminal send --enter`; an empty `Enter` sends a bare carriage return). `Ctrl+C` sends an interrupt instead of quitting, `↑` / `↓` recall that pane's previous lines (50 kept, per terminal, for this session), `Ctrl+U` clears the line and `Esc` returns to NORMAL. After a send the terminal is read every 250 ms for 3 s so the output shows up quickly, then at the normal `terminal_ms`.

### Local terminals

`ctrl+b c` starts your shell (`$SHELL` as an interactive login shell, `-l -i`; when `$SHELL` is unset or not an absolute path, the first of `/bin/zsh`, `/bin/bash`, `/bin/sh` that exists) on a local pseudo-terminal inside the TUI, in a new side-by-side split, in the directory of the bot's own workspace: the one `orca terminal create --worktree folder:<id>` would use, read with `worktree.show` (the bot of the focused chat, or the sidebar selection). Nothing is created in Orca. A bot without a workspace gets an error in the status line and nothing starts.

- **Keys:** while the terminal pane is focused, every key goes to the shell: `Ctrl+C`, `Ctrl+D`, `Ctrl+Z`, `Tab`, `Esc`, arrows (application cursor mode included), `Alt`+key, `Home`/`End`/`PgUp`/`PgDn`, `F1`–`F12` (`F13`–`F20` as `Shift+F1`–`F8`). There is no INSERT mode. `Ctrl+b` stays the prefix: `ctrl+b ←` moves focus away, `ctrl+b x` closes, `ctrl+b Ctrl+b` sends a literal `Ctrl+b`. The status line shows `TERM` while keys go to a shell.
- **Programs:** colors (16, 256 and true color, reduced to what your terminal shows), bold/italic/underline/reverse, the cursor, and the alternate screen all work, so `vim`, `htop`, `less`, `git log`, `top` and coding agents such as `claude` run as in any terminal. The shell sees `TERM=xterm-256color`, `COLORTERM=truecolor` and `TERM_PROGRAM=orca-tui`; the host terminal's own variables (`TERM_PROGRAM_VERSION`, `TMUX`, `ITERM_SESSION_ID`, …) the Orca session of the TUI (`ORCA_TERMINAL_HANDLE`, `ORCA_AGENT_SESSION_ID`, …), the agent session it may run in (`CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_MESSAGING_TOKEN`, `CLAUDE_CODE_MESSAGING_SOCKET`) and Orca pairing codes (`ORCA_PAIRING_CODE`, `ORCA_REMOTE_PAIRING`) are left out. API keys, `ORCA_ENVIRONMENT` and your own settings stay. The name of the program in the foreground (pane title, quit question) has control characters removed.
- **Size:** the PTY follows the pane: splitting, resizing a split or the window, zooming all resize it and the program gets `SIGWINCH`.
- **Scrollback:** 2,000 lines per terminal. The wheel scrolls back (the title shows `↑ N/M`); typing returns to the bottom. A program that turned on mouse reporting (vim with `mouse=a`, htop) gets the wheel instead, and on the alternate screen without the mouse (less, man) the wheel sends arrow keys.
- **Copy and paste:** drag to select and copy, copy mode (`ctrl+b [`) and the link picker work on what the pane shows. Cmd+V (and `ctrl+b ]`) is sent as a bracketed paste when the program asked for it; escape and control characters are removed from pasted text first, so a paste cannot end the bracket early or type an Escape.
- **Several terminals** at once, each in its own split, with focus and splits as for any pane.
- **Ending:** closing the pane (`ctrl+b x`, or replacing it once its shell has exited) stops the terminal: `SIGHUP` (and `SIGCONT`) to every process group of its session, the PTY closed, `SIGKILL` one second later for whatever ignored the hangup. Quitting the TUI does the same for every terminal and waits for them, also after a `SIGHUP` (the host terminal window closing). Only the terminal's own session is stopped: a process that left it (started with `setsid`, or a daemon that detaches itself) keeps running after the pane closes and after the TUI quits, as it would after closing any terminal window. So does every job that ignores `SIGHUP` if the TUI itself is killed with `SIGKILL`, since nothing then runs to stop it. A crash in a terminal's background work still restores the host terminal and stops the shells before the error is printed. A shell that exits on its own closes its pane (exit code 0) or leaves it on screen marked `exited N`. Quitting, or closing a pane, while a program other than an idle shell runs in it asks `y`/`n` first (the title shows `● <program>` while one runs).

Built on [`charm.land/cvt`](https://github.com/charmbracelet/cvt) (the VT emulator) and [`github.com/creack/pty`](https://github.com/creack/pty) (the PTY).

Mouse: drag the borders between columns or between splits, click to focus a pane or select a sidebar row, wheel to scroll.

### Select, copy, paste

- **Mouse selection:** drag over text in a chat or terminal split (Orca or local). The selection is highlighted in the theme's `sel` color and stays inside the pane where it started (dragging past its edge clamps to the pane's first or last visible row and column). Double-click selects a word, triple-click a line. Releasing the button copies, as tmux and iTerm2 do, and the status line shows `copied N chars`. A click that does not move clears the selection.
- **Copy mode** (`v` in NORMAL or `ctrl+b [`): a cursor appears at the bottom of the focused pane and the status line shows `COPY`. Moving past the top or bottom scrolls the pane.
- **What gets copied** is the clean text: no ANSI codes, box borders, chat headers (`you`, the bot name), tool chips or the `│` bar in front of messages, and no trailing blanks. A message selected from its first cell to its last comes out exactly as written (the original markdown); a partial selection gives the rendered text of the selected lines.
- **Paste:** in INSERT, the terminal's own paste (Cmd+V, bracketed paste) arrives as one piece. In the chat input newlines are kept (shown as `⏎`) and sent as part of the message. In a terminal line, a single line is added to the line; several lines ask `y`/`n` first. `ctrl+b ]` pastes the clipboard into the focused input.
- **Long pastes into a terminal** go out in chunks of up to 32 lines (or 4 KiB): each chunk is one `orca terminal send` without `--enter`, which the CLI writes to the PTY verbatim, with every line ended by a carriage return (what Enter sends). Chunks are sent one after another, each with its own 20 s timeout, so order is kept and a 500-line paste is about 16 calls instead of 500. The status line shows `PASTE 64/500` while it runs; `Esc` stops it after the chunk in flight. A failure stops the paste and says exactly what happened, for example `paste stopped at line 65: 64 of 500 lines sent, lines 65–96 may be partly typed, 404 not sent`. Nothing is retried, since a retry could type lines twice. One paste runs at a time.
- **Clipboard:** the system clipboard by default: `pbcopy` / `pbpaste` on macOS; on Linux `wl-copy` / `wl-paste`, `xclip` or `xsel` (see Install). Set `clipboard = "osc52"` to copy through the terminal instead (works over SSH if the terminal allows OSC 52; inside tmux it needs `set -g set-clipboard on`). OSC 52 cannot read the clipboard, so with it `ctrl+b ]` reports an error: use Cmd+V.
- **The terminal's own selection** is blocked while the TUI captures the mouse. To bypass it, hold **Option** while dragging in iTerm2, **Fn** in Terminal.app (or turn off View → Allow Mouse Reporting, ⌘R), and **Shift** in most others (kitty, WezTerm, Ghostty, Alacritty).

### Links

- URLs in chats (bare URLs and markdown `[text](url)`) and in terminal splits are underlined in the theme's accent color.
- **OSC 8 hyperlinks:** where the terminal supports them, links are real terminal hyperlinks (`ESC ]8;;URL ESC \ text ESC ]8;; ESC \`) and a markdown link shows only its text. Elsewhere the URL itself is shown next to the text. `hyperlinks = "auto"` (default) turns OSC 8 on for iTerm2, WezTerm, kitty, Ghostty, VS Code, Windows Terminal and VTE ≥ 0.50; `"on"` / `"off"` force it. Not detected: Terminal.app, tmux (needs `terminal-features ',*:hyperlinks'` plus `"on"`), and Orca's own terminal (set `"on"` if it handles them).
- **Terminal.app** (checked on macOS 26.5): no OSC 8 support found. Its binary contains no hyperlink handling and OSC 8 adoption lists mark it unsupported, so it would show only the text. Auto-detection therefore leaves OSC 8 off there and shows the URL. Its own Cmd+double-click on a visible URL (data detectors) still works when mouse reporting is bypassed.
- **Click to open:** with the mouse captured, the terminal's own Cmd+click may never arrive, so a plain click on a link opens it from the TUI with `open <url>` on macOS or `xdg-open <url>` on Linux (the URL as a single argument, no shell). Only `http`, `https` and `mailto` open; anything else is refused. The status line shows `opening <host>`. A click that turns into a drag is a selection, not an open.
- **Wrapped links:** a URL wrapped over several lines stays one link, clickable on any of its lines, and copies (by selection, or `y` in the picker) as one URL without line breaks. Chat links are found from the message text, so the renderer breaking a URL at a `.` does not split it. In terminal splits, a URL that reaches the end of a full-width line continues on the next one.

Sidebar dots: `●` working (a chat of the bot is in agent state `working`), `◐` needs you (the bot has Needs you items; this wins over working because it asks for action), `○` idle, dim `○` paused. The badge is the Needs you count. Opening a chat selects its row and scrolls the sidebar to it.

**Which chats appear under a bot** follows the Orca GUI's own rule, read from its source (stablyai/orca):

- The chats come from `bots.chatTree`, as in the GUI (`renderer/src/components/bots/use-bot-chat-tree.ts`). Neither `bots.chats` nor `agent.list` is used for this.
- **Listed:** `botSidebarListedChats` in `src/shared/bots/bot-sidebar-chat-groups.ts` keeps a chat when `!chat.closed && (chat.origin === 'home' || chat.tab !== false)`. Home is always there. Any other chat stays while its tab is open, and an automation run whose tab was shut drops out.
- **Order:** `orderBotChats` in `src/shared/bots/bot-chat-tree.ts`: Home first, then chats waiting on you (needs you, or a worker that needs you), then replying, then the rest, newest activity first within each group.
- **Older fold:** `botSidebarChatFoldTimes` and `splitOlderBotSidebarChats` in `src/shared/bots/bot-sidebar-older-chats.ts`. A settled chat folds under an `N older` row a day after its dated outcome: the latest of its last activity, its finished turn and its workers' settle times. The fold only happens when two or more chats are due. Home, chats still going, and chats with no dated outcome never fold. `Enter` on the row shows the folded chats.

Two parts of the GUI rule can't be reproduced, because the runtime does not expose them: the extra day after a tab was last focused, and the hold on chats whose workspace is open. So a chat may fold here a little earlier than in the GUI.

With an older host or the CLI fallback (no `bots.chatTree`), the sidebar falls back to Home plus the chats `agent.list` reports as live. A long list is then capped at six with a `+N more` row.

**Which bots appear, and in what order**, follows the GUI's Bot options, which `bots.list` returns as `botSidebarView` (`BotSidebarView` and `arrangeBotSidebarEntries` in `src/shared/bots/bot-sidebar-view.ts`):

- `hidePausedBots` and `hideSleepingBots` are honored. A bot is asleep when nothing in it runs, waits on you, or is unread.
- `sortBy` is honored: `manual` uses the `bots.list` order, `name` sorts by name, `recent` by latest chat activity, and `smart` puts bots that need you first, then unread, then working, then the rest.
- `hideSharedBots`, `hidePoppedOutBots` and `hideSleepingWorkers` don't apply here: those things don't exist in the TUI.

`c` shows every bot and every chat `bots.chats` still keeps.

### Home items and workers

- **Click or `Enter` on an item** (any group) opens the chat that owns it in the focused center pane, in place of what was there, and selects that chat in the sidebar. The chat is the item's `chat` field from `bots.items.list` (`{id, kind, title}`); when it is missing, or the chat is closed (`bots.chats` no longer lists it), the bot's Home chat opens instead and the status line says so. Clicking the question lines under a Needs you item does the same.
- The chat **scrolls to the message** where the bot raised the item: the newest bot message containing the item's question, gist, a decision's question, its title, or its number (`#12`, `item 12`), searched in the loaded entries (the last 60). That message flashes in the accent color for a second. With no match the chat stays at the bottom.
- An **item card** is drawn over the top of the chat: number and title, status, the full question with its numbered options (★ marks the recommended one), done-means, the latest comment (`bots.items.show`, newest `commented` event) and its links (`url` links plus URLs in the text, clickable). `1`–`9` or a click on an option answers through the usual `y`/`n` confirmation. Items that are not Needs you get the same card without options. `Esc` closes the card and leaves the chat open.
- **Workers:** click or `Enter` on a live worker opens its output in a new side-by-side split, read-only, from `orchestration.workerRead` (the call behind `orca orchestration worker-read`): a transcript is shown like a chat (reasoning left out, tool calls as chips), a terminal source as its lines. It refreshes at `terminal_ms`.
- **Hover:** clickable Home rows are underlined under the mouse. Where the terminal supports OSC 22 (kitty, Ghostty, foot, WezTerm) the mouse pointer also turns into a hand; elsewhere it stays as it is. Hover needs mouse motion reports, so the TUI asks for all-motion mouse mode.

### Agent mail

Orca delivers agent mail (a worker's report, another bot's answer, its own item notices) to a bot as a user turn, and `agent.read` gives no field that tells it from what you typed: only the text. The TUI recognizes Orca's mail envelope (`──── From: … (<type>) ────`, `Subject:`, body, `[Payload: …]` and reply lines, a rule of 60 `─`, `[Agent mail. …]` / `[Orca: …]` footers; several mails in one turn too) and draws each mail under its sender instead of `you`:

- **Sender:** taken from the header's handle only, and the literal handle is always shown next to it: `orca (orca:items)` for Orca's own notices, `bot <name> (bot:<name>)` for a `bot:` handle, `worker (<handle>)` for everything else (worker handles carry no readable name); then the type (`worker_done`, `status`, `escalation`, …) and `[HIGH]`/`[URGENT]`. The payload never names the sender: it is the sender's own JSON.
- **Only the first mail of a turn is trusted.** Orca writes the first header; a later "mail" in the same turn can be text the previous sender wrote in its body (a rule, a footer and a header are plain text). So from the second mail on the label is always `worker`, and its priority is drawn dim. What stays forgeable: everything a sender writes (subject, body, the claimed handle and type of any mail after the first, even a fake `[Agent mail.]` footer inside its body), and a whole envelope pasted by you on its own.
- **Subject** in bold and the **body** rendered like a bot message. The metadata (payload, the reply or "more work" command, the item line, footers) sits behind a `▸ details · N lines` line (N is what opening it shows): click it, or press `d` for every mail on screen. Only valid JSON counts as a payload: a `[Payload: …` that is not JSON stays in the body, where you see it.
- **Copying** a whole mail (`V` in copy mode, or a selection from its first to its last line) gives the envelope as written. Links are those of what is drawn: the details' links only once they are open.
- Recognition is strict: the whole turn has to be envelopes. Your own text before or after a pasted envelope, an unknown type, a missing `Subject:` or rule all leave the message as written under `you`. The envelope is internal to Orca and may change between versions; then mail shows raw again, nothing is hidden.
- Orca's own notes (`role: system`, e.g. "Context cleared") are a dim `· …` line instead of speaking as the bot. Automation prompts carry no marker (the text is yours) and stay under `you`.

### Model

`ctrl+b m` (or `m` with a chat focused) opens the model selector for that chat's bot:

- **Current setting.** The header shows what the bot runs now. That comes from `bots.list`: `launch.model` and `launch.options.effort`, where an empty model means the agent's default. The agent is `chatAgent` when set, else `agent`.
- **Catalog.** The list is the agent's model catalog, `agentSession.modelCatalog {agent, waitForListing: true}`. That's the call behind `orca agent models --agent <id> --json`; with `--cli` the TUI runs that command instead. It is cached per agent for the session, and a spinner shows while a cold listing loads. `●` marks the current model.
- **Picking.** `Enter` on a model goes to its effort levels. "Keep current" leaves the effort as it is. A model with no effort levels skips this step.
- **Applying.** A `y`/`n` confirmation, then `orca bot set --bot <name> --model <id> [--effort <level>] --json` (`bots.update` with the new `launch`). The status line reads `<bot> → <model> (effort) · applies on next turn`, and the chat header shows the new model.

**The change applies to the whole bot.** Every chat that uses the bot's defaults switches on its next turn. The runtime does have a per-chat `agentSession.setOption {envelope, key, value}` (the GUI's chat option menu uses it), but it is an internal mutation: its envelope needs the session's `expectedRuntimeFence` and a sha256 `payloadFingerprint`, and no CLI command wraps it. So the TUI does not offer a chat-only change.

### Chat commands

A line typed in a chat goes out with `orca agent send`, so a `/` command reaches Orca or the agent as it would from the CLI. `/clear` is the exception:

- **`/clear`** clears this chat in place, in any chat and without asking, as the app's composer does: the agent forgets the conversation and the chat stays the same one. The pane then shows only `Context cleared`, because `agent.read` returns nothing from before it; the app keeps the earlier messages above that line. Orca refuses while the agent is working or has work pending, and the status line shows its reason. `orca agent send` refuses `/clear` and no other CLI command clears a chat, so the TUI calls the app's own method on the socket (see Architecture). With `--cli` there is no socket, and `/clear` says so.
- **`/reset`, `/new`** and `/clear` with text after it are not sent: the agent takes them as a message and ignores them, with no reply and no error. (In the app, `/new` opens a new chat, or clears the chat for Codex and Antigravity.)
- **`/compact`** (with or without instructions) is sent: Orca compacts the conversation, and its result shows in the chat.
- **`/model`** and any other `/` line are sent as messages; the agent answers (Claude shows the current model and how to change it). To change the bot's model use `m` (see Model above); the app's `/model` opens that picker.

Home's WORKERS group lists only live workers (`bots.work.list` entries in state `working`; `◌` marks one that is idle) and its count is the number of rows. Finished, failed and stopped dispatches are not listed.

## Config

`~/.config/orca-tui/config.toml` (respects `XDG_CONFIG_HOME`). Every key is optional:

```toml
theme = "amber"        # a built-in id (see Themes below) or a custom name
nerd_font = true       # false: colored initials instead of Nerd Font provider icons
clipboard = "system"   # system (pbcopy/pbpaste; wl-clipboard, xclip or xsel on Linux) | osc52 (through the terminal, e.g. over SSH)
hyperlinks = "auto"    # auto | on | off: OSC 8 terminal hyperlinks

[poll]                 # milliseconds
chat_ms = 400          # focused chat
panes_ms = 2500        # other visible chat splits
bots_ms = 2000         # bots, chat lists, Home of the shown bot
terminal_ms = 1000     # terminal splits
usage_ms = 30000       # usage readings file

# Custom theme: any field left out comes from `base` (default amber).
# A custom name that matches a built-in id replaces that built-in.
[themes.dusk]
base = "gruvbox"
acc = "#ff8fab"
you = "#8ec07c"
border = "double"      # rounded | straight | double | thick | ascii
```

Theme fields (names follow the mock's CSS variables): `bg`, `bg2`, `fg`, `dim`, `faint`, `acc`, `acc2`, `warn`, `bad`, `ok`, `you`, `sel`, all `#rrggbb`, and `border`. An unknown `border` keeps the base theme's style and is reported once in the status line at start-up. The theme picker writes only the top-level `theme = …` line, so your comments and tables stay as they are.

### Themes

27 built-in themes, in picker order (the id goes in `theme = …` or `--theme`):

| Group | Themes (id) |
|---|---|
| Original | Amber (`amber`), Phosphor (`phosphor`), Catppuccin Mocha (`mocha`), Gruvbox (`gruvbox`) |
| Terminal classics | Dracula (`dracula`), Nord (`nord`), Solarized Dark (`solarized-dark`), Solarized Light (`solarized-light`, light), Tokyo Night (`tokyo-night`), One Dark (`one-dark`), Monokai (`monokai`), Rosé Pine (`rose-pine`), Everforest (`everforest`), Kanagawa (`kanagawa`), Catppuccin Latte (`catppuccin-latte`, light) |
| Hacker & retro | Green Rain (`green-rain`), Mainframe (`mainframe`), White Phosphor (`white-phosphor`), Amber CRT (`amber-crt`), Red Alert (`red-alert`), Cyber Neon (`cyber-neon`), Synthwave (`synthwave`), Retro Blue (`retro-blue`), Wasteland (`wasteland`) |
| Minimal | Mono Gray (`mono-gray`), High Contrast (`high-contrast`, WCAG AAA), Night (`night`) |

**Borders.** Each theme picks its border style, used for every border the TUI draws (columns, splits, pickers, overlays, the item card) and for the lines inside panes (input rule, sidebar tree, chat bar, usage meter, markdown quotes, rules and tables):

| Style | Looks like | Built-in themes |
|---|---|---|
| `rounded` (default) | `╭─╮ │ ╰─╯` | Amber, Catppuccin Mocha, Dracula, Tokyo Night, One Dark, Rosé Pine, Everforest, Kanagawa, Catppuccin Latte, Night |
| `straight` | `┌─┐ │ └─┘` | Phosphor, Gruvbox, Nord, Solarized Dark, Solarized Light, Monokai, Mono Gray |
| `double` | `╔═╗ ║ ╚═╝` | Cyber Neon, Synthwave, Retro Blue |
| `thick` | `┏━┓ ┃ ┗━┛` | Red Alert, High Contrast |
| `ascii` | `+-+ \| +-+` | Green Rain, Mainframe, White Phosphor, Amber CRT, Wasteland |

Every style draws one cell per glyph, so column widths, splits and mouse hit-testing (dragging a border) are identical in all of them. ASCII themes draw no box-drawing characters at all, which also helps fonts and terminals that render them badly.

Aliases: `catppuccin` (mocha), `gruv` (gruvbox), `latte`, `tokyonight`, `onedark`, `rosepine`, `hc` / `bw` (high-contrast), `mono` (mono-gray), plus `_` spellings of the hyphenated classics (`tokyo_night`, `solarized_dark`, …). The terminal classics use each scheme's published palette (licenses in `internal/theme/extra.go`). Where a published color is too faint to read, the nearest palette color or a lightened one is used instead. The hacker, retro and minimal themes are original.

`go run ./internal/theme/cmd/gallery` writes `docs/themes.html`: one card per theme, grouped, self-contained (no scripts, no network), with its border style. Open it to compare themes side by side. `-o <path>` writes it somewhere else.

The picker (`t`) lists the themes under their group headers, with custom themes under Custom. The list scrolls with the selection on short screens. Typing filters by name or id. Light themes (`solarized-light`, `catppuccin-latte`, or any custom theme with a light `bg`) render chat markdown from Glamour's light style, so code-block syntax colors stay readable.

The app also writes `~/.config/orca-tui/state.json`: column widths, collapsed sidebar and collapsed bots. Delete it to reset.

## Architecture

```
cmd/orca-tui        flags, wiring, --screen snapshot
internal/orca       everything about Orca: metadata file, socket client, typed structs,
                    SocketReader / CLIReader / FallbackReader, CLIWriter
internal/usage      orca-usage-readings.json → one session/weekly pair per provider
internal/clipboard  system clipboard commands (macOS, Wayland, X11) or OSC 52
internal/links      URL and markdown link detection, OSC 8, `open`/`xdg-open` for http/https/mailto
internal/theme      27 built-in palettes (groups, labels, licenses), custom themes, gallery
internal/config     config.toml (load, line-level theme save) and state.json
internal/layout     three-column width math: min widths, drag, grow, border hit-test
internal/split      tmux-like split tree: split, close, focus by direction, resize, dividers
internal/localterm  local terminals: the shell on a PTY, the VT emulator, safe cell rendering, stopping the session
internal/ui         Bubble Tea model: keys, mouse, polling, rendering (lipgloss + Glamour)
internal/fakeorca   tests only: a fake runtime socket and a fake CLI runner with invented data
internal/e2e        end-to-end tests: the real model and the built binary against internal/fakeorca
internal/e2ereal    read-only shape checks against a running Orca (build tag e2ereal, make e2e-real)
```

- **Reads** go to the runtime's Unix socket named in `orca-runtime.json` in Orca's data directory (see Install): one connection per request, one JSON line each way. The metadata is re-read after a connection failure (Orca may have restarted with a new socket and token). If the socket fails for a transport or parse reason, the same read runs through `orca <cmd> --json`, which returns the same envelope; the status line then shows `via cli`. A runtime rejection (`ok:false`) is shown as-is, since the CLI would get the same answer.
- **Methods used:** `status.get`, `bots.list` (its order is the sidebar order), `bots.chats` (titles, and every chat for `c`), `bots.chatTree` (the GUI's sidebar source: which chats are listed, their order, the older fold), `agent.list` (one call gives every live chat and its state, for the sidebar dots), `agent.read`, `bots.items.list` (open items, plus the last 20 done), `bots.items.show` (an item card's latest comment; the item is named by its number as a string), `bots.work.list`, `orchestration.workerRead` (worker splits), `agentSession.modelCatalog` (the model selector), `terminal.list`, `terminal.read` (`screen: true`), `worktree.show` (the workspace directory for `ctrl+b c`).
- **Polling**, since external clients have no event subscription: only what is visible is polled, and a read still in flight is not repeated. Collapsed bots refresh their chat list every fourth tick.
- **Writes** go through the `orca` CLI behind the `orca.Writer` interface: `orca agent send` (Enter in INSERT mode), the Needs you answer (option keys, after a `y`/`n` confirmation), `orca bot set` (the model selector, after a `y`/`n` confirmation) and `orca terminal send` (a terminal line; Ctrl+C is the ETX byte `\x03` sent without `--enter`, which the CLI writes to the PTY verbatim). Each argument is passed to the process directly (no shell), so quotes and `$` arrive unchanged; text and titles use the `--text=<value>` form because the CLI's parser would read a value starting with `--` as another flag.
- **One write uses the socket:** `/clear`. It calls `agentSession.conversationCommand`, the internal method behind the app's `/clear`, with the same token as the reads, after reading `agentSession.options` (does this chat offer `clear`?) and `agentSession.history` (its runtime fence). An Orca update can remove or change the method: the TUI then says this version doesn't offer it and sends nothing in its place.
- The auth token is only ever put in the request line; it never appears in errors, logs or the UI.

## Tests

```sh
go test ./...
go vet ./...
```

Tests never touch the real Orca: the socket client runs against a fake Unix-socket server, CLI reads and writes against a fake runner, and the UI tests feed data messages to the model and drive it with key and mouse messages.

**End-to-end** (`make e2e`, also part of `make check`): `internal/fakeorca` is a fake runtime (a Unix socket in a temp dir speaking the real line protocol, a 0600 metadata file, invented fixture data it can change between polls, and faults: drop, hang, error, go down and come back) plus a fake CLI runner that records every call. `internal/e2e` wires the real stack the way `cmd/orca-tui` does (socket client, CLI fallback, CLI writer) and drives the real Bubble Tea model with key and mouse messages, reading the rendered frame. Timers go through `ui.Options.Tick`, so the tests fire polls by hand and never sleep. The flows covered: first paint, picking a bot and a chat, sending (and a failed send putting the text back), answering Needs you, splitting and moving focus with the arrows, copy and paste, the theme and model pickers, resizing and collapsing columns, socket down → CLI fallback → socket back, runtime errors, hangs and data changing between polls, and hostile escape sequences from the runtime never reaching the screen. Local terminals run for real: `ctrl+b c` starts `/bin/sh -i` on a PTY in a temporary workspace, and the tests type into it, run `less`, `vim` (the system one), `htop` and `top`, check colors reach the frame as SGR, that hostile output (OSC 52, OSC 8, titles, DCS, bidi, C1) never does, that the shell follows the window size, that heavy output (`yes | head -n 200000`) keeps the UI answering, and that quitting stops the shell and its background jobs. `internal/localterm` has its own tests with real PTYs (key encoding, bracketed paste, resize, exit codes, killing jobs that ignore `SIGHUP`, foreground detection, bounded scrollback, coalesced repaints) and `internal/ui` drives the model the same way. `cmd/orca-tui` has a smoke test for its flags and `--screen`.

**The binary, end to end** (`internal/e2e/binary_test.go`, part of `make e2e` and of the race run): the tests build `cmd/orca-tui` once (with `-race` under the race detector), start it on a real PTY and read the screen with the `cvt` emulator, against `internal/fakeorca`: the fake socket plus a fake `orca` executable put first on `PATH`, so CLI reads and writes go through the real `ExecRunner`. `HOME`, the config, the state file and the clipboard commands are temporary fakes; the owner's Orca, config and clipboard are never touched. They cover the first paint, clicking and typing, sending (and a failed send), following `SIGWINCH`, a local terminal, quitting with `q`, `SIGTERM` and `SIGHUP`, a panic in `Update` and in a background goroutine, the command line (`-h`, a bad flag, `--screen`) and running with no runtime (reads through the CLI). Every exit is checked the same way: termios as before, alternate screen, mouse modes and bracketed paste off, cursor visible, and no process left behind (a job that ignores `SIGHUP` proves the shutdown ran). The binary runs under a small `sh` holding the session, so the terminal is still readable after it exits. The panic trigger lives only in a build with the `e2ehooks` tag (`cmd/orca-tui/e2ehooks.go`); a test checks the release build has none. Waits are on conditions with deadlines, never fixed sleeps.

**Against the real Orca** (`make e2e-real`, not part of `make test` or `make check`): `internal/e2ereal` checks, read-only, that the structure and JSON types the TUI decodes match what the running Orca sends, over the socket and through the CLI, and that agent mail still parses. Only an explicit list of read methods and CLI commands can run; anything else is refused before it reaches Orca. It compares shapes (field paths and JSON types), never values, and on failure it prints only the method, the field path and the types: no names, texts, ids or tokens, and nothing is saved. If Orca is not running it fails and says so. The same shape check runs against `internal/fakeorca`, so the fake follows the real runtime. Known differences of the CLI from the socket (`status --json` has no `runtimeId`; `bot list --json` has no `chatSessionId` and no `needsYou`, among others) are listed in the test and logged, not failed.

## Known limits

- **Needs you answers** are sent as a chat message to the item's chat (`#12 → <question>: <option>`). Orca 1.4.313 has no CLI verb for the owner clicking a reply button, so the bot reads the answer like any message. The write path is only exercised by tests with a fake runner. The app itself records an answer on the item with `bots.items.owner.comment` (for one question, `text` is the option label; with several, `<question> → <label>`; `questionId` is the item's `question.eventId`, such as `e7`), but the runtime refuses every `bots.items.owner.*` method from the socket ("Only your owner changes items this way, in Orca."): socket requests carry no caller, and those methods require the app's own window as the caller. Checked on 1.4.313 with the read-only `bots.items.owner.show`.
- **Message times** are not shown: `agent.read` entries carry no timestamps.
- **Orca terminal splits** (from the picker) still mirror the rendered screen (`terminal.read` screen mode, colors dropped) and take input one line at a time; closing such a split does not close the Orca terminal. For full-screen programs use a local terminal (`ctrl+b c`).
- **Local terminals** live only as long as the TUI: they are not Orca terminals, so the Orca app does not see them, and quitting stops them. The mouse reaches a program only as the wheel: clicks and drags stay with the TUI (selection, focus). Selection and copy mode cover what the pane shows, not the scrollback above it (scroll first). Kitty keyboard protocol and `modifyOtherKeys` are not encoded (keys go out as xterm sends them by default), and images (sixel, kitty graphics) are not drawn.
- **Line-mode history** of Orca terminals lives in memory only and is lost when the TUI quits.
- **Provider icons** need a Nerd Font; set `nerd_font = false` otherwise.
- **Selection** is pinned to line positions, so a poll that changes a pane's content (new messages trimming the top of a long chat, a terminal scrolling) can shift what is highlighted. A drag selects only what is on screen: it does not auto-scroll; use copy mode for longer ranges. Soft-wrapped lines copy as separate lines unless the whole message is selected.
- **Suggestions** in Home are a placeholder: the runtime has no read method for them.
- Polling means changes show up after up to one interval (400 ms for the focused chat, 2 s for bots and Home).
- The `orca … --json` fallback starts a process per read, so it is much slower than the socket.
- **Model selector over the CLI:** `orca bot list --json` leaves out `launch` and `chatAgent`, which the socket's `bots.list` does return. In `--cli` mode, or while reads fall back to the CLI, the selector therefore shows "agent default" and the chat header shows no model. The catalog and the change itself still work.
- **CLI fallback is thinner than the socket:** `orca bot list --json` has no `chatSessionId`, `needsYou`, workspace, `launch` or sidebar view, and `orca status --json` no `runtimeId`. While reads go through the CLI, a bot's Home opens once its chats arrive (not from the bot row), the Needs you counts in the sidebar are missing, and `ctrl+b c` has no bot workspace to start in.
- **Model changes** are only tested with a fake runner: `orca bot set` has never been run against a real Orca from this TUI.
- **`/clear` depends on an internal method** and can stop working after an Orca update. Tested on Orca 1.4.329 with a throwaway Claude chat: clearing it, and the refusal while the agent works. Other agents, and a chat with background tasks or a question open, were not tried.
- **Sidebar older fold:** the GUI also waits a day after a tab was last focused and holds chats whose workspace is open. The runtime does not expose either, so a chat can fold under `N older` here a little earlier than in the GUI.

## Phase 2

- A proper owner-side answer for Needs you, once Orca exposes one.
- Suggestions, once the runtime has a read method.
- `/` filter in the sidebar and Home (in the mock's help).
- Message timestamps, if `agent.read` starts returning them.
- Paired (remote) Orca servers through the websocket transport.

## Development checks

`make check` runs everything to run before a commit: `gofmt`, `go vet`, `staticcheck`, the tests with the race detector, and `govulncheck`. Other targets: `make test`, `make e2e` (end-to-end suite, the binary tests and the `cmd/orca-tui` smoke test, with the race detector; it also runs inside `make check`), `make e2e-real` (read-only checks against the Orca you have running; see Tests), `make cover`, `make run`, `make gallery`, `make release-check` and `make snapshot` (see Releases). `staticcheck`, `govulncheck` and GoReleaser run with `go run` at versions pinned in the Makefile; none of them is in `go.mod`.

## Hardening notes

- **Local terminals** never pass the program's bytes to your terminal: output goes into the emulator, and the pane is drawn from its cells with SGR color/attribute sequences built by the TUI, nothing else. Window titles, OSC 52 clipboard writes, OSC 8 links, DCS/APC strings and every other control sequence stop at the emulator; a cell holding a control or bidi character is drawn blank. Input waiting for a program that does not read is capped at 8 MiB, the scrollback at 2,000 lines, and repaints at one per frame, so heavy output neither freezes the UI nor grows memory without bound.
- Every string read from Orca (chat text, titles, terminal screens) goes through `orca.CleanText` when it is decoded: ANSI/OSC sequences, control characters and Unicode bidi overrides are removed, so text a bot received from elsewhere cannot set your clipboard, plant a hyperlink or repaint the screen. Error replies are cleaned too, and the status line, the `offline:` badge and what `orca-tui` prints on stderr are cleaned again where they are drawn. Pasted text (chat input, Orca terminal line, picker filters) is cleaned the same way, and so are provider names from the usage file (a series without a provider is skipped).
- The runtime metadata file (which holds the auth token and names the socket) is refused if another user owns it or could write it.
- Writes run with a 20 s timeout (reads: 4 s), because a write reported as failed puts its text back in the input and a tight limit would invite sending it twice. A long paste gets that timeout per chunk, not for the whole paste.
- One reply from the socket is capped at 32 MiB (`orca.DefaultMaxReply`); past that the read fails with `reply too large` instead of buffering a runaway line.
- The caches are bounded for long sessions: conversations (32), terminal screens with their line state (16), worker outputs (16), rendered markdown messages (400) and Glamour renderers (8), least recently used out first. Whatever a pane on screen shows is never evicted, and entries for chats, terminals, workers and bots that the latest list no longer has are dropped.
- The `orca` CLI is found through `ORCA_CLI_COMMAND` (an absolute path), then `PATH`, then the app bundle (`/Applications/Orca.app/Contents/Resources/bin/orca`), so the TUI also works in a terminal opened outside Orca.
- While reads fall back to the CLI, polling is four times slower.

## Releases

Versions follow [Semantic Versioning](https://semver.org/) and are tagged `vMAJOR.MINOR.PATCH`; the git tag is the only place the version lives (the release build stamps it into the binary). While the version is 0.x, as SemVer and Go's module rules allow, a **minor** release (0.2.0) carries new features and any breaking change (config keys, flags, key bindings, behavior) and a **patch** release (0.1.1) only fixes bugs. Changes are listed in [CHANGELOG.md](CHANGELOG.md), in the [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

CI (`.github/workflows/ci.yml`) runs on every push to `main` and every pull request: gofmt, vet, staticcheck and govulncheck; the tests with the race detector on macOS and Linux with the two supported Go releases; and a snapshot release build. Pushing a tag runs `.github/workflows/release.yml`: the same checks, then [GoReleaser](https://goreleaser.com) builds the binaries (macOS and Linux, amd64 and arm64), the archives (binary, `LICENSE`, `THIRD_PARTY_NOTICES`, README and changelog) and `checksums.txt`, and publishes a GitHub Release whose notes are that version's section of the changelog. A tag with a suffix (`v0.2.0-rc.1`) becomes a pre-release.

To release:

1. Move the entries under `## [Unreleased]` in `CHANGELOG.md` to a new `## [X.Y.Z] - YYYY-MM-DD` section (today's date), update the links at the bottom, and commit on `main`.
2. Check locally: `make check`, `make release-check`, `make snapshot` (binaries land in `dist/`, which git ignores), and `scripts/release-notes.sh vX.Y.Z` prints the notes.
3. Tag with an annotated tag and push it: `git tag -a vX.Y.Z -m "vX.Y.Z"` then `git push origin vX.Y.Z`. The release job refuses a lightweight tag, a non-SemVer tag and a version without a dated changelog section.
4. Once the release is up: `GOPROXY=proxy.golang.org go list -m github.com/marksabbath/orca-tui@vX.Y.Z` makes the version known to the Go module proxy, so `go install …@latest` finds it.
5. Homebrew: [marksabbath/homebrew-tap](https://github.com/marksabbath/homebrew-tap) checks for a new stable release every six hours (pre-releases are skipped), moves the formula to its source tarball and sha256, and lands the change only after the tap's CI builds and tests it on macOS. To have it sooner, run its "Update orca-tui" workflow by hand. No secret links the two repositories.

A published tag is never moved or reused: a fix goes out as the next patch version.

## License

[0BSD](LICENSE) (BSD Zero Clause): use, copy, modify and distribute it for any purpose, with or without fee, no attribution required. The Go standard library and the modules it embeds keep their own licenses (BSD-3-Clause, MIT and, for `charm.land/cvt`, Apache-2.0); every release archive carries them in `THIRD_PARTY_NOTICES`, generated from the build graph at release time (`scripts/third-party-notices.sh`). If you distribute your own build, ship that file with it. The color values of the terminal-classic themes come from the published schemes credited in `internal/theme/extra.go`.
