package orca

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// CleanText makes text from the runtime safe to print in a terminal. Chat
// messages, titles and terminal screens can carry bytes written by anyone a
// bot talked to; printed raw, an escape sequence could set the clipboard
// (OSC 52), plant a hyperlink (OSC 8) or repaint the screen. It removes
// ANSI sequences, then every remaining control character except newline and
// tab, plus the Unicode bidi overrides used to disguise text.
func CleanText(s string) string {
	if !needsCleaning(s) {
		return s
	}
	s = ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if dropRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func dropRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

func needsCleaning(s string) bool {
	for _, r := range s {
		if dropRune(r) {
			return true
		}
	}
	return false
}

// sanitizeJSON returns raw with CleanText applied to every string, keys
// included. Numbers keep their exact digits.
func sanitizeJSON(raw json.RawMessage) (json.RawMessage, error) {
	// Fast path: JSON escapes control characters, so a payload without a
	// \u00XX escape, a raw C1 byte pair or a bidi character has nothing to clean.
	if !bytes.Contains(raw, []byte(`\u00`)) && !bytes.Contains(raw, []byte(`\r`)) &&
		!bytes.Contains(raw, []byte(`\b`)) && !bytes.Contains(raw, []byte(`\f`)) &&
		!bytes.Contains(raw, []byte(`\u20`)) && !needsCleaning(string(raw)) {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(cleanValue(v))
}

func cleanValue(v any) any {
	switch t := v.(type) {
	case string:
		return CleanText(t)
	case []any:
		for i := range t {
			t[i] = cleanValue(t[i])
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[CleanText(k)] = cleanValue(val)
		}
		return out
	}
	return v
}
