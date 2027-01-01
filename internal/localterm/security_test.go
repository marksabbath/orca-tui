package localterm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHelperSleep is not a test: TestBusyNameIsCleaned runs a copy of
// the test binary under a hostile name, and this keeps it in the
// foreground for a while.
func TestHelperSleep(t *testing.T) {
	if os.Getenv("LOCALTERM_HELPER_SLEEP") != "1" {
		t.Skip("helper process only")
	}
	time.Sleep(30 * time.Second)
}

// B1: the foreground program's name (a file name: any bytes) is drawn in
// the pane title and the quit question, so control characters are dropped.
func TestBusyNameIsCleaned(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	src, err := os.ReadFile(self)
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "\x1b]0;PWN\x07x")
	if err := os.WriteFile(bin, src, 0o700); err != nil {
		t.Fatal(err)
	}
	// An interactive shell runs it as a foreground job; the path comes in
	// a variable so no control character is typed.
	term := start(t, Options{Argv: []string{"/bin/sh", "-i"}, Env: []string{
		"PATH=/usr/bin:/bin", "HOME=" + dir, "PS1=$ ", "ENV=/dev/null", "B=" + bin, "LOCALTERM_HELPER_SLEEP=1"}})
	waitText(t, term, "$")
	term.SendText("\"$B\" -test.run=TestHelperSleep\r")
	var got string
	// Between fork and exec the foreground job is still the shell ("sh"),
	// a window that is wider on Linux: wait for the program itself.
	waitFor(t, 10*time.Second, "the program in the foreground", func() bool {
		n, busy := term.Busy()
		got = n
		return busy && n != "sh"
	})
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("busy name carries control characters: %q", got)
	}
	if !strings.Contains(got, "PWN") {
		t.Fatalf("the printable part stays: %q", got)
	}
}

// I3: the agent session and pairing identity of the environment the TUI
// runs in do not reach the shell; API keys and user settings do.
func TestEnvironDropsAgentSessionAndPairing(t *testing.T) {
	env := Environ([]string{
		"CLAUDE_CODE_SESSION_ID=s", "CLAUDE_CODE_MESSAGING_TOKEN=tok", "CLAUDE_CODE_MESSAGING_SOCKET=/tmp/s",
		"ORCA_PAIRING_CODE=orca://pair?x", "ORCA_REMOTE_PAIRING=1",
		"ANTHROPIC_API_KEY=k", "ORCA_ENVIRONMENT=local", "EDITOR=vim", "CLAUDE_CONFIG_DIR=/c",
	})
	got := map[string]bool{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		got[k] = true
	}
	for _, k := range []string{"CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_MESSAGING_SOCKET", "ORCA_PAIRING_CODE", "ORCA_REMOTE_PAIRING"} {
		if got[k] {
			t.Errorf("%s should be dropped", k)
		}
	}
	for _, k := range []string{"ANTHROPIC_API_KEY", "ORCA_ENVIRONMENT", "EDITOR", "CLAUDE_CONFIG_DIR"} {
		if !got[k] {
			t.Errorf("%s should be kept", k)
		}
	}
}
