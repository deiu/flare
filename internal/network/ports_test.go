package network

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/ports"
)

func TestMacPortExposureFlagsReachableSensitiveServicesAndSkipsNoise(t *testing.T) {
	at := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

	binPaths := map[int]string{
		101: "/opt/homebrew/opt/postgresql@16/bin/postgres",
		102: "/opt/homebrew/bin/redis-server",
		103: "/opt/homebrew/bin/node",
		104: "/Applications/Docker.app/Contents/MacOS/com.docker.backend",
		105: "/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter",
		106: "/usr/local/bin/ollama",
		107: "/opt/homebrew/bin/node",
	}
	execPath := func(pid int) (string, error) {
		return binPaths[pid], nil
	}

	listeners := []ports.Listener{
		// Reachable PostgreSQL on both IPv4 and IPv6 wildcard: should produce ONE item with ONE port detail.
		{PID: 101, Command: "postgres", Addr: "*", Port: 5432},
		{PID: 101, Command: "postgres", Addr: "0.0.0.0", Port: 5432},
		// Loopback-only Redis: safe, skipped.
		{PID: 102, Command: "redis-server", Addr: "127.0.0.1", Port: 6379},
		{PID: 102, Command: "redis-server", Addr: "::1", Port: 6379},
		// Ordinary web dev server on wildcard: skipped so normal dev servers do not spam.
		{PID: 103, Command: "node", Addr: "*", Port: 3000},
		{PID: 103, Command: "node", Addr: "0.0.0.0", Port: 8080},
		// Docker proxy publishing PostgreSQL: skipped because DockerExposure owns container ports.
		{PID: 104, Command: "com.docker.backend", Addr: "*", Port: 5432},
		// macOS system daemon: skipped.
		{PID: 105, Command: "ControlCenter", Addr: "*", Port: 5000},
		// Reachable Ollama API: flagged.
		{PID: 106, Command: "ollama", Addr: "[::]", Port: 11434},
		// Reachable Node inspector debugger: flagged.
		{PID: 107, Command: "node", Addr: "0.0.0.0", Port: 9229},
	}

	// Simulate a running Docker container publishing 11434: Ollama on host port 11434
	// should NOT be suppressed unless that port is published by Docker, so test both with
	// and without a Docker container publishing 11434.
	got := MacPortExposure(listeners, execPath, nil, at)
	if len(got) != 3 {
		t.Fatalf("len(MacPortExposure) = %d, want 3 (%+v)", len(got), got)
	}

	byID := map[string]Item{}
	for _, it := range got {
		byID[it.ID] = it
		if it.Area != AreaMac || it.Kind != KindExposure || it.Verdict != VerdictPassive {
			t.Errorf("item %s classification = (%q, %q, %q), want (mac, exposure, passive)", it.ID, it.Area, it.Kind, it.Verdict)
		}
		if len(it.Steps) == 0 {
			t.Errorf("item %s has no remediation steps", it.ID)
		}
	}

	pg, ok := byID["mac-port|postgres|5432"]
	if !ok {
		t.Fatalf("missing postgres item; got %+v", got)
	}
	if pg.Origin != "service · postgres" || pg.FlowMeta != ":5432" {
		t.Errorf("postgres origin/meta = (%q, %q), want (service · postgres, :5432)", pg.Origin, pg.FlowMeta)
	}
	// Dual-stack duplicate on 5432 must be collapsed into a single port detail (plus binary detail).
	portDetails := 0
	for _, d := range pg.Details {
		if d.Tone == ToneWarn {
			portDetails++
		}
	}
	if portDetails != 1 {
		t.Errorf("postgres warn details = %d, want 1 (deduplicated dual-stack)", portDetails)
	}

	if _, ok := byID["mac-port|ollama|11434"]; !ok {
		t.Errorf("missing ollama item; got %+v", got)
	}
	if _, ok := byID["mac-port|node|9229"]; !ok {
		t.Errorf("missing node inspector item; got %+v", got)
	}

	// When a running Docker container publishes port 11434, MacPortExposure skips
	// host listeners on 11434 to avoid duplicating the Docker card.
	containers := []docker.Container{{
		Name: "ollama-box", State: "running",
		Ports: []docker.Port{{IP: "0.0.0.0", PublicPort: 11434}},
	}}
	deduped := MacPortExposure(listeners, execPath, containers, at)
	if len(deduped) != 2 {
		t.Fatalf("with docker publishing 11434, len = %d, want 2 (%+v)", len(deduped), deduped)
	}
}
