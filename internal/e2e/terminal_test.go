package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Local terminals (ctrl+b c): the real model, a real PTY and real
// programs, all harmless. Nothing is written to Orca.

func startShell(t *testing.T, s setup) *harness {
	t.Helper()
	h := newHarness(t, fixture(), s)
	h.keys("ctrl+b", "c")
	h.expect("TERM · ATLAS · WORKSPACE")
	h.waitText("$")
	return h
}

func TestCtrlBCOpensARealShellInTheWorkspace(t *testing.T) {
	h := startShell(t, setup{})
	h.expect("keys go to the shell")
	h.typeLine(`test "$(pwd -P)" = "` + h.workspace + `" && echo IN-WORK$((1))SPACE`)
	h.waitText("IN-WORK1SPACE")

	// Colors reach the frame as SGR (and only as SGR).
	h.typeLine(`printf '\033[31mROSSO\033[0m\n'`)
	h.waitText("ROSSO")
	if !regexp.MustCompile(`\x1b\[[0-9;]*\b31\b[0-9;]*mROSSO`).MatchString(h.raw()) {
		t.Fatal("red output lost its color")
	}

	// Ctrl+C interrupts the program, it does not quit the TUI.
	h.typeLine("sleep 30")
	h.waitFor("sleep to run", func() bool { return strings.Contains(h.text(), "● sleep") })
	h.keys("ctrl+c")
	if h.quit {
		t.Fatal("ctrl+c in a terminal must not quit")
	}
	h.waitFor("the prompt back", func() bool { return strings.Contains(h.text(), "shell") && !strings.Contains(h.text(), "● sleep") })

	if w := h.cli.Writes(); len(w) != 0 {
		t.Fatalf("a local terminal writes nothing to Orca: %q", w)
	}
}

func TestFullScreenProgramsWork(t *testing.T) {
	h := startShell(t, setup{})
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	if err := os.WriteFile(filepath.Join(h.workspace, "lines.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("less", func(t *testing.T) {
		if _, err := exec.LookPath("less"); err != nil {
			t.Skip("no less")
		}
		h.typeLine("less lines.txt")
		h.waitText("line 001")
		h.keys("G")
		h.waitText("line 300")
		h.keys("q")
		h.waitFor("less to leave", func() bool { _, _, ok := h.find("line 300"); return !ok })
		h.expect("less lines.txt")
	})

	t.Run("vim", func(t *testing.T) {
		// The system vim: a Homebrew vim may be broken by a missing dylib.
		vim := "/usr/bin/vim"
		if _, err := os.Stat(vim); err != nil {
			t.Skip("no /usr/bin/vim")
		}
		h.typeLine(vim + " -u NONE -N -n note.txt")
		h.waitText("note.txt")
		h.keys("i", "hello from vim", "esc", ":wq", "enter")
		h.waitFor("note.txt to be written", func() bool {
			b, err := os.ReadFile(filepath.Join(h.workspace, "note.txt"))
			return err == nil && string(b) == "hello from vim\n"
		})
		// vim writes before it leaves: wait for the shell's screen to come
		// back, or the next keys go to a vim that is still exiting.
		h.waitText(vim + " -u NONE")
	})

	t.Run("htop", func(t *testing.T) {
		if _, err := exec.LookPath("htop"); err != nil {
			t.Skip("no htop")
		}
		h.typeLine("htop")
		h.waitText("Load average")
		h.keys("q")
		h.waitFor("htop to leave", func() bool { _, _, ok := h.find("Load average"); return !ok })
	})

	t.Run("top", func(t *testing.T) {
		if _, err := exec.LookPath("top"); err != nil {
			t.Skip("no top")
		}
		h.typeLine("top")
		h.waitText("PID")
		h.keys("q")
		h.waitFor("top to leave", func() bool {
			_, py, ok := h.find("PID")
			if !ok {
				return true // a top on the alternate screen is gone (macOS)
			}
			// procps top (Linux) leaves its last screen on the main one: the
			// shell prompt comes back below it.
			rows := h.screen()
			for y := py + 1; y < len(rows); y++ {
				if strings.Contains(rows[y], "│ $ ") {
					return true
				}
			}
			return false
		})
	})
}

