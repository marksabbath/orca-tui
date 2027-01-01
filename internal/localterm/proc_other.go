//go:build unix && !darwin

package localterm

import (
	"os"
	"strconv"
	"strings"
)

// sessionMembers is every process whose session id is sid, from /proc
// (empty where there is none: Close then signals only the known groups).
func sessionMembers(sid int, _ uint64) []member {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []member
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp session ...
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) < 4 {
			continue
		}
		pgid, _ := strconv.Atoi(f[2])
		sess, _ := strconv.Atoi(f[3])
		if sess == sid && pid > 1 {
			out = append(out, member{pid: pid, pgid: pgid})
		}
	}
	return out
}

// processName is the command name of pid ("" when unknown).
func processName(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
