package macapps

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSystemProcsListsThisTestProcess(t *testing.T) {
	procs, err := SystemProcs{}.Running()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, _ = filepath.EvalSymlinks(exe)
	for _, p := range procs {
		if p.PID != os.Getpid() {
			continue
		}
		if got, _ := filepath.EvalSymlinks(p.ExecPath); got != exe {
			t.Errorf("exec path = %q, want %q", got, exe)
		}
		if p.Start.IsZero() || p.Start.After(time.Now()) {
			t.Errorf("start time %v is not a past time", p.Start)
		}
		return
	}
	t.Fatal("this process is not in the list")
}
