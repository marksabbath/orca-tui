package main

import (
	"runtime/debug"
	"strings"
)

// Stamped by the release build (.goreleaser.yaml) from the git tag:
// -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
// Other builds leave them empty and fall back to what Go records.
var version, commit, date string

// versionLine is what --version prints.
func versionLine() string {
	info, _ := debug.ReadBuildInfo()
	return formatVersion(version, commit, date, info)
}

// formatVersion prefers the stamped values, then the build info: the module
// version (go install of a tag, or Go's pseudo-version in a checkout) and the
// VCS commit and time. Without either it reports "dev".
func formatVersion(ver, com, day string, info *debug.BuildInfo) string {
	if info != nil {
		if ver == "" && info.Main.Version != "(devel)" {
			ver = info.Main.Version
		}
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision" && com == "":
				com = s.Value
			case s.Key == "vcs.time" && day == "":
				day = s.Value
			}
		}
	}
	ver = strings.TrimPrefix(ver, "v")
	if ver == "" {
		ver = "dev"
	}
	var extra []string
	if com != "" {
		if len(com) > 12 {
			com = com[:12]
		}
		extra = append(extra, "commit "+com)
	}
	if day != "" {
		extra = append(extra, day)
	}
	line := "orca-tui " + ver
	if len(extra) > 0 {
		line += " (" + strings.Join(extra, ", ") + ")"
	}
	return line
}
