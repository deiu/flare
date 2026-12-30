package network

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
)

const macDataVolumePrefix = "/System/Volumes/Data"

// sensitiveHomePaths lists paths relative to the user's home folder whose
// contents hold credentials or keys. Only these exact paths (or files inside
// them) are flagged; ordinary code subfolders under home are never flagged.
var sensitiveHomePaths = []struct {
	rel   string
	label string
}{
	{rel: ".ssh", label: "SSH keys"},
	{rel: ".aws", label: "AWS credentials"},
	{rel: ".gnupg", label: "GPG keys"},
	{rel: ".kube", label: "Kubernetes config"},
	{rel: ".docker", label: "Docker config"},
	{rel: ".config/gh", label: "GitHub CLI auth"},
	{rel: ".netrc", label: "Netrc credentials"},
	{rel: "Library/Keychains", label: "macOS Keychains"},
}

// DockerExposure builds passive Network exposure items for running Docker
// containers that hold sensitive host bind mounts or --privileged mode.
// Stopped containers are skipped because they cannot leak data while stopped,
// and standalone --network host is skipped on macOS because it shares only the
// Docker VM network namespace and is common for local dev tools.
func DockerExposure(containers []docker.Container, home string, seenAt time.Time) []Item {
	cleanHome := normalizeHostPath(home)
	var items []Item
	for _, ct := range containers {
		if ct.State != "running" {
			continue
		}
		item, ok := containerExposure(ct, cleanHome, seenAt)
		if ok {
			items = append(items, item)
		}
	}
	SortItems(items)
	return items
}

func containerExposure(ct docker.Container, cleanHome string, seenAt time.Time) (Item, bool) {
	var targets []string
	var details []Detail
	seenTarget := map[string]bool{}
	var hasRW, hasRO, hasSocket, hasPath bool

	for _, m := range ct.Mounts {
		if m.Type != "bind" || m.Source == "" {
			continue
		}
		short, label, risky := classifyHostMount(m.Source, cleanHome)
		if !risky {
			continue
		}
		if label == "Docker socket" {
			hasSocket = true
		} else {
			hasPath = true
		}
		mode := "ro"
		if m.RW {
			mode = "rw"
			hasRW = true
		} else {
			hasRO = true
		}
		if !seenTarget[short] {
			seenTarget[short] = true
			targets = append(targets, short)
		}
		val := fmt.Sprintf("%s -> %s (%s)", short, m.Destination, mode)
		if m.Destination == "" {
			val = fmt.Sprintf("%s (%s)", short, mode)
		}
		details = append(details, Detail{Label: label, Value: val, Tone: ToneWarn})
	}

	if ct.Privileged {
		if !seenTarget["--privileged"] {
			seenTarget["--privileged"] = true
			targets = append(targets, "--privileged")
		}
		details = append(details, Detail{
			Label: "Privileged container",
			Value: "Full host capabilities inside the Docker VM",
			Tone:  ToneWarn,
		})
	}

	exposedPorts := reachableSensitivePorts(ct.Ports)
	for _, ep := range exposedPorts {
		short := fmt.Sprintf(":%d (%s)", ep.port, ep.service)
		if !seenTarget[short] {
			seenTarget[short] = true
			targets = append(targets, short)
		}
		details = append(details, Detail{
			Label: ep.service + " port",
			Value: fmt.Sprintf("%s:%d (reachable from LAN)", ep.addr, ep.port),
			Tone:  ToneWarn,
		})
	}

	if len(details) == 0 {
		return Item{}, false
	}

	if ct.NetworkMode == "host" {
		details = append(details, Detail{
			Label: "Host network",
			Value: "Also shares the Docker VM network stack directly",
		})
	}

	name := ct.Name
	if name == "" {
		name = ct.ImageRef
	}
	if name == "" {
		name = ct.ID
	}
	image := ct.ImageRef
	if image != "" {
		details = append(details, Detail{Label: "Image", Value: image})
	}

	targetSummary := strings.Join(targets, ", ")
	if len(targets) > 2 {
		targetSummary = fmt.Sprintf("%s +%d more", strings.Join(targets[:2], ", "), len(targets)-2)
	}

	flowLabel := "mounted in"
	flowMeta := accessModeLabel(hasRO, hasRW)
	if !hasRO && !hasRW {
		if len(exposedPorts) > 0 && !ct.Privileged {
			flowLabel = "publishes"
			flowMeta = "LAN"
		} else {
			flowLabel = "granted to"
			flowMeta = "runtime"
		}
	}

	var at *time.Time
	if !seenAt.IsZero() {
		t := seenAt.UTC()
		at = &t
	}

	return Item{
		ID:        "docker-exposure|" + name,
		Kind:      KindExposure,
		Area:      AreaDocker,
		Verdict:   VerdictPassive,
		Target:    targetSummary,
		TargetSub: hostTargetSub(hasRO, hasRW, ct.Privileged, len(exposedPorts) > 0),
		Origin:    "container · " + name,
		OriginSub: image,
		FlowLabel: flowLabel,
		FlowMeta:  flowMeta,
		Badge:     "Advisory",
		Summary:   exposureSummary(name, hasRO || hasRW, ct.Privileged, len(exposedPorts) > 0),
		SeenAt:    at,
		Details:   details,
		Steps:     exposureSteps(hasSocket, hasPath, ct.Privileged, exposedPorts),
	}, true
}

