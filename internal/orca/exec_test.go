package orca

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCLI writes an executable script standing in for `orca`.
func fakeCLI(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "orca")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// Arguments reach the CLI as separate argv elements, untouched: no shell
// sees quotes, $, spaces or a leading --.
func TestExecRunnerPassesArgumentsVerbatim(t *testing.T) {
	r := ExecRunner{Binary: fakeCLI(t, `for a in "$@"; do printf '[%s]' "$a"; done`)}
	out, err := r.Run(context.Background(), "agent", "send", "--text=$(touch x) 'q' \"d\" ; ls", "--id=c 1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	want := `[agent][send][--text=$(touch x) 'q' "d" ; ls][--id=c 1][--json]`
	if string(out) != want {
		t.Fatalf("argv seen by the CLI:\n%s\nwant\n%s", out, want)
	}
}

// A failing CLI that still printed its JSON envelope hands it back, so the
// runtime's own error message reaches the user.
func TestExecRunnerReturnsTheEnvelopeOfAFailingCommand(t *testing.T) {
	r := ExecRunner{Binary: fakeCLI(t, `echo '{"id":"1","ok":false,"error":{"code":"not_found","message":"no such chat"}}'; exit 1`)}
	w := &CLIWriter{Runner: r}
	err := w.SendMessage(context.Background(), "c1", "hello")
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != "not_found" || !strings.Contains(err.Error(), "no such chat") {
		t.Fatalf("err = %v", err)
	}
}

// A failing CLI with nothing on stdout is an error naming the command, but
// not its arguments (the message text, ids).
func TestExecRunnerFailureNamesTheCommandOnly(t *testing.T) {
	r := ExecRunner{Binary: fakeCLI(t, `echo "boom" >&2; exit 3`)}
	_, err := r.Run(context.Background(), "agent", "send", "--id=c-secret", "--text=private words", "--json")
	if err == nil {
		t.Fatal("exit 3 without output is an error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "orca agent send: ") || strings.Contains(msg, "private") || strings.Contains(msg, "c-secret") {
		t.Fatalf("err = %q", msg)
	}
	if _, err := (ExecRunner{Binary: fakeCLI(t, "exit 1")}).Run(context.Background(), "status"); err == nil || !strings.HasPrefix(err.Error(), "orca status: ") {
		t.Fatalf("one-word command: %v", err)
	}
}

// Cancelling the context stops a CLI that hangs.
func TestExecRunnerStopsOnCancel(t *testing.T) {
	r := ExecRunner{Binary: fakeCLI(t, `exec sleep 30`)}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := r.Run(ctx, "bot", "list", "--json")
	if err == nil {
		t.Fatal("a cancelled command is an error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("returned after %v: the CLI was not stopped", d)
	}
}

// A missing binary is an error, not a panic.
func TestExecRunnerMissingBinary(t *testing.T) {
	_, err := ExecRunner{Binary: filepath.Join(t.TempDir(), "no-orca")}.Run(context.Background(), "status", "--json")
	if err == nil || !strings.HasPrefix(err.Error(), "orca status --json: ") {
		t.Fatalf("err = %v", err)
	}
}

// With no Binary set, the runner finds `orca` on PATH (ORCA_CLI_COMMAND
// unset). The choice is made once per process, so the test starts from a
// fresh choice and puts the process's back after.
func TestExecRunnerFindsOrcaOnPATH(t *testing.T) {
	saved := defaultBinary
	defaultBinary = sync.OnceValue(findBinary)
	t.Cleanup(func() { defaultBinary = saved })
	bin := fakeCLI(t, `echo found-on-path`)
	t.Setenv("ORCA_CLI_COMMAND", "")
	t.Setenv("PATH", filepath.Dir(bin)+":/usr/bin:/bin")
	out, err := ExecRunner{}.Run(context.Background(), "status", "--json")
	if err != nil || strings.TrimSpace(string(out)) != "found-on-path" {
		t.Fatalf("out %q err %v", out, err)
	}
}
