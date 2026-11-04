package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"testing"
)

func TestDefaultOptions(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	support := filepath.Join(home, "Library", "Application Support")
	o := DefaultOptions()
	if want := filepath.Join(support, "Flare", "engine"); o.DataDir != want {
		t.Errorf("DataDir = %q, want %q", o.DataDir, want)
	}
	if want := filepath.Join(support, "flare-pipeline", "feed"); o.FeedURL != want {
		t.Errorf("FeedURL = %q, want %q", o.FeedURL, want)
	}
	if want := filepath.Join(support, "flare-pipeline", "feed.key.pub"); o.PubKeyPath != want {
		t.Errorf("PubKeyPath = %q, want %q", o.PubKeyPath, want)
	}
	if want := []string{"mac", "code", "docker"}; !reflect.DeepEqual(o.Areas, want) {
		t.Errorf("Areas = %v, want %v", o.Areas, want)
	}
	if want := max(1, runtime.NumCPU()/2); o.Workers != want {
		t.Errorf("Workers = %d, want %d", o.Workers, want)
	}
	if o.Home != home || o.Root != "/" {
		t.Errorf("Home, Root = %q, %q, want %q, /", o.Home, o.Root, home)
	}
}

func TestApplyResourceLimitsBackground(t *testing.T) {
	prev := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })

	o := DefaultOptions()
	o.Background = true
	o.Workers = 8
	got := ApplyResourceLimits(o)
	if got.Workers != 2 {
		t.Errorf("Workers = %d, want 2", got.Workers)
	}
	if n := runtime.GOMAXPROCS(0); n != 2 {
		t.Errorf("GOMAXPROCS = %d, want 2", n)
	}
}

func TestApplyResourceLimitsMemory(t *testing.T) {
	prev := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })

	t.Run("no GOMEMLIMIT", func(t *testing.T) {
		t.Setenv("GOMEMLIMIT", "")
		os.Unsetenv("GOMEMLIMIT")
		debug.SetMemoryLimit(1 << 40)
		ApplyResourceLimits(DefaultOptions())
		if got := debug.SetMemoryLimit(-1); got != 256<<20 {
			t.Errorf("memory limit = %d, want %d", got, 256<<20)
		}
	})
	t.Run("GOMEMLIMIT set", func(t *testing.T) {
		// The environment wins: an owner who sets a limit chooses it on purpose.
		t.Setenv("GOMEMLIMIT", "512MiB")
		debug.SetMemoryLimit(512 << 20)
		ApplyResourceLimits(DefaultOptions())
		if got := debug.SetMemoryLimit(-1); got != 512<<20 {
			t.Errorf("memory limit = %d, want %d", got, 512<<20)
		}
	})
}