type containerPortExposure struct {
	port    int
	service string
	addr    string
}

func reachableSensitivePorts(ps []docker.Port) []containerPortExposure {
	byPort := map[int]containerPortExposure{}
	for _, p := range ps {
		if p.PublicPort <= 0 || !isReachableBindAddr(p.IP) {
			continue
		}
		service, risky := sensitivePorts[p.PublicPort]
		if !risky {
			continue
		}
		if _, exists := byPort[p.PublicPort]; !exists {
			byPort[p.PublicPort] = containerPortExposure{
				port:    p.PublicPort,
				service: service,
				addr:    displayBindAddr(p.IP),
			}
		}
	}
	if len(byPort) == 0 {
		return nil
	}
	out := make([]containerPortExposure, 0, len(byPort))
	for _, e := range byPort {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b containerPortExposure) int { return a.port - b.port })
	return out
}

// classifyHostMount decides whether a bind mount source exposes sensitive host
// paths, returning a short display name (with ~ for home) and a human label.
// Normal project subfolders inside home return false so dev bind mounts never
// cause false alarms.
func classifyHostMount(source, cleanHome string) (short, label string, risky bool) {
	p := normalizeHostPath(source)
	if p == "" {
		return "", "", false
	}
	if p == "/" {
		return "/", "Host root filesystem", true
	}
	if isDockerSocket(p) {
		return shortenHome(p, cleanHome), "Docker socket", true
	}
	if cleanHome != "" {
		if p == cleanHome {
			return "~", "Home folder", true
		}
		for _, spec := range sensitiveHomePaths {
			full := filepath.Join(cleanHome, spec.rel)
			if p == full || strings.HasPrefix(p, full+"/") {
				return shortenHome(p, cleanHome), spec.label, true
			}
		}
	}
	return "", "", false
}

// isDockerSocket catches the standard Linux and macOS Docker/OrbStack/Colima
// daemon sockets because mounting any of them grants host-level container control.
func isDockerSocket(p string) bool {
	return filepath.Base(p) == "docker.sock"
}

// normalizeHostPath cleans a host path and strips the macOS /System/Volumes/Data
// prefix that some runtimes report for paths under /Users or /var.
func normalizeHostPath(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if clean == macDataVolumePrefix {
		return "/"
	}
	if rest, ok := strings.CutPrefix(clean, macDataVolumePrefix+"/"); ok {
		return "/" + rest
	}
	return clean
}

func shortenHome(p, cleanHome string) string {
	if cleanHome == "" {
		return p
	}
	if p == cleanHome {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, cleanHome+"/"); ok {
		return "~/" + rest
	}
	return p
}

func accessModeLabel(hasRO, hasRW bool) string {
	switch {
	case hasRO && hasRW:
		return "ro / rw"
	case hasRW:
		return "rw"
	case hasRO:
		return "ro"
	default:
		return ""
	}
}

func hostTargetSub(hasRO, hasRW, privileged, hasPort bool) string {
	var parts []string
	if hasRO || hasRW {
		parts = append(parts, "Sensitive host mount")
	}
	if privileged {
		parts = append(parts, "Privileged")
	}
	if hasPort {
		parts = append(parts, "LAN-exposed port")
	}
	return strings.Join(parts, " · ")
}

func exposureSummary(name string, hasMount, privileged, hasPort bool) string {
	var parts []string
	if hasMount {
		parts = append(parts, "read sensitive host files")
	}
	if privileged {
		parts = append(parts, "run with full container privileges")
	}
	if hasPort {
		parts = append(parts, "accept connections from other devices on your local network")
	}
	if !hasMount && !privileged && hasPort {
		return fmt.Sprintf(
			"No outbound leak has been observed. Running container %s publishes a sensitive service port on all network interfaces, so other devices on the same Wi-Fi or LAN can reach it.",
			name,
		)
	}
	return fmt.Sprintf(
		"No outbound leak has been observed. Running container %s can %s if compromised.",
		name, joinWords(parts),
	)
}

func exposureSteps(hasSocket, hasPath, privileged bool, exposedPorts []containerPortExposure) []string {
	var steps []string
	if hasSocket {
		steps = append(steps,
			"Remove the docker.sock bind mount from your container config, or put a read-only Docker socket proxy in front of it.")
	}
	if hasPath {
		steps = append(steps,
			"Recreate the container without mounting sensitive host folders. If it needs one credential, pass a scoped token or mount only that file read-only.")
	}
	if privileged {
		steps = append(steps,
			"Recreate the container without --privileged and grant only the specific Linux capabilities it needs (--cap-add).")
	}
	if len(exposedPorts) == 1 {
		p := exposedPorts[0].port
		steps = append(steps,
			fmt.Sprintf("Bind port %d to localhost only (-p 127.0.0.1:%d:%d) so other devices on your local network cannot reach it.", p, p, p))
	} else if len(exposedPorts) > 1 {
		steps = append(steps,
			"Bind published service ports to localhost only (for example, -p 127.0.0.1:<port>:<port>) so other devices on your local network cannot reach them.")
	}
	return steps
}

func joinWords(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	default:
		return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
	}
}
