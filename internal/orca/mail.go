package orca

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Agent mail reaches a bot's chat as a user turn: agent.read gives only
// kind, role and text, so a worker's report looks like something the owner
// typed. ParseMail recognizes Orca's envelope, strictly, after the parser
// Orca itself uses to show mail (its grammar, as of Orca 1.4.3xx):
//
//	──── From: <LABEL> (<handle>)[ [URGENT|HIGH]][ [LEGACY …]] (<type>) ────
//	Subject: <subject>
//	[notes]
//	<body>
//	[Payload: {json}]                      (optional, metadata)
//	[Reply: …] / [To give this worker …]   (optional, one action line)
//	[This worker was started for item …]   (optional)
//	──────────────────── (60 × ─, outside a code block)
//	<blank lines, [Agent mail. …] and [Orca: …] footers>
//
// followed by the end of the text or the next mail. Anything that does not
// fit is left alone, so text the owner typed or pasted is never hidden.

// Mail is one agent mail Orca delivered as a user turn.
type Mail struct {
	Label    string // the sender as the header names it (e.g. STRUCTWORKER_…)
	Handle   string // the sender's handle (e.g. structworker_…, orca:items)
	Type     string // worker_done, status, escalation, …
	Priority string // HIGH, URGENT or ""
	Subject  string
	Body     string
	Details  []string // notes, payload, action and item lines, footers: as written
	Raw      string   // this mail's text as written
	// Index is the mail's place in its turn. Only the first header is
	// surely Orca's: a later one may be text the previous sender wrote
	// in its body (see Sender).
	Index int
}

