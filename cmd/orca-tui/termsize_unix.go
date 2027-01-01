//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// termSize is the size of the terminal f is connected to (TIOCGWINSZ); an
// error when f is not a terminal (a pipe, a file).
func termSize(f *os.File) (cols, rows int, err error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return 0, 0, err
	}
	var ws *unix.Winsize
	var ierr error
	if err := rc.Control(func(fd uintptr) { ws, ierr = unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ) }); err != nil {
		return 0, 0, err
	}
	if ierr != nil {
		return 0, 0, ierr
	}
	return int(ws.Col), int(ws.Row), nil
}
