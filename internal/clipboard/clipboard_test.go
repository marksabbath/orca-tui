package clipboard

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type fakeExec struct {
	name  string
	args  []string
	stdin string
	out   string
	err   error
	calls int
}

func (f *fakeExec) run(name string, args []string, stdin string) ([]byte, error) {
	f.name, f.args, f.stdin = name, args, stdin
	f.calls++
	return []byte(f.out), f.err
}

// macOS: pbcopy and pbpaste, whatever the environment says.
func mac(f *fakeExec) *System { return &System{exec: f.run, goos: "darwin"} }

// linux is a Linux session with the given environment and installed tools.
func linux(f *fakeExec, env map[string]string, tools ...string) *System {
	return &System{exec: f.run, goos: "linux",
		getenv: func(k string) string { return env[k] },
		lookPath: func(name string) (string, error) {
			for _, t := range tools {
				if t == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		}}
}

func TestSystemCopyPipesTextToPbcopy(t *testing.T) {
	f := &fakeExec{}
	c := mac(f)
	if err := c.Copy("héllo\nworld"); err != nil {
		t.Fatal(err)
	}
	if f.name != "pbcopy" || f.stdin != "héllo\nworld" {
		t.Fatalf("ran %q with %q", f.name, f.stdin)
	}
}

func TestSystemPasteReadsPbpaste(t *testing.T) {
	f := &fakeExec{out: "a\nb"}
	c := mac(f)
	got, err := c.Paste()
	if err != nil || got != "a\nb" || f.name != "pbpaste" {
		t.Fatalf("got %q err %v ran %q", got, err, f.name)
	}
}

func TestSystemSurfacesErrors(t *testing.T) {
	f := &fakeExec{err: errors.New("exec: pbcopy not found")}
	c := mac(f)
	if err := c.Copy("x"); err == nil {
		t.Fatal("want error")
	}
	if _, err := c.Paste(); err == nil {
		t.Fatal("want error")
	}
}

func TestLinuxClipboardTools(t *testing.T) {
	wayland := map[string]string{"WAYLAND_DISPLAY": "wayland-0"}
	x11 := map[string]string{"DISPLAY": ":0"}
	both := map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}
	for _, tc := range []struct {
		name        string
		env         map[string]string
		tools       []string
		copy, paste []string
	}{
		{"Wayland: wl-clipboard", wayland, []string{"wl-copy", "wl-paste", "xclip"},
			[]string{"wl-copy"}, []string{"wl-paste", "--no-newline"}},
		{"X11: xclip", x11, []string{"xclip", "xsel"},
			[]string{"xclip", "-selection", "clipboard", "-i"}, []string{"xclip", "-selection", "clipboard", "-o"}},
		{"X11: xsel", x11, []string{"xsel"},
			[]string{"xsel", "--clipboard", "--input"}, []string{"xsel", "--clipboard", "--output"}},
		{"Wayland without wl-clipboard: XWayland xclip", both, []string{"xclip"},
			[]string{"xclip", "-selection", "clipboard", "-i"}, []string{"xclip", "-selection", "clipboard", "-o"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeExec{out: "pasted"}
			c := linux(f, tc.env, tc.tools...)
			if err := c.Copy("héllo"); err != nil {
				t.Fatal(err)
			}
			if got := append([]string{f.name}, f.args...); strings.Join(got, " ") != strings.Join(tc.copy, " ") || f.stdin != "héllo" {
				t.Errorf("copy ran %q with %q, want %q", got, f.stdin, tc.copy)
			}
			got, err := c.Paste()
			if err != nil || got != "pasted" {
				t.Fatalf("paste = %q, %v", got, err)
			}
			if ran := append([]string{f.name}, f.args...); strings.Join(ran, " ") != strings.Join(tc.paste, " ") {
				t.Errorf("paste ran %q, want %q", ran, tc.paste)
			}
		})
	}
}

