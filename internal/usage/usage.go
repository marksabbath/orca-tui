// Package usage reads Orca's provider-usage readings file and summarizes it
// into one session/weekly pair per provider for the bottom bar.
package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marksabbath/orca-tui/internal/orca"
)

// DefaultPath is where Orca writes provider usage readings.
func DefaultPath() string { return filepath.Join(orca.UserDataDir(), "orca-usage-readings.json") }

// Reading is the last point of one series.
type Reading struct {
	Provider      string
	Window        string
	WindowMinutes int
	Percent       float64
	At            time.Time
	ResetsAt      time.Time
}

// StaleAfter is how old a reading may be before it is marked stale.
const StaleAfter = 3 * time.Hour

// Stale reports whether the reading is too old to trust, or its window has
// already reset (so the percentage no longer applies).
func (r Reading) Stale(now time.Time) bool {
	if now.Sub(r.At) > StaleAfter {
		return true
	}
	return !r.ResetsAt.IsZero() && now.After(r.ResetsAt)
}

type file struct {
	Version int `json:"version"`
	Series  map[string]struct {
		WindowMinutes int         `json:"windowMinutes"`
		Points        [][]float64 `json:"points"`
	} `json:"series"`
}

// Load reads and parses the readings file.
func Load(path string) ([]Reading, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse decodes the readings file, keeping the last point of each series.
// Series keys look like "local|<provider>|default|<window>".
func Parse(b []byte) ([]Reading, error) {
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("parse usage readings: %w", err)
	}
	var out []Reading
	for key, s := range f.Series {
		if len(s.Points) == 0 {
			continue
		}
		parts := strings.Split(key, "|")
		if len(parts) < 4 {
			continue
		}
		p := s.Points[len(s.Points)-1]
		if len(p) < 2 {
			continue
		}
		r := Reading{
			Provider:      parts[1],
			Window:        parts[len(parts)-1],
			WindowMinutes: s.WindowMinutes,
			Percent:       p[1],
			At:            unix(p[0]),
		}
		if len(p) >= 3 {
			r.ResetsAt = unix(p[2])
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Window < out[j].Window
	})
	return out, nil
}

func unix(v float64) time.Time {
	if v > 1e11 { // milliseconds
		return time.UnixMilli(int64(v))
	}
	return time.Unix(int64(v), 0)
}

// Provider is one entry of the usage bar.
type Provider struct {
	Key     string // provider id in the file ("claude", "antigravity", ...)
	Name    string // display name
	Session *Reading
	Weekly  *Reading
}

type providerSpec struct {
	key, name       string
	session, weekly []string // window names, first match wins
}

// Known providers in display order. Antigravity is shown as Gemini (its
// gemini-* windows); its 3p-* windows are third-party models.
var known = []providerSpec{
	{"claude", "Claude", []string{"session"}, []string{"weekly"}},
	{"codex", "Codex", []string{"session"}, []string{"weekly"}},
	{"antigravity", "Gemini", []string{"gemini-5h"}, []string{"gemini-weekly"}},
	{"copilot", "Copilot", nil, nil},
}

// Summarize groups readings into providers in display order. Unknown
// providers are appended, using their shortest window as session and a
// one-week window as weekly.
func Summarize(rs []Reading) []Provider {
	byProv := map[string][]Reading{}
	var order []string
	for _, r := range rs {
		if _, seen := byProv[r.Provider]; !seen {
			order = append(order, r.Provider)
		}
		byProv[r.Provider] = append(byProv[r.Provider], r)
	}
	var out []Provider
	used := map[string]bool{}
	for _, spec := range known {
		list, ok := byProv[spec.key]
		if !ok {
			continue
		}
		used[spec.key] = true
		p := Provider{Key: spec.key, Name: spec.name}
		if spec.session == nil {
			p.Session = highest(list)
		} else {
			p.Session = pick(list, spec.session)
			p.Weekly = pick(list, spec.weekly)
		}
		out = append(out, p)
	}
	for _, key := range order {
		if used[key] {
			continue
		}
		name := orca.CleanText(key)
		if strings.TrimSpace(name) == "" {
			continue // a series with no provider: nothing to name it by
		}
		list := byProv[key]
		r, size := utf8.DecodeRuneInString(name)
		p := Provider{Key: key, Name: string(unicode.ToUpper(r)) + name[size:]}
		sort.Slice(list, func(i, j int) bool { return list[i].WindowMinutes < list[j].WindowMinutes })
		p.Session = &list[0]
		for i := range list {
			if list[i].WindowMinutes == 10080 && i != 0 {
				p.Weekly = &list[i]
				break
			}
		}
		out = append(out, p)
	}
	return out
}

func pick(list []Reading, windows []string) *Reading {
	for _, w := range windows {
		for i := range list {
			if list[i].Window == w {
				r := list[i]
				return &r
			}
		}
	}
	return nil
}

func highest(list []Reading) *Reading {
	var best *Reading
	for i := range list {
		if best == nil || list[i].Percent > best.Percent {
			r := list[i]
			best = &r
		}
	}
	return best
}

// Latest returns the time of the most recent reading.
func Latest(rs []Reading) time.Time {
	var t time.Time
	for _, r := range rs {
		if r.At.After(t) {
			t = r.At
		}
	}
	return t
}

// Level is the color band of a percentage.
type Level int

const (
	OK Level = iota
	Warn
	Bad
)

// LevelOf maps a percentage onto green (<70), amber (70–90) and red (≥90).
func LevelOf(pct float64) Level {
	switch {
	case pct >= 90:
		return Bad
	case pct >= 70:
		return Warn
	default:
		return OK
	}
}

// HumanAge renders a duration compactly: now, 9m, 3h, 2d.
func HumanAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
