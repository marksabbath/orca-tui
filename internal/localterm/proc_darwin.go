package localterm

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// sessionMembers is every process of session sid whose controlling
// terminal is the PTY (device dev). (macOS has no sysctl name for "by
// session", so the whole process table is filtered by device, then each
// candidate by session: a device number is reused once its PTY is freed,
// so another terminal's processes may have it.)
func sessionMembers(sid int, dev uint64) []member {
	if dev == 0 {
		return nil
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	var out []member
	for _, p := range procs {
		pid := int(p.Proc.P_pid)
		if uint64(uint32(p.Eproc.Tdev)) != dev || pid <= 1 {
			continue
		}
		if s, err := unix.Getsid(pid); err != nil || s != sid {
			continue
		}
		out = append(out, member{pid: pid, pgid: int(p.Eproc.Pgid)})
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