// No tool, or no display to reach (an SSH session): a clear error that says
// what to install or to use OSC 52, and nothing runs.
func TestLinuxWithoutAClipboardToolExplainsTheWayOut(t *testing.T) {
	for name, c := range map[string]func(*fakeExec) *System{
		"no tool":    func(f *fakeExec) *System { return linux(f, map[string]string{"DISPLAY": ":0"}) },
		"no display": func(f *fakeExec) *System { return linux(f, nil, "xclip", "wl-copy", "wl-paste") },
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeExec{}
			s := c(f)
			err := s.Copy("x")
			if err == nil || !strings.Contains(err.Error(), "osc52") || !strings.Contains(err.Error(), "xclip") || !strings.Contains(err.Error(), "wl-clipboard") {
				t.Fatalf("copy error = %v", err)
			}
			if _, err := s.Paste(); err == nil {
				t.Fatal("paste must fail too")
			}
			if f.calls != 0 {
				t.Fatalf("%d commands ran", f.calls)
			}
		})
	}
}

func TestOSC52WritesBase64Sequence(t *testing.T) {
	var buf bytes.Buffer
	c := &OSC52{Out: &buf}
	if err := c.Copy("hi there"); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "\x1b]52;c;aGkgdGhlcmU=\x07"; got != want {
		t.Fatalf("wrote %q, want %q", got, want)
	}
	if _, err := c.Paste(); err == nil || !strings.Contains(err.Error(), "Cmd+V") {
		t.Fatalf("OSC 52 cannot read the clipboard; err = %v", err)
	}
}

func TestNewPicksBackend(t *testing.T) {
	if c, err := New(""); err != nil {
		t.Fatal(err)
	} else if _, ok := c.(*System); !ok {
		t.Fatalf("default is system, got %T", c)
	}
	if c, err := New("osc52"); err != nil {
		t.Fatal(err)
	} else if _, ok := c.(*OSC52); !ok {
		t.Fatalf("osc52, got %T", c)
	}
	if _, err := New("x11"); err == nil {
		t.Fatal("unknown backend must be an error")
	}
}

// runCmd is exercised with harmless commands, never pbcopy/pbpaste, so the
// tests cannot touch the real clipboard.
func TestRunCmdPipesStdinAndReturnsStdout(t *testing.T) {
	out, err := runCmd("cat", nil, "round trip")
	if err != nil || string(out) != "round trip" {
		t.Fatalf("cat: %q %v", out, err)
	}
	out, err = runCmd("echo", nil, "")
	if err != nil || string(out) != "\n" {
		t.Fatalf("echo without stdin: %q %v", out, err)
	}
}

func TestRunCmdNamesTheFailingCommand(t *testing.T) {
	if _, err := runCmd("false", nil, ""); err == nil || !strings.Contains(err.Error(), "false") {
		t.Fatalf("false: %v", err)
	}
	if _, err := runCmd("orca-tui-no-such-command", nil, ""); err == nil || !strings.Contains(err.Error(), "orca-tui-no-such-command") {
		t.Fatalf("missing command: %v", err)
	}
}

type closeBuffer struct {
	bytes.Buffer
	closed bool
}

func (c *closeBuffer) Close() error { c.closed = true; return nil }

func TestOSC52WritesToTheTTYByDefault(t *testing.T) {
	tty := &closeBuffer{}
	o := &OSC52{openTTY: func() (io.WriteCloser, error) { return tty, nil }}
	if err := o.Copy("hi"); err != nil {
		t.Fatal(err)
	}
	if tty.String() != "\x1b]52;c;aGk=\x07" || !tty.closed {
		t.Fatalf("tty got %q (closed %v)", tty.String(), tty.closed)
	}
}

func TestOSC52FallsBackToStderrWithoutATTY(t *testing.T) {
	var stderr bytes.Buffer
	o := &OSC52{openTTY: func() (io.WriteCloser, error) { return nil, errors.New("no tty") }, stderr: &stderr}
	if err := o.Copy("hi"); err != nil {
		t.Fatal(err)
	}
	if stderr.String() != "\x1b]52;c;aGk=\x07" {
		t.Fatalf("stderr got %q", stderr.String())
	}
}

func TestOSC52PasteRefuses(t *testing.T) {
	if _, err := (&OSC52{}).Paste(); err == nil || !strings.Contains(err.Error(), "Cmd+V") {
		t.Fatalf("paste: %v", err)
	}
}

func TestRunCmdPassesArgumentsWithoutAShell(t *testing.T) {
	out, err := runCmd("printf", []string{"%s|", "a b", "$(id)"}, "")
	if err != nil || string(out) != "a b|$(id)|" {
		t.Fatalf("got %q, %v", out, err)
	}
}
