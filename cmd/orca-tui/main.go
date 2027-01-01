// Command orca-tui is a terminal UI for Orca: bots, chats, Home and provider
// usage, read from the local Orca runtime.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/marksabbath/orca-tui/internal/clipboard"
	"github.com/marksabbath/orca-tui/internal/config"
	"github.com/marksabbath/orca-tui/internal/links"
	"github.com/marksabbath/orca-tui/internal/orca"
	"github.com/marksabbath/orca-tui/internal/ui"
	"github.com/marksabbath/orca-tui/internal/usage"
)

func main() {
	err := run(os.Args[1:], os.Stdout, os.Stderr)
	var bad usageError
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.As(err, &bad):
		os.Exit(2) // the flag package already printed the problem and the usage
	default:
		warn(os.Stderr, "orca-tui:", err)
		os.Exit(1)
	}
}

// warn prints a line on stderr with control characters removed: errors
// can quote the runtime, a config file or a panic value.
func warn(w io.Writer, args ...any) {
	fmt.Fprint(w, orca.CleanText(fmt.Sprintln(args...)))
}

// errHelp is flag.ErrHelp (run's flag set shadows the package name).
var errHelp = flag.ErrHelp

// usageError is a bad command line (already reported on stderr).
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

// Seams for the smoke test: the CLI runner and the usage readings file.
var (
	newRunner        = func() orca.Runner { return orca.ExecRunner{} }
	defaultUsagePath = usage.DefaultPath
)

// wrapModel lets a test build (tag e2ehooks, e2ehooks.go) put a crash
// trigger around the model. Production builds run the model as is.
var wrapModel = func(m tea.Model, _ func(v any, stack []byte)) tea.Model { return m }

func run(args []string, stdout, stderr io.Writer) error {
	flag := flag.NewFlagSet("orca-tui", flag.ContinueOnError)
	flag.SetOutput(stderr)
	var (
		screen     = flag.Bool("screen", false, "render one frame to stdout and exit (read-only snapshot)")
		width      = flag.Int("width", 0, "snapshot width (default: terminal width or 160)")
		height     = flag.Int("height", 0, "snapshot height (default: terminal height or 45)")
		botName    = flag.String("bot", "", "snapshot: bot whose Home chat to show")
		termHandle = flag.String("terminal", "", "snapshot: terminal handle to show in a side-by-side split")
		color      = flag.Bool("color", false, "snapshot: keep ANSI colors even when stdout is not a terminal")
		themeName  = flag.String("theme", "", "theme for this run (does not change the config)")
		forceCLI   = flag.Bool("cli", false, "read through \"orca ... --json\" instead of the runtime socket")
		configPath = flag.String("config", config.Path(), "config file")
		metaPath   = flag.String("runtime", orca.DefaultMetadataPath(), "Orca runtime metadata file")
		showVer    = flag.Bool("version", false, "print the version and exit")
	)
	if err := flag.Parse(args); err != nil {
		if errors.Is(err, errHelp) {
			return err
		}
		return usageError{err}
	}
	if *showVer {
		_, err := fmt.Fprintln(stdout, versionLine())
		return err
	}

	cfg, cfgErr := config.Load(*configPath)
	if *themeName != "" {
		cfg.Theme = *themeName
	}
	state, _ := config.LoadState(config.StatePath())

	runner := newRunner()
	cliReader := &orca.CLIReader{Runner: runner}
	fallback := &orca.FallbackReader{Primary: &orca.SocketReader{Client: orca.NewClient(*metaPath)}, Secondary: cliReader}
	var reader orca.Reader = fallback
	writer := &orca.CLIWriter{Runner: runner, Socket: orca.NewClient(*metaPath)}
	writer.Socket.Timeout = 20 * time.Second // clearing waits for the agent to stop
	if *forceCLI {
		reader, writer.Socket = cliReader, nil
	}

	clip, clipErr := clipboard.New(cfg.Clipboard)
	if clipErr != nil {
		warn(stderr, "orca-tui: config:", clipErr, "(using the system clipboard)")
		clip = &clipboard.System{}
	}

	opts := ui.Options{
		Clipboard:    clip,
		Opener:       &links.ExecOpener{},
		Hyperlinks:   links.SupportsHyperlinks(cfg.Hyperlinks, os.Getenv),
		PointerShape: ui.PointerShapeSupported(os.Getenv),
		Reader:       reader,
		Writer:       writer,
		Config:       cfg,
		ConfigPath:   *configPath,
		State:        state,
		StatePath:    config.StatePath(),
		UsagePath:    defaultUsagePath(),
		Fallback:     func() bool { return *forceCLI || fallback.UsingFallback() },
	}

	if *screen {
		w, h := *width, *height
		if tw, th, err := termSize(os.Stdout); err == nil {
			if w == 0 {
				w = tw
			}
			if h == 0 {
				h = th
			}
		}
		if w == 0 {
			w = 160
		}
		if h == 0 {
			h = 45
		}
		frame := ""
		if *color {
			lipgloss.SetColorProfile(termenv.TrueColor)
			frame = ui.Snapshot(opts, w, h, *botName, *termHandle)
		} else {
			// Plain text: drop every escape sequence, Glamour's included.
			frame = ansi.Strip(ui.Snapshot(opts, w, h, *botName, *termHandle))
		}
		fmt.Fprintln(stdout, frame)
		return nil
	}

	if cfgErr != nil {
		warn(stderr, "orca-tui: config:", cfgErr, "(using defaults)")
		time.Sleep(time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if _, err := reader.Status(ctx); err != nil {
		warn(stderr, "orca-tui: Orca runtime not reachable yet:", err)
	}
	cancel()

	// Local terminals (ctrl+b c) report output from their own goroutines,
	// and hand their panics to crash, which stops the program so the host
	// terminal is restored and the shells stopped before the panic is
	// reported (see runProgram).
	var p *tea.Program
	crash := &crashGuard{stop: func() { stopProgram(p) }}
	opts.Send = func(msg tea.Msg) { p.Send(msg) }
	opts.OnPanic = crash.report
	model := ui.New(opts)
	p = tea.NewProgram(wrapModel(model, crash.report), tea.WithAltScreen(), tea.WithMouseAllMotion())
	// The host terminal closing sends SIGHUP: quit cleanly so Shutdown runs
	// (the default action would kill the TUI on the spot).
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		if _, ok := <-hup; ok {
			p.Quit()
		}
	}()
	return runProgram(p, func() { model.Shutdown(3 * time.Second) }, crash)
}
