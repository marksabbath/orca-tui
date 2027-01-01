// Package clipboard copies and pastes text: the system clipboard through its
// commands (pbcopy/pbpaste on macOS, wl-clipboard, xclip or xsel on Linux),
// or OSC 52 (the terminal sets its host's clipboard, which also works over
// SSH).
package clipboard

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
)

// Clipboard is what the UI needs.
type Clipboard interface {
	Copy(text string) error
	Paste() (string, error)
}

// New returns the backend for the config value: "" or "system", "osc52".
func New(kind string) (Clipboard, error) {
	switch kind {
	case "", "system":
		return &System{}, nil
	case "osc52":
		return &OSC52{}, nil
	}
	return nil, fmt.Errorf("clipboard %q: want \"system\" or \"osc52\"", kind)
}

// System uses the platform's clipboard commands: pbcopy and pbpaste on
// macOS; elsewhere wl-copy and wl-paste in a Wayland session, else xclip or
// xsel on an X display.
type System struct {
	exec     func(name string, args []string, stdin string) ([]byte, error) // tests replace these
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
}

// errNoTool is the way out when no clipboard command can reach a display.
var errNoTool = errors.New(`no clipboard command for this session: install wl-clipboard (Wayland), xclip or xsel (X11), or set clipboard = "osc52" (copy through the terminal)`)

func runCmd(name string, args []string, stdin string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	if stdin != "" {
		cmd.Stdin = bytes.NewBufferString(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

// tools picks the copy and paste commands (name first, then arguments).
func (s *System) tools() (copyCmd, pasteCmd []string, err error) {
	goos, getenv, lookPath := s.goos, s.getenv, s.lookPath
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos == "darwin" {
		return []string{"pbcopy"}, []string{"pbpaste"}, nil
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	has := func(names ...string) bool {
		for _, n := range names {
			if _, err := lookPath(n); err != nil {
				return false
			}
		}
		return true
	}
	if getenv("WAYLAND_DISPLAY") != "" && has("wl-copy", "wl-paste") {
		return []string{"wl-copy"}, []string{"wl-paste", "--no-newline"}, nil
	}
	if getenv("DISPLAY") != "" {
		if has("xclip") {
			return []string{"xclip", "-selection", "clipboard", "-i"}, []string{"xclip", "-selection", "clipboard", "-o"}, nil
		}
		if has("xsel") {
			return []string{"xsel", "--clipboard", "--input"}, []string{"xsel", "--clipboard", "--output"}, nil
		}
	}
	return nil, nil, errNoTool
}

func (s *System) run(argv []string, stdin string) ([]byte, error) {
	if s.exec != nil {
		return s.exec(argv[0], argv[1:], stdin)
	}
	return runCmd(argv[0], argv[1:], stdin)
}

// Copy puts text on the clipboard.
func (s *System) Copy(text string) error {
	c, _, err := s.tools()
	if err != nil {
		return err
	}
	_, err = s.run(c, text)
	return err
}

// Paste reads the clipboard.
func (s *System) Paste() (string, error) {
	_, p, err := s.tools()
	if err != nil {
		return "", err
	}
	out, err := s.run(p, "")
	return string(out), err
}

// OSC52 asks the terminal to set the clipboard. Reading it back is not
// widely supported, so Paste refuses; the terminal's own paste (Cmd+V)
// still arrives as a bracketed paste.
type OSC52 struct {
	Out io.Writer // defaults to /dev/tty, else stderr

	openTTY func() (io.WriteCloser, error) // tests replace it
	stderr  io.Writer
}

func openTTY() (io.WriteCloser, error) { return os.OpenFile("/dev/tty", os.O_WRONLY, 0) }

// Copy writes ESC ] 52 ; c ; <base64> BEL.
func (o *OSC52) Copy(text string) error {
	w := o.Out
	if w == nil {
		open := o.openTTY
		if open == nil {
			open = openTTY
		}
		if tty, err := open(); err == nil {
			defer tty.Close()
			w = tty
		} else if o.stderr != nil {
			w = o.stderr
		} else {
			w = os.Stderr
		}
	}
	_, err := io.WriteString(w, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(text))+"\x07")
	return err
}

// Paste is not available over OSC 52.
func (o *OSC52) Paste() (string, error) {
	return "", errors.New("osc52 cannot read the clipboard: use Cmd+V")
}
