package orca

import (
	"path/filepath"
	"testing"
)

// The same rule as the Orca CLI (src/cli/runtime/profile/metadata.ts,
// getDefaultUserDataPath): ORCA_USER_DATA_PATH wins, then the platform's
// Electron userData directory.
func TestUserDataDirFollowsTheOrcaCLI(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, tc := range []struct {
		name, goos string
		env        map[string]string
		want       string
	}{
		{"macOS", "darwin", nil, "/home/u/Library/Application Support/orca"},
		{"macOS ignores XDG", "darwin", map[string]string{"XDG_CONFIG_HOME": "/x"}, "/home/u/Library/Application Support/orca"},
		{"Linux default", "linux", nil, "/home/u/.config/orca"},
		{"Linux XDG_CONFIG_HOME", "linux", map[string]string{"XDG_CONFIG_HOME": "/x/cfg"}, "/x/cfg/orca"},
		{"other Unix like Linux", "freebsd", nil, "/home/u/.config/orca"},
		{"override on macOS", "darwin", map[string]string{"ORCA_USER_DATA_PATH": "/p/profile"}, "/p/profile"},
		{"override on Linux", "linux", map[string]string{"ORCA_USER_DATA_PATH": "/p/profile", "XDG_CONFIG_HOME": "/x"}, "/p/profile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := userDataDir(tc.goos, env(tc.env), "/home/u"); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDefaultMetadataPathIsInTheUserDataDir(t *testing.T) {
	t.Setenv("ORCA_USER_DATA_PATH", "/p/profile")
	if got := DefaultMetadataPath(); got != filepath.Join("/p/profile", "orca-runtime.json") {
		t.Fatalf("got %q", got)
	}
	if got := UserDataDir(); got != "/p/profile" {
		t.Fatalf("UserDataDir = %q", got)
	}
}
