package macapps

import "time"

// Process is one running process, as much as the pending relaunch check needs.
type Process struct {
	PID      int
	ExecPath string
	Start    time.Time
}

// ProcessLister lists the running processes. It is an interface so that unit
// tests give a fixed list and never read the real process table of the Mac.
type ProcessLister interface {
	Running() ([]Process, error)
}
