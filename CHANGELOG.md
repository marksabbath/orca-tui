# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
While the version is 0.x, a minor release may change behavior (see Releases in the README).

## [Unreleased]

## [0.1.2] - 2027-01-01

### Added

- Homebrew tap for macOS: `brew install marksabbath/tap/orca-tui` builds the latest release from source ([marksabbath/homebrew-tap](https://github.com/marksabbath/homebrew-tap)).

### Fixed

- `/clear` clears the conversation in the same chat, as in Orca's app: the agent starts from an empty context, without a `y`/`n` question, in any chat. It used to go out as a message, which `orca agent send` refuses, so the status line showed a raw `write failed: agent send: … can't run /clear on a chat` error. No CLI command clears a chat, so this is the one write that uses the runtime's socket (`agentSession.conversationCommand`, internal to Orca, tested on 1.4.329). If an Orca update removes or changes it, `/clear` says so and sends nothing. `/reset`, `/new` and `/clear` with text, which the agent ignores, are not sent either. `/compact` and `/model` still go out as before.
- Typing into a local terminal no longer falls behind on a busy machine. The TUI drew a whole frame after every message, even for the polls that bring the same data back several times a second and for keys that only go to the shell. It now draws only when something on screen changed (or the clock moved), so an idle TUI draws about once a second instead of after every poll.

## [0.1.1] - 2027-01-01

First release with binaries. v0.1.0 was tagged but never released: its release build stopped on the bug fixed here, so it has no binaries. Everything listed under 0.1.0 in CHANGELOG.md ships in 0.1.1.

### Fixed

- macOS: closing a local terminal whose job ignores hangup no longer kills a terminal opened in the next second. The cleanup matched processes by PTY device, which macOS reuses at once; it now also checks their session.

## [0.1.0] - 2027-01-01

Tagged only, never released (no binaries): the release build stopped on a macOS bug, fixed in 0.1.1.

### Added

- Three-column terminal UI for a local Orca app: bots and their chats, the chat, each bot's Home (Needs you, in progress, waiting, workers, done) and provider usage.
- Reads from the Orca runtime socket, with a fallback to `orca … --json` (`--cli` forces it); writes through the `orca` CLI.
- Vim-like normal and insert modes and tmux-style `Ctrl+b` splits, focus and resizing; mouse focus, border dragging and wheel scrolling.
- Sending messages, answering Needs you items (with a confirmation) and an item card over the chat.
- Orca terminals in line mode and local terminals (`Ctrl+b c`): your shell on a PTY, drawn through a VT emulator.
- Agent mail shown under its sender, with collapsible details.
- Model and effort selector for a bot.
- Mouse selection, copy mode, paste (long pastes in chunks), link picker and OSC 8 links.
- 27 built-in themes with five border styles, custom themes and a theme gallery (`docs/themes.html`).
- `--screen` for a one-frame read-only snapshot, and `--version`.
- macOS and Linux (amd64 and arm64). On Linux, Orca's data directory is found as the `orca` CLI finds it (`$XDG_CONFIG_HOME/orca`), the clipboard uses wl-clipboard, xclip or xsel, and links open with `xdg-open`.
- Release archives with the licenses of every embedded dependency (`THIRD_PARTY_NOTICES`).

[Unreleased]: https://github.com/marksabbath/orca-tui/compare/v0.1.2...HEAD
[0.1.2]: https://github.com/marksabbath/orca-tui/releases/tag/v0.1.2
[0.1.1]: https://github.com/marksabbath/orca-tui/releases/tag/v0.1.1
[0.1.0]: https://github.com/marksabbath/orca-tui/tree/v0.1.0
