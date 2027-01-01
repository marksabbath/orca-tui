package orca

import (
	"strings"
	"testing"
)

// M1: an ok:false reply's message and code come from the runtime and may
// carry bytes from third parties; they are cleaned where they are parsed.
func TestErrorTextFromTheRuntimeIsCleaned(t *testing.T) {
	_, err := parseEnvelope("agent.read", []byte(`{"id":"1","ok":false,"error":{"code":"bad\u001b]0;title\u0007","message":"no agent \u001b]52;c;cHduZWQ=\u0007 \u202eevil"}}`))
	if err == nil {
		t.Fatal("want an error")
	}
	s := err.Error()
	for _, bad := range []string{"\x1b", "\x07", "\u202e"} {
		if strings.Contains(s, bad) {
			t.Fatalf("error text carries %q: %q", bad, s)
		}
	}
	if !strings.Contains(s, "no agent") {
		t.Fatalf("the message itself must stay: %q", s)
	}
}
