# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
While the version is 0.x, a minor release may change behavior (see Releases in the README).

## [Unreleased]

## [0.1.0] - 2027-01-01

First public release.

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

[Unreleased]: https://github.com/marksabbath/orca-tui/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/marksabbath/orca-tui/releases/tag/v0.1.0
