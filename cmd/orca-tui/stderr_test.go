package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// M1: what main prints on stderr (before and after the TUI) is cleaned.
func TestWarnCleansWhatItPrints(t *testing.T) {
	var b bytes.Buffer
	warn(&b, "orca-tui: Orca runtime not reachable yet:", errors.New("status.get: down \x1b]52;c;x\x07 \u202eevil"))
	s := b.String()
	if strings.ContainsAny(s, "\x1b\x07\u202e") {
		t.Fatalf("stderr carries control characters: %q", s)
	}
	if !strings.Contains(s, "orca-tui: Orca runtime not reachable yet: status.get: down") || !strings.HasSuffix(s, "\n") {
		t.Fatalf("got %q", s)
	}
}
