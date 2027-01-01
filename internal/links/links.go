// Package links finds URLs in text, builds OSC 8 hyperlinks and opens
// links with macOS `open`, for http, https and mailto only.
package links

import (
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Match is a URL found in text; Start/End are byte offsets.
type Match struct {
	Start, End int
	URL        string
}

var bare = regexp.MustCompile(`(?i)(?:https?://|mailto:)[^\s<>"'\x60\x00-\x1f]+`)

// Find returns the URLs in s, with trailing punctuation and unbalanced
// closing brackets trimmed (a URL inside "(…)" or a sentence keeps only
// itself; Wikipedia's "Go_(programming_language)" keeps its parenthesis).
func Find(s string) []Match {
	var out []Match
	for _, loc := range bare.FindAllStringIndex(s, -1) {
		start, end := loc[0], loc[1]
		u := trimURL(s[start:end])
		if !Allowed(u) {
			continue
		}
		out = append(out, Match{Start: start, End: start + len(u), URL: u})
	}
	return out
}

func trimURL(u string) string {
	for len(u) > 0 {
		last := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?*", last) >= 0:
			u = u[:len(u)-1]
		case last == ')' && strings.Count(u, "(") < strings.Count(u, ")"),
			last == ']' && strings.Count(u, "[") < strings.Count(u, "]"),
			last == '}' && strings.Count(u, "{") < strings.Count(u, "}"):
			u = u[:len(u)-1]
		default:
			return u
		}
	}
	return u
}

// MDLink is a markdown link [Text](URL); Start/End cover the whole link.
type MDLink struct {
	Start, End int
	Text, URL  string
}

// Markdown returns the [text](url) links in s (images, ![alt](src), are
// skipped). The target may contain balanced parentheses.
func Markdown(s string) []MDLink {
	var out []MDLink
	for i := 0; i < len(s); i++ {
		if s[i] != '[' || (i > 0 && s[i-1] == '!') {
			continue
		}
		close := strings.Index(s[i:], "](")
		if close < 0 {
			return out
		}
		text := s[i+1 : i+close]
		if strings.ContainsAny(text, "[]\n") {
			continue
		}
		start := i + close + 2
		depth, end := 0, -1
		for j := start; j < len(s); j++ {
			c := s[j]
			if c == '(' {
				depth++
			} else if c == ')' {
				if depth == 0 {
					end = j
					break
				}
				depth--
			} else if c == ' ' || c == '\n' {
				break
			}
		}
		if end < 0 {
			continue
		}
		target := s[start:end]
		if Allowed(target) {
			out = append(out, MDLink{Start: i, End: end + 1, Text: text, URL: target})
		}
		i = end
	}
	return out
}

// InlineMarkdownLinks replaces each [text](url) with its text, so a
// renderer prints only the text; the caller links it with OSC 8.
func InlineMarkdownLinks(s string) (string, []MDLink) {
	ls := Markdown(s)
	if len(ls) == 0 {
		return s, nil
	}
	var b strings.Builder
	prev := 0
	for _, l := range ls {
		b.WriteString(s[prev:l.Start])
		b.WriteString(l.Text)
		prev = l.End
	}
	b.WriteString(s[prev:])
	return b.String(), ls
}

// Allowed reports whether u is an http, https or mailto URL with
// something after the scheme.
func Allowed(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		return p.Host != ""
	case "mailto":
		return p.Opaque != ""
	}
	return false
}

// OSC8 wraps text in a terminal hyperlink to u.
func OSC8(u, text string) string {
	return "\x1b]8;;" + u + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// Label is a short name for the status line: the host, or the address.
func Label(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	if strings.EqualFold(p.Scheme, "mailto") {
		return "mail to " + p.Opaque
	}
	return p.Host
}

// Opener opens a link outside the TUI.
type Opener interface {
	Open(u string) error
}

// ExecOpener runs `open <url>` on macOS and `xdg-open <url>` elsewhere (no
// shell: the URL is one argument).
type ExecOpener struct {
	Run func(name string, args ...string) error // tests replace it

	goos string // runtime.GOOS; tests replace it
}

// Open refuses anything but http, https and mailto.
func (o *ExecOpener) Open(u string) error {
	if !Allowed(u) {
		return fmt.Errorf("not opening %q: only http, https and mailto links", u)
	}
	run := o.Run
	if run == nil {
		run = func(name string, args ...string) error { return exec.Command(name, args...).Run() }
	}
	goos := o.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	tool := "xdg-open"
	if goos == "darwin" {
		tool = "open"
	}
	if err := run(tool, u); err != nil {
		return errors.New(tool + ": " + err.Error())
	}
	return nil
}

// SupportsHyperlinks decides whether to emit OSC 8: mode "on" or "off"
// forces it; "auto" (or "") trusts terminals known to support it.
// Terminal.app is not among them: it ignores OSC 8.
func SupportsHyperlinks(mode string, getenv func(string) string) bool {
	switch mode {
	case "on":
		return true
	case "off":
		return false
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty", "vscode", "Hyper", "rio":
		return true
	}
	term := getenv("TERM")
	if strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") || strings.Contains(term, "wezterm") ||
		getenv("KITTY_WINDOW_ID") != "" || getenv("WT_SESSION") != "" {
		return true
	}
	if v, err := strconv.Atoi(getenv("VTE_VERSION")); err == nil && v >= 5000 {
		return true
	}
	return false
}
