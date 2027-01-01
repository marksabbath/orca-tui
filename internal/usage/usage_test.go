package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Unix(1802181780, 0)

const sample = `{"version":1,"series":{
 "local|copilot|default|Chat":{"windowMinutes":43200,"points":[[1802181000,0,1803312000]]},
 "local|copilot|default|Completions":{"windowMinutes":43200,"points":[[1802151600,0,1803312000],[1802181000,1,1803312000]]},
 "local|claude|default|session":{"windowMinutes":300,"points":[[1802172600,1,1802198400],[1802181600,41,1802198400]]},
 "local|claude|default|weekly":{"windowMinutes":10080,"points":[[1802181600,74,1802193600]]},
 "local|claude|default|fableWeekly":{"windowMinutes":10080,"points":[[1801581600,0,1802193600]]},
 "local|codex|default|session":{"windowMinutes":300,"points":[[1801981600,16,1804381600]]},
 "local|antigravity|default|gemini-weekly":{"windowMinutes":10080,"points":[[1802175600,14,1802681600]]},
 "local|antigravity|default|gemini-5h":{"windowMinutes":300,"points":[[1802181300,22,1802199300]]},
 "local|antigravity|default|3p-weekly":{"windowMinutes":10080,"points":[[1802001600,100,1802581600]]},
 "local|antigravity|default|3p-5h":{"windowMinutes":300,"points":[[1802001600,86,1802004600]]},
 "local|newcomer|default|session":{"windowMinutes":300,"points":[]}
}}`

func TestParseUsesLastPointOfEachSeries(t *testing.T) {
	rs, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	var claude *Reading
	for i := range rs {
		if rs[i].Provider == "claude" && rs[i].Window == "session" {
			claude = &rs[i]
		}
	}
	if claude == nil || claude.Percent != 41 || claude.WindowMinutes != 300 {
		t.Fatalf("claude session: %+v", claude)
	}
	if !claude.At.Equal(time.Unix(1802181600, 0)) || !claude.ResetsAt.Equal(time.Unix(1802198400, 0)) {
		t.Fatalf("timestamps: %+v", claude)
	}
	for _, r := range rs {
		if r.Provider == "newcomer" {
			t.Fatal("series without points must be skipped")
		}
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, err := Parse([]byte("nope")); err == nil {
		t.Fatal("want error")
	}
}

func TestSummarizeOrdersProvidersAndPicksSessionAndWeekly(t *testing.T) {
	rs, _ := Parse([]byte(sample))
	ps := Summarize(rs)
	names := []string{}
	for _, p := range ps {
		names = append(names, p.Name)
	}
	want := []string{"Claude", "Codex", "Gemini", "Copilot"}
	if len(names) != len(want) {
		t.Fatalf("providers = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("providers = %v, want %v", names, want)
		}
	}
	claude := ps[0]
	if claude.Session == nil || claude.Session.Percent != 41 || claude.Weekly == nil || claude.Weekly.Percent != 74 {
		t.Fatalf("claude: %+v", claude)
	}
	gemini := ps[2]
	if gemini.Session.Percent != 22 || gemini.Weekly.Percent != 14 {
		t.Fatalf("gemini should use the gemini-* series, got %+v / %+v", gemini.Session, gemini.Weekly)
	}
	if ps[1].Weekly != nil {
		t.Fatal("codex has no weekly series")
	}
	if ps[3].Session.Percent != 1 {
		t.Fatalf("copilot should show the highest of its windows: %+v", ps[3].Session)
	}
}

func TestStaleWhenOldOrPastReset(t *testing.T) {
	fresh := Reading{At: now.Add(-2 * time.Minute), ResetsAt: now.Add(time.Hour)}
	old := Reading{At: now.Add(-48 * time.Hour), ResetsAt: now.Add(time.Hour)}
	reset := Reading{At: now.Add(-10 * time.Minute), ResetsAt: now.Add(-time.Minute)}
	if fresh.Stale(now) || !old.Stale(now) || !reset.Stale(now) {
		t.Fatalf("stale: fresh=%v old=%v reset=%v", fresh.Stale(now), old.Stale(now), reset.Stale(now))
	}
}

func TestLevelThresholds(t *testing.T) {
	cases := map[float64]Level{0: OK, 69.9: OK, 70: Warn, 89: Warn, 90: Bad, 100: Bad}
	for pct, want := range cases {
		if got := LevelOf(pct); got != want {
			t.Errorf("LevelOf(%v) = %v, want %v", pct, got, want)
		}
	}
}

func TestLatestReadingTime(t *testing.T) {
	rs, _ := Parse([]byte(sample))
	if got := Latest(rs); !got.Equal(time.Unix(1802181600, 0)) {
		t.Fatalf("latest = %v", got)
	}
}

func TestHumanAge(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Second: "now", 9 * time.Minute: "9m", 3 * time.Hour: "3h", 50 * time.Hour: "2d",
	}
	for d, want := range cases {
		if got := HumanAge(d); got != want {
			t.Errorf("HumanAge(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestLoadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "u.json")
	os.WriteFile(p, []byte(sample), 0o600)
	rs, err := Load(p)
	if err != nil || len(rs) == 0 {
		t.Fatalf("load: %v %d", err, len(rs))
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing file must error")
	}
}

// B6: a series with an empty provider is skipped (no panic), names are
// cleaned and start with their first letter.
func TestSummarizeOddProviders(t *testing.T) {
	rs := []Reading{
		{Provider: "", Window: "session", WindowMinutes: 300, Percent: 1},
		{Provider: "évite\x1b]0;x\x07", Window: "session", WindowMinutes: 300, Percent: 2},
	}
	ps := Summarize(rs)
	if len(ps) != 1 {
		t.Fatalf("providers = %+v, want the empty one skipped", ps)
	}
	if strings.ContainsAny(ps[0].Name, "\x1b\x07") {
		t.Fatalf("name %q", ps[0].Name)
	}
	if !strings.HasPrefix(ps[0].Name, "É") {
		t.Fatalf("name %q should start with É", ps[0].Name)
	}
}

func TestDefaultPathIsInOrcasUserDataDir(t *testing.T) {
	t.Setenv("ORCA_USER_DATA_PATH", "/p/profile")
	if got := DefaultPath(); got != "/p/profile/orca-usage-readings.json" {
		t.Fatalf("got %q", got)
	}
}
