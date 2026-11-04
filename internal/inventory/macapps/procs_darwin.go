package macapps

import (
	"bytes"
	"time"

	"golang.org/x/sys/unix"
)

// SystemProcs lists the processes of the Mac through the kernel tables
// (kern.proc.all and kern.procargs2), with no subprocess, so no ps binary on
// the path can change what Flare sees.
type SystemProcs struct{}

// Running returns every process whose executable path the kernel lets this
// user read. A process that ends between the two calls, or that belongs to
// another user, is skipped: it cannot be an app the person runs.
func (SystemProcs) Running() ([]Process, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, p := range procs {
		pid := int(p.Proc.P_pid)
		raw, err := unix.SysctlRaw("kern.procargs2", pid)
		if err != nil {
			continue
		}
		path, ok := execPathOf(raw)
		if !ok {
			continue
		}
		start := time.Unix(int64(p.Proc.P_starttime.Sec), int64(p.Proc.P_starttime.Usec)*1000)
		out = append(out, Process{PID: pid, ExecPath: path, Start: start})
	}
	return out, nil
}

// execPathOf reads the executable path from a kern.procargs2 buffer: a 4 byte
// argument count, then the path ending in a zero byte.
func execPathOf(raw []byte) (string, bool) {
	if len(raw) <= 4 {
		return "", false
	}
	rest := raw[4:]
	end := bytes.IndexByte(rest, 0)
	if end <= 0 {
		return "", false
	}
	return string(rest[:end]), true
}
