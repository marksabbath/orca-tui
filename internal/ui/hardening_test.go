package ui

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestShortErrNeverCutsARune(t *testing.T) {
	s := shortErr(errors.New(strings.Repeat("ã", 200)))
	if !utf8.ValidString(s) {
		t.Fatalf("invalid UTF-8: %q", s)
	}
	if n := utf8.RuneCountInString(s); n > 81 {
		t.Fatalf("too long: %d runes", n)
	}
}

func TestWritesGetMoreTimeThanReads(t *testing.T) {
	// A send that outlives its context is reported as failed and the text is
	// restored; a short timeout would invite sending the same message twice.
	if writeTimeout < 3*requestTimeout {
		t.Fatalf("writeTimeout %v vs requestTimeout %v", writeTimeout, requestTimeout)
	}
}

func TestPollingSlowsDownOnTheCLIFallback(t *testing.T) {
	m := New(Options{})
	fast := m.interval(tickBots)
	m.opts.Fallback = func() bool { return true }
	if slow := m.interval(tickBots); slow < 3*fast {
		t.Fatalf("fallback interval %v, socket interval %v", slow, fast)
	}
	if m.interval(tickClock) != 15_000_000_000 {
		t.Fatal("the clock tick must not change")
	}
}

func TestPasteDropsControlCharacters(t *testing.T) {
	m := New(Options{})
	m.pasteIntoTerminal("h1", "echo ok\x1b[201~\x03 done")
	if got := m.termLine["h1"]; strings.ContainsAny(got, "\x1b\x03") || !strings.HasPrefix(got, "echo ok") {
		t.Fatalf("terminal line %q", got)
	}
	if got := cleanPaste("a\r\nb\x1b]52;c;QQ==\x07c"); got != "a\nbc" {
		t.Fatalf("cleanPaste = %q", got)
	}
}