func TestHostileShellOutputNeverReachesTheHost(t *testing.T) {
	h := startShell(t, setup{})
	script := `printf '\033]52;c;aGVsbG8=\007\033]8;;https://evil.example\033\\LINK\033]8;;\033\\\033]0;pwned\007\033P+q544e\033\\ \342\200\256bidi\302\233 HOSTILE-END\n'`
	if err := os.WriteFile(filepath.Join(h.workspace, "hostile.sh"), []byte(script+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.typeLine("sh hostile.sh")
	h.waitText("HOSTILE-END")
	raw := h.raw()
	for _, bad := range []string{"\x1b]", "\x1bP", "\x07", "\u202e", "\u009b", "aGVsbG8", "evil.example", "pwned"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("the frame carries %q", bad)
		}
	}
	if rest := sgrOnly.ReplaceAllString(raw, ""); strings.Contains(rest, "\x1b") {
		t.Fatal("only SGR sequences may reach the host terminal")
	}
	h.expect("LINK")
}

func TestTheShellFollowsTheWindowSize(t *testing.T) {
	h := startShell(t, setup{})
	size := func() (int, int) {
		cols, rows := 0, 0
		for _, t := range localtermSizes(h) {
			cols, rows = t[0], t[1]
		}
		return cols, rows
	}
	cols, rows := size()
	h.typeLine("stty size")
	h.waitText(fmt.Sprintf("%d %d", rows, cols))
	h.send(tea.WindowSizeMsg{Width: 120, Height: 32})
	h.raw()
	c2, r2 := size()
	if c2 == cols && r2 == rows {
		t.Fatal("the terminal kept its size after the window shrank")
	}
	h.typeLine("clear; stty size")
	h.waitText(fmt.Sprintf("%d %d", r2, c2))
}

// localtermSizes is the size of every local terminal pane, read from the
// frame the way a user would: the pane's inner box.
func localtermSizes(h *harness) [][2]int {
	var out [][2]int
	lines := h.screen()
	for y, l := range lines {
		i := strings.Index(l, "TERM · ")
		if i < 0 {
			continue
		}
		left := strings.LastIndex(l[:i], "╭")
		right := strings.Index(l[i:], "╮")
		if left < 0 || right < 0 {
			continue
		}
		w := len([]rune(l[left:i+right])) - 1 - 2 // borders and the padding column
		hgt := 0
		for _, r := range lines[y+1:] {
			if strings.Contains(r, "╰") {
				break
			}
			hgt++
		}
		out = append(out, [2]int{w, hgt})
	}
	return out
}

func TestHeavyOutputKeepsTheUIResponsive(t *testing.T) {
	h := startShell(t, setup{})
	h.typeLine("yes 'a long line of heavy output, repeated' | head -n 200000; echo FIN-$((6*7))")
	worst := h.waitFor("the output to end", func() bool { _, _, ok := h.find("FIN-42"); return ok })
	if worst > time.Second {
		t.Fatalf("an update+render took %v during heavy output", worst)
	}
	t.Logf("slowest update+render during heavy output: %v", worst)
	// Still answering keys.
	h.typeLine("echo AFTER-$((1+1))")
	h.waitText("AFTER-2")
}

func TestQuittingStopsEveryShellAndItsJobs(t *testing.T) {
	h := startShell(t, setup{})
	h.typeLine("sleep 1000 & echo PID=$!")
	re := regexp.MustCompile(`PID=(\d+)`)
	var pid int
	h.waitFor("the job's pid", func() bool {
		m := re.FindStringSubmatch(h.text())
		if m == nil {
			return false
		}
		pid, _ = strconv.Atoi(m[1])
		return true
	})
	h.typeLine("sleep 30")
	h.waitFor("sleep in the foreground", func() bool { return strings.Contains(h.text(), "● sleep") })
	h.keys("ctrl+b", "left", "q")
	h.expect("sleep still running in a terminal")
	h.keys("y")
	if !h.quit {
		t.Fatal("y quits")
	}
	h.model().Shutdown(5 * time.Second)
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("background job %d outlived the TUI", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