var (
	mailHeader = regexp.MustCompile(`^──── From: (.+) \((status|dispatch|worker_done|merge_ready|escalation|handoff|decision_gate|question|heartbeat)\) ────$`)
	mailTags   = regexp.MustCompile(`^(.*?)((?: \[(?:URGENT|HIGH)\])?)((?: \[LEGACY [^\]]*\])?)$`)
	mailHandle = regexp.MustCompile(`^(.+) \(([^()]+)\)$`)
	mailAction = regexp.MustCompile(`^\[(?:Reply: |To give this worker more work: |Its follow-up .+ is running; to message it: |To start more work on .+: |To start a new worker: |To answer its sender: )`)
	mailFence  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

const (
	mailSubject = "Subject: "
	mailItem    = "[This worker was started for item "
	mailPayload = "[Payload: "
	mailFYI     = "[For your information: there is nothing to answer]"
)

var mailRule = strings.Repeat("─", 60)

// mailNotes may follow the subject line.
var mailNotes = []string{
	"[Inspection only: reply and acknowledgment are unavailable.]",
	"[Use only the supported legacy action shown below.]",
	"[This bounded recovery replay may already have been seen. Use only the action shown below.]",
}

func bracketed(l, prefix string) bool {
	return strings.HasPrefix(l, prefix) && strings.HasSuffix(l, "]")
}

func isMailFooter(l string) bool {
	return strings.TrimSpace(l) == "" || bracketed(l, "[Agent mail. ") || bracketed(l, "[Orca: ")
}

// isMailStart: line i is a header with the subject on the next line.
func isMailStart(lines []string, i int) bool {
	return i+1 < len(lines) && mailHeader.MatchString(lines[i]) && strings.HasPrefix(lines[i+1], mailSubject)
}

// ParseMail splits text into the mails it is made of. It reports false,
// and no mails, unless the whole text (after leading blank lines) is one
// or more complete envelopes.
func ParseMail(text string) ([]Mail, bool) {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	i := 0
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	var mails []Mail
	for i < len(lines) {
		if !isMailStart(lines, i) {
			return nil, false
		}
		m, next, ok := parseOneMail(lines, i)
		if !ok {
			return nil, false
		}
		m.Index = len(mails)
		mails = append(mails, m)
		i = next
	}
	return mails, len(mails) > 0
}

// parseOneMail reads the mail whose header is lines[start]; next is where
// the following mail starts (len(lines) at the end).
func parseOneMail(lines []string, start int) (Mail, int, bool) {
	var m Mail
	hm := mailHeader.FindStringSubmatch(lines[start])
	from := hm[1]
	m.Type = hm[2]
	if tm := mailTags.FindStringSubmatch(from); tm != nil {
		from = tm[1]
		m.Priority = strings.Trim(strings.TrimSpace(tm[2]), "[]")
	}
	m.Label, m.Handle = from, from
	if h := mailHandle.FindStringSubmatch(from); h != nil {
		m.Label, m.Handle = h[1], h[2]
	}
	m.Subject = strings.TrimSpace(strings.TrimPrefix(lines[start+1], mailSubject))

	i := start + 2
	for i < len(lines) && (slices.Contains(mailNotes, lines[i]) || bracketed(lines[i], "[Supported action: ")) {
		m.Details = append(m.Details, lines[i])
		i++
	}
	bodyStart := i

	// The rule that ends the mail: outside a code block, followed only by
	// footers up to the end or the next mail.
	inCode := make([]bool, len(lines))
	fence := ""
	rule, next := -1, -1
	for j := bodyStart; j < len(lines); j++ {
		if f := mailFence.FindStringSubmatch(lines[j]); f != nil {
			switch {
			case fence == "":
				fence = f[1]
			case f[1][0] == fence[0] && len(f[1]) >= len(fence) && strings.TrimSpace(lines[j][len(f[0]):]) == "":
				fence = ""
			}
			inCode[j] = true
			continue
		}
		inCode[j] = fence != ""
		if lines[j] != mailRule || fence != "" {
			continue
		}
		k := j + 1
		for k < len(lines) && isMailFooter(lines[k]) && !isMailStart(lines, k) {
			k++
		}
		if k == len(lines) || isMailStart(lines, k) {
			rule, next = j, k
			break
		}
	}
	if rule < 0 {
		return Mail{}, 0, false
	}

	bodyEnd := metadataStart(lines, bodyStart, rule, inCode)
	m.Body = trimBlankLines(lines[bodyStart:bodyEnd])
	for _, l := range lines[bodyEnd:rule] {
		if strings.TrimSpace(l) != "" {
			m.Details = append(m.Details, l)
		}
	}
	for _, l := range lines[rule+1 : next] {
		if strings.TrimSpace(l) != "" {
			m.Details = append(m.Details, l)
		}
	}
	m.Raw = strings.TrimRight(strings.Join(lines[start:next], "\n"), "\n")
	return m, next, true
}

// metadataStart finds where the body ends: before the item line, the
// action line and the payload at its bottom (as Orca strips them).
func metadataStart(lines []string, from, to int, inCode []bool) int {
	n := to
	for n > from && strings.TrimSpace(lines[n-1]) == "" {
		n--
	}
	if n > from && !inCode[n-1] && bracketed(lines[n-1], mailItem) {
		n--
	}
	if n > from && !inCode[n-1] && strings.HasSuffix(lines[n-1], "]") && (mailAction.MatchString(lines[n-1]) || lines[n-1] == mailFYI) {
		n--
	}
	if n > from && !inCode[n-1] && strings.HasSuffix(lines[n-1], "]") {
		for i := n - 1; i >= from; i-- {
			if inCode[i] {
				continue
			}
			if strings.HasPrefix(lines[i], mailPayload) {
				// A one-line payload counts only as the last line; one
				// spread over several lines ends at the bottom.
				if (i == n-1 || !strings.HasSuffix(lines[i], "]")) && validPayload(lines[i:n]) {
					return i
				}
				return n
			}
		}
	}
	return n
}

// validPayload: lines hold "[Payload: <JSON>]". Anything else that only
// looks like it stays in the body, where the owner sees it: the details
// line must not hide what the sender wrote.
func validPayload(lines []string) bool {
	raw := strings.Join(lines, "\n")
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, mailPayload), "]")
	return json.Valid([]byte(raw))
}

func trimBlankLines(ls []string) string {
	for len(ls) > 0 && strings.TrimSpace(ls[0]) == "" {
		ls = ls[1:]
	}
	for len(ls) > 0 && strings.TrimSpace(ls[len(ls)-1]) == "" {
		ls = ls[:len(ls)-1]
	}
	return strings.Join(ls, "\n")
}

// Sender names who sent the mail, from its header's handle only: "orca"
// for Orca's own notices, "bot <name>" for a bot: handle, "worker" for
// everything else (worker handles carry no readable name).
//
// What it trusts: Orca writes the turn, so the first header is Orca's.
// What it does not: the payload is the sender's own JSON (orchestration
// send --payload), so it never names anyone; and a mail after the first in
// a turn may be forged by the previous sender's body (a rule, a footer, a
// header: all plain text), so it never gets the "orca" or "bot" label.
func (m Mail) Sender() string {
	if m.Index > 0 {
		return "worker"
	}
	h := strings.ToLower(m.Handle)
	switch {
	case strings.HasPrefix(h, "orca:"):
		return "orca"
	case strings.HasPrefix(h, "bot:") && len(m.Handle) > 4:
		return "bot " + CleanText(m.Handle[4:])
	}
	return "worker"
}
