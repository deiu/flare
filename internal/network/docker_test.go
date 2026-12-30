package network

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
)

func TestDockerExposureFlagsSensitiveHostAccessAndSkipsNormalMounts(t *testing.T) {
	home := "/Users/alice"
	at := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		containers []docker.Container
		wantCount  int
		wantTarget string
		wantMeta   string
	}{
		{
			name: "stopped container with ssh mount is skipped",
			containers: []docker.Container{{
				Name: "old-box", State: "exited", ImageRef: "alpine:3.20",
				Mounts: []docker.Mount{{Type: "bind", Source: "/Users/alice/.ssh", Destination: "/root/.ssh", RW: false}},
			}},
			wantCount: 0,
		},
		{
			name: "normal project code bind mount produces no finding",
			containers: []docker.Container{{
				Name: "web", State: "running", ImageRef: "node:22",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/Users/alice/dev/checkout-web", Destination: "/app", RW: true},
					{Type: "volume", Source: "pgdata", Destination: "/var/lib/postgresql/data", RW: true},
				},
			}},
			wantCount: 0,
		},
		{
			name: "ssh and docker socket mounts are flagged with tilde and ro/rw mode",
			containers: []docker.Container{{
				Name: "dev-toolbox", State: "running", ImageRef: "local/dev-toolbox:latest",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/Users/alice/.ssh", Destination: "/root/.ssh", RW: false},
					{Type: "bind", Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock", RW: true},
				},
			}},
			wantCount:  1,
			wantTarget: "~/.ssh, /var/run/docker.sock",
			wantMeta:   "ro / rw",
		},
		{
			name: "macOS Data volume prefix under aws credentials is normalized",
			containers: []docker.Container{{
				Name: "worker", State: "running", ImageRef: "ghcr.io/acme/worker:2.4",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/System/Volumes/Data/Users/alice/.aws/credentials", Destination: "/root/.aws/credentials", RW: false},
				},
			}},
			wantCount:  1,
			wantTarget: "~/.aws/credentials",
			wantMeta:   "ro",
		},
		{
			name: "mounting entire home folder is flagged",
			containers: []docker.Container{{
				Name: "shell", State: "running", ImageRef: "ubuntu:24.04",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/Users/alice", Destination: "/hosthome", RW: true},
				},
			}},
			wantCount:  1,
			wantTarget: "~",
			wantMeta:   "rw",
		},
		{
			name: "standalone host network container on macOS is skipped",
			containers: []docker.Container{{
				Name: "spannercg-omni", State: "running", ImageRef: "spannercg-omni:local",
				NetworkMode: "host",
			}},
			wantCount: 0,
		},
		{
			name: "privileged container with host network is flagged with steps and secondary host-network detail",
			containers: []docker.Container{{
				Name: "net-debug", State: "running", ImageRef: "nicolaka/netshoot:latest",
				Privileged: true, NetworkMode: "host",
			}},
			wantCount:  1,
			wantTarget: "--privileged",
			wantMeta:   "runtime",
		},
		{
			name: "container publishing sensitive port on wildcard is flagged with LAN meta",
			containers: []docker.Container{{
				Name: "local-pg", State: "running", ImageRef: "postgres:16",
				Ports: []docker.Port{
					{IP: "0.0.0.0", PublicPort: 5432},
					{IP: "::", PublicPort: 5432},
				},
			}},
			wantCount:  1,
			wantTarget: ":5432 (PostgreSQL)",
			wantMeta:   "LAN",
		},
		{
			name: "container publishing sensitive port on localhost only or ordinary web port produces no finding",
			containers: []docker.Container{{
				Name: "safe-pg", State: "running", ImageRef: "postgres:16",
				Ports: []docker.Port{
					{IP: "127.0.0.1", PublicPort: 5432},
					{IP: "0.0.0.0", PublicPort: 8080},
				},
			}},
			wantCount: 0,
		},
		{
			name: "container with both sensitive mount and LAN-exposed port combines into one item",
			containers: []docker.Container{{
				Name: "dev-redis", State: "running", ImageRef: "redis:7",
				Mounts: []docker.Mount{{Type: "bind", Source: "/Users/alice/.ssh", Destination: "/root/.ssh", RW: false}},
				Ports:  []docker.Port{{IP: "0.0.0.0", PublicPort: 6379}},
			}},
			wantCount:  1,
			wantTarget: "~/.ssh, :6379 (Redis)",
			wantMeta:   "ro",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DockerExposure(tc.containers, home, at)
			if len(got) != tc.wantCount {
				t.Fatalf("len(DockerExposure) = %d, want %d (%+v)", len(got), tc.wantCount, got)
			}
			if tc.wantCount == 0 {
				return
			}
			item := got[0]
			if item.Kind != KindExposure || item.Area != AreaDocker || item.Verdict != VerdictPassive {
				t.Errorf("classification = (%q, %q, %q), want (exposure, docker, passive)", item.Kind, item.Area, item.Verdict)
			}
			if item.Target != tc.wantTarget {
				t.Errorf("Target = %q, want %q", item.Target, tc.wantTarget)
			}
			if item.FlowMeta != tc.wantMeta {
				t.Errorf("FlowMeta = %q, want %q", item.FlowMeta, tc.wantMeta)
			}
			if item.SeenAt == nil || !item.SeenAt.Equal(at) {
				t.Errorf("SeenAt = %v, want %v", item.SeenAt, at)
			}
			if len(item.Steps) == 0 {
				t.Errorf("Steps is empty, want concrete remediation guidance")
			}
		})
	}
}

func TestMergeByAreaReplacesOnlyCheckedAreaAndOrdersEventsFirst(t *testing.T) {
	saved := []Item{
		{ID: "docker-exposure|old", Kind: KindExposure, Area: AreaDocker, Verdict: VerdictPassive},
		{ID: "code-event|1", Kind: KindEvent, Area: AreaCode, Verdict: VerdictBlocked, Urgent: true},
	}
	check := []Item{
		{ID: "docker-exposure|fresh", Kind: KindExposure, Area: AreaDocker, Verdict: VerdictPassive},
	}
	got := MergeByArea(saved, check, AreaDocker)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2 (%+v)", len(got), got)
	}
	if got[0].ID != "code-event|1" || got[1].ID != "docker-exposure|fresh" {
		t.Errorf("merged order = [%s, %s], want [code-event|1, docker-exposure|fresh]", got[0].ID, got[1].ID)
	}
}
