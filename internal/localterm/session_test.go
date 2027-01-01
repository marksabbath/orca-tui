package localterm

import (
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The members of a session are the processes of that session only, not
// every process that has the same PTY device: device numbers are reused
// as soon as a PTY is freed, so another terminal's shell may have it.
func TestSessionMembersAreOnlyTheSessionsProcesses(t *testing.T) {
	term := start(t, Options{Argv: sh(`echo READY; sleep 30`)})
	waitText(t, term, "READY")
	pids := func(ms []member) []int {
		var out []int
		for _, m := range ms {
			out = append(out, m.pid)
		}
		return out
	}
	if got := pids(sessionMembers(term.Pid(), term.dev)); !slices.Contains(got, term.Pid()) {
		t.Fatalf("members of the terminal's session = %v, want its shell %d", got, term.Pid())
	}
	own, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range sessionMembers(own, term.dev) {
		if s, err := unix.Getsid(m.pid); err == nil && s != own {
			t.Fatalf("asked for session %d on the terminal's PTY, got pid %d of session %d", own, m.pid, s)
		}
	}
}

// Closing a terminal whose job ignores hangup ends with SIGKILL after
// KillGrace; a terminal opened meanwhile, which may get the same PTY
// device, must not be hit by it.
func TestClosingSparesATerminalOpenedMeanwhile(t *testing.T) {
	old := KillGrace
	KillGrace = 300 * time.Millisecond
	t.Cleanup(func() { KillGrace = old })
	for range 5 {
		a := start(t, Options{Argv: sh(`(trap '' HUP; exec sleep 120) & echo "PID=$!"; sleep 1000`)})
		job := pidOnScreen(t, a)
		t.Cleanup(func() { _ = syscall.Kill(job, syscall.SIGKILL) })
		a.Close()
		// Once the shell is gone its PTY is free (its job keeps running
		// until the SIGKILL after KillGrace): the next one may reuse it.
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
			t.Fatal("the shell outlived Close")
		}
		b := start(t, Options{Argv: sh(`echo READY; sleep 30`)})
		waitText(t, b, "READY")
		if !a.Wait(5 * time.Second) {
			t.Fatal("the first terminal never finished closing")
		}
		select {
		case <-b.done:
			t.Fatalf("closing one terminal killed another (same PTY device: %v), exit %d", a.dev == b.dev, b.exitCode)
		case <-time.After(100 * time.Millisecond):
		}
		b.Close()
		b.Wait(5 * time.Second)
	}
}
