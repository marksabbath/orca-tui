//go:build unix

package localterm

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// The PTY master must stay in non-blocking mode, so that Close interrupts
// a pending Read or Write (the runtime poller wakes them up). os.File.Fd
// switches a descriptor back to blocking mode, and creack/pty's ioctls call
// it, so after Start the master is only reached through SyscallConn.

// nonBlocking returns a non-blocking copy of f (which is closed): os.NewFile
// puts a non-blocking descriptor under the runtime poller.
func nonBlocking(f *os.File) (*os.File, error) {
	defer f.Close()
	fd, err := unix.Dup(int(f.Fd()))
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(fd)
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

// control runs fn on f's descriptor without changing its mode; it fails
// once f is closed.
func control(f *os.File, fn func(fd int) error) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	if err := rc.Control(func(fd uintptr) { ferr = fn(int(fd)) }); err != nil {
		return err
	}
	return ferr
}

// foregroundGroup is the PTY's foreground process group (tcgetpgrp).
func foregroundGroup(ptmx *os.File) (int, error) {
	var g int
	err := control(ptmx, func(fd int) (err error) {
		g, err = unix.IoctlGetInt(fd, unix.TIOCGPGRP)
		return err
	})
	return g, err
}

// setSize sets the PTY's window size (the kernel sends SIGWINCH).
func setSize(ptmx *os.File, cols, rows int) error {
	return control(ptmx, func(fd int) error {
		return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
	})
}

type member struct{ pid, pgid int }

// ttyDevice is the device number of the PTY's terminal side.
func ttyDevice(tty *os.File) uint64 {
	fi, err := tty.Stat()
	if err != nil {
		return 0
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Rdev)
	}
	return 0
}

// groupAlive reports whether any process is left in process group g.
func groupAlive(g int) bool {
	err := unix.Kill(-g, 0)
	return err == nil || err == unix.EPERM
}
