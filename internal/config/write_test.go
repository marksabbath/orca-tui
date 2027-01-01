package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// leftovers are temporary files writeAtomic may have left in dir.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, ".orca-tui-*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSetThemeOnAnEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetTheme(path, "amber"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "theme = \"amber\"\n" {
		t.Fatalf("got %q: no stray blank line", b)
	}
}

// A write that cannot finish returns the error, keeps the old file and
// leaves no temporary file behind.
func TestFailedWritesKeepTheFileAndLeaveNoTemp(t *testing.T) {
	t.Run("rename onto a directory", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := SaveState(path, State{SidebarWidth: 30}); err == nil {
			t.Fatal("saving over a directory must fail")
		}
		if l := leftovers(t, dir); len(l) != 0 {
			t.Fatalf("temporary files left behind: %v", l)
		}
	})
	t.Run("read-only directory", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root writes anywhere")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "config.toml")
		if err := os.WriteFile(path, []byte("# mine\ntheme = \"old\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		if err := SetTheme(path, "new"); err == nil {
			t.Fatal("a read-only directory must fail the write")
		}
		b, _ := os.ReadFile(path)
		if string(b) != "# mine\ntheme = \"old\"\n" {
			t.Fatalf("the old file changed: %q", b)
		}
		if l := leftovers(t, dir); len(l) != 0 {
			t.Fatalf("temporary files left behind: %v", l)
		}
	})
	t.Run("parent is a file", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "not-a-dir")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		err := SaveState(filepath.Join(file, "state.json"), State{})
		if err == nil || !strings.Contains(err.Error(), "not-a-dir") {
			t.Fatalf("err = %v", err)
		}
		if err := SetTheme(filepath.Join(file, "config.toml"), "amber"); err == nil {
			t.Fatal("SetTheme under a file must fail")
		}
	})
	t.Run("unreadable config", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root reads anything")
		}
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("theme = \"x\"\n"), 0o000); err != nil {
			t.Fatal(err)
		}
		if err := SetTheme(path, "amber"); err == nil {
			t.Fatal("a config that cannot be read must not be rewritten from scratch")
		}
		if _, err := Load(path); err == nil {
			t.Fatal("Load reports an unreadable config")
		}
		if _, err := LoadState(path); err == nil {
			t.Fatal("LoadState reports an unreadable state file")
		}
	})
}
