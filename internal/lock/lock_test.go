package lock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLockExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run.lock")
	release, err := Acquire(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("second Acquire err = %v, want ErrLocked", err)
	}
	release()
	release2, err := Acquire(p)
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	release2()
}
