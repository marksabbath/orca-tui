package localterm

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// sessionMembers is every process whose controlling terminal is the PTY
// (device dev): the session's members. (macOS has no sysctl name for
// "by session", so the whole process table is filtered.)
func sessionMembers(_ int, dev uint64) []member {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	var out []member
	for _, p := range procs {
		if uint64(uint32(p.Eproc.Tdev)) == dev && dev != 0 && int(p.Proc.P_pid) > 1 {
			out = append(out, member{pid: int(p.Proc.P_pid), pgid: int(p.Eproc.Pgid)})
		}
	}
	return out
}

// processName is the command name of pid ("" when unknown).
func processName(pid int) string {
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || p == nil || int(p.Proc.P_pid) != pid {
		return ""
	}
	c := p.Proc.P_comm[:]
	if i := bytes.IndexByte(c, 0); i >= 0 {
		c = c[:i]
	}
	return string(c)
}
