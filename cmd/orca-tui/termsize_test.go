package main

import (
	"os"
	"testing"

	"github.com/creack/pty"
)

func TestTermSizeReadsAPTY(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 123, Rows: 45}); err != nil {
		t.Fatal(err)
	}
	w, h, err := termSize(tty)
	if err != nil || w != 123 || h != 45 {
		t.Fatalf("termSize = %d×%d, %v; want 123×45", w, h, err)
	}
}

func TestTermSizeFailsWhenNotATerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if w, h, err := termSize(f); err == nil {
		t.Fatalf("a regular file has no size, got %d×%d", w, h)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, _, err := termSize(w); err == nil {
		t.Fatal("a pipe has no size")
	}
}
