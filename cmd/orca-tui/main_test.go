package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/marksabbath/orca-tui/internal/fakeorca"
	"github.com/marksabbath/orca-tui/internal/orca"
)

func smokeFixture() fakeorca.Fixture {
	return fakeorca.Fixture{
		Bots:     []orca.Bot{{ID: "b-atlas", Name: "Atlas", Agent: "claude", ChatSessionID: "c-atlas-home"}},
		NeedsYou: map[string]int{},
		Chats:    map[string][]orca.Chat{"b-atlas": {{ID: "c-atlas-home", Title: "Home", Home: true}}},
		Convs: map[string]orca.Conversation{"c-atlas-home": {State: "idle", Entries: []orca.Entry{
			{Kind: "message", Role: "assistant", Text: "Smoke test reply."}}}},
		States:    map[string]string{"c-atlas-home": "idle"},
		Terminals: []orca.Terminal{{Handle: "term_build", Title: "build shell"}},
		Screens:   map[string][]string{"term_build": {"$ make", "ok"}},
	}
}

// smoke runs the command with a fake runtime and fake CLI.
func smoke(t *testing.T, args ...string) (string, string, *fakeorca.Runtime, *fakeorca.CLI, error) {
	t.Helper()
	rt := fakeorca.Start(t, smokeFixture())
	cli := fakeorca.NewCLI(rt)
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir) // state.json goes here, never to the real config
	oldRunner, oldUsage := newRunner, defaultUsagePath
	newRunner = func() orca.Runner { return cli }
	defaultUsagePath = func() string { return filepath.Join(dir, "no-usage.json") }
	t.Cleanup(func() { newRunner, defaultUsagePath = oldRunner, oldUsage })

	base := []string{"--runtime", rt.MetaPath, "--config", filepath.Join(dir, "config.toml")}
	var out, errOut bytes.Buffer
	err := run(append(base, args...), &out, &errOut)
	return out.String(), errOut.String(), rt, cli, err
}

func TestScreenPrintsOneReadOnlyFrame(t *testing.T) {
	out, _, rt, cli, err := smoke(t, "--screen", "--width", "100", "--height", "20", "--bot", "atlas")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 20 {
		t.Fatalf("%d lines, want 20:\n%s", len(lines), out)
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w != 100 {
			t.Fatalf("line of %d cells, want 100: %q", w, l)
		}
	}
	for _, s := range []string{"ATLAS · HOME", "Smoke test reply."} {
		if !strings.Contains(out, s) {
			t.Fatalf("%q missing:\n%s", s, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Fatal("without --color the frame is plain text")
	}
	if rt.Count("bots.list") == 0 {
		t.Fatal("the frame was not read from the runtime socket")
	}
	if len(cli.Writes()) != 0 || len(cli.Calls()) != 0 {
		t.Fatalf("--screen must not run the CLI while the socket works: %q", cli.Calls())
	}
}

func TestScreenWithATerminalAndATheme(t *testing.T) {
	out, _, _, _, err := smoke(t, "--screen", "--width", "120", "--height", "20", "--terminal", "term_build", "--theme", "green-rain")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "TERM · BUILD SHELL") || !strings.Contains(out, "$ make") {
		t.Fatalf("terminal split missing:\n%s", out)
	}
	for _, r := range out {
		if r >= 0x2500 && r <= 0x257f {
			t.Fatalf("green-rain is an ASCII theme, got %q", r)
		}
	}
}

func TestCLIFlagReadsThroughTheCLI(t *testing.T) {
	out, _, rt, cli, err := smoke(t, "--screen", "--cli", "--width", "100", "--height", "16")
	if err != nil {
		t.Fatal(err)
	}
	if rt.Count("bots.list") != 0 {
		t.Fatal("--cli must not use the socket")
	}
	if len(cli.Reads()) == 0 || !strings.Contains(out, "Atlas") {
		t.Fatalf("reads %q\n%s", cli.Reads(), out)
	}
	if len(cli.Writes()) != 0 {
		t.Fatal("--screen never writes")
	}
}

func TestColorFlagKeepsEscapes(t *testing.T) {
	out, _, _, _, err := smoke(t, "--screen", "--color", "--width", "80", "--height", "12")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Fatal("--color keeps ANSI colors")
	}
}

func TestBadFlags(t *testing.T) {
	_, errOut, _, _, err := smoke(t, "--no-such-flag")
	if err == nil || !strings.Contains(errOut, "no-such-flag") {
		t.Fatalf("err %v, stderr %q", err, errOut)
	}
	_, errOut, _, _, err = smoke(t, "-h")
	if !errors.Is(err, flag.ErrHelp) || !strings.Contains(errOut, "-screen") {
		t.Fatalf("-h: err %v, stderr %q", err, errOut)
	}
	_, _, _, _, err = smoke(t, "--width", "abc")
	if err == nil {
		t.Fatal("a non-numeric width is an error")
	}
}

func TestBadFlagsAreUsageErrors(t *testing.T) {
	_, _, _, _, err := smoke(t, "--no-such-flag")
	var u usageError
	if !errors.As(err, &u) {
		t.Fatalf("want a usageError (exit 2, no second message), got %T %v", err, err)
	}
}

// Without a terminal on stdout and without --width/--height, the frame is
// 160×45.
func TestScreenDefaultSizeWithoutATerminal(t *testing.T) {
	out, _, _, _, err := smoke(t, "--screen")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 45 || ansi.StringWidth(lines[0]) != 160 {
		t.Fatalf("%d lines of %d cells, want 45 of 160", len(lines), ansi.StringWidth(lines[0]))
	}
}

// An unknown clipboard in the config is reported (cleaned) and the system
// clipboard is used.
func TestUnknownClipboardIsReportedAndReplaced(t *testing.T) {
	rt := fakeorca.Start(t, smokeFixture())
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	cfg := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfg, []byte("clipboard = \"carrier-pigeon\\u001b[2J\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cli := fakeorca.NewCLI(rt)
	oldRunner, oldUsage := newRunner, defaultUsagePath
	newRunner = func() orca.Runner { return cli }
	defaultUsagePath = func() string { return filepath.Join(dir, "no-usage.json") }
	t.Cleanup(func() { newRunner, defaultUsagePath = oldRunner, oldUsage })
	var out, errOut bytes.Buffer
	if err := run([]string{"--runtime", rt.MetaPath, "--config", cfg, "--screen", "--width", "80", "--height", "10"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "using the system clipboard") || strings.Contains(errOut.String(), "\x1b") {
		t.Fatalf("stderr = %q", errOut.String())
	}
	if !strings.Contains(out.String(), "Atlas") {
		t.Fatal("the frame is still drawn")
	}
}

// The flag package turns a `quoted` word of a usage text into the argument
// name shown by -h, which would make the boolean --cli look like it takes one.
func TestHelpShowsCLIAsABooleanFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-h"}, &out, &errOut); err != errHelp {
		t.Fatalf("-h: %v", err)
	}
	help := errOut.String()
	if !strings.Contains(help, "\n  -cli\n") {
		t.Errorf("-cli is shown with an argument:\n%s", help)
	}
	if !strings.Contains(help, "orca ... --json") {
		t.Errorf("the -cli description lost the command it runs:\n%s", help)
	}
}
