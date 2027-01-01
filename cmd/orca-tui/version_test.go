package main

import (
	"bytes"
	"runtime/debug"
	"testing"
)

func TestFormatVersion(t *testing.T) {
	vcs := func(rev, when string) []debug.BuildSetting {
		return []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: rev}, {Key: "vcs.time", Value: when}}
	}
	for _, tc := range []struct {
		name          string
		ver, com, day string
		info          *debug.BuildInfo
		want          string
	}{
		{name: "release build: the values the release stamps win",
			ver: "0.1.0", com: "0123456789abcdef0123456789abcdef01234567", day: "2027-01-02T03:04:05Z",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: vcs("ffffffffffff", "2020-01-01T00:00:00Z")},
			want: "orca-tui 0.1.0 (commit 0123456789ab, 2027-01-02T03:04:05Z)"},
		{name: "go install of a tag: the module version, no VCS data",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want: "orca-tui 0.1.0"},
		{name: "local build in a checkout: Go's pseudo-version and the commit",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.1-0.20270102030405-0123456789ab+dirty"},
				Settings: vcs("0123456789abcdef", "2027-01-02T03:04:05Z")},
			want: "orca-tui 0.1.1-0.20270102030405-0123456789ab+dirty (commit 0123456789ab, 2027-01-02T03:04:05Z)"},
		{name: "go run: no version",
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: "orca-tui dev"},
		{name: "no build info at all",
			want: "orca-tui dev"},
		{name: "a short commit is kept whole",
			ver: "v0.2.0", com: "abc123",
			want: "orca-tui 0.2.0 (commit abc123)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatVersion(tc.ver, tc.com, tc.day, tc.info); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestVersionFlagPrintsAndExitsWithoutOrca(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run([]string{"--version", "--runtime", "/nonexistent/orca-runtime.json", "--config", "/nonexistent/config.toml"}, &out, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), versionLine()+"\n"; got != want {
		t.Errorf("stdout %q, want %q", got, want)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr %q, want nothing", errOut.String())
	}
}
