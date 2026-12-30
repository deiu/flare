package network

import (
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/ports"
)

// sensitivePorts lists well-known database, cache, broker, orchestration,
// local-AI, and debugger ports that should bind to localhost (127.0.0.1 / ::1)
// on a developer Mac rather than all network interfaces. Ordinary web dev
// ports (80, 443, 3000, 5000, 5173, 8000, 8080, 9000) are deliberately left
// out to avoid noise on intentional local dev servers.
var sensitivePorts = map[int]string{
	1883:  "MQTT broker",
	2375:  "Docker daemon TCP",
	2379:  "etcd",
	3306:  "MySQL",
	4222:  "NATS",
	5005:  "Java debug (JDWP)",
	5432:  "PostgreSQL",
	5672:  "RabbitMQ",
	6379:  "Redis",
	6443:  "Kubernetes API",
	7474:  "Neo4j HTTP",
	7687:  "Neo4j Bolt",
	8086:  "InfluxDB",
	8123:  "ClickHouse HTTP",
	8200:  "Vault",
	8265:  "Ray dashboard",
	8500:  "Consul",
	8888:  "Jupyter",
	9042:  "Cassandra",
	9092:  "Kafka",
	9200:  "Elasticsearch",
	9222:  "Chrome DevTools",
	9229:  "Node.js inspector",
	9300:  "Elasticsearch transport",
	11211: "Memcached",
	11434: "Ollama",
	15672: "RabbitMQ management",
	26257: "CockroachDB",
	27017: "MongoDB",
}

// MacPortExposure builds passive Network exposure items for local Mac
// processes listening on non-loopback addresses on sensitive developer,
// database, AI, or debugger ports. Loopback listeners, macOS system daemons,
// and Docker VM port proxies (already attributed to their container by
// DockerExposure) are skipped so there is zero noise or duplication.
func MacPortExposure(
	listeners []ports.Listener,
	execPath func(pid int) (string, error),
	containers []docker.Container,
	seenAt time.Time,
) []Item {
	dockerPorts := map[int]bool{}
	for _, ct := range containers {
		if ct.State != "running" {
			continue
		}
		for _, p := range ct.Ports {
			if p.PublicPort > 0 && isReachableBindAddr(p.IP) {
				dockerPorts[p.PublicPort] = true
			}
		}
	}

	paths := map[int]string{}
	type procKey struct {
		name string
		path string
	}
	type portBind struct {
		port    int
		service string
		addr    string
	}
	grouped := map[procKey]map[int]portBind{}

	for _, l := range listeners {
		service, risky := sensitivePorts[l.Port]
		if !risky || !isReachableBindAddr(l.Addr) {
			continue
		}
		if dockerPorts[l.Port] {
			continue
		}
		ep, ok := paths[l.PID]
		if !ok {
			if execPath != nil {
				if p, err := execPath(l.PID); err == nil {
					ep = p
				}
			}
			paths[l.PID] = ep
		}
		if isSystemOrVMProxy(l.Command, ep) {
			continue
		}
		name := strings.TrimSpace(l.Command)
		if name == "" && ep != "" {
			name = filepath.Base(ep)
		}
		if name == "" {
			name = fmt.Sprintf("pid %d", l.PID)
		}
		key := procKey{name: name, path: ep}
		if grouped[key] == nil {
			grouped[key] = map[int]portBind{}
		}
		// Keep one entry per port even if a service binds both 0.0.0.0 and ::.
		if _, exists := grouped[key][l.Port]; !exists {
			grouped[key][l.Port] = portBind{port: l.Port, service: service, addr: displayBindAddr(l.Addr)}
		}
	}

	var at *time.Time
	if !seenAt.IsZero() {
		t := seenAt.UTC()
		at = &t
	}

	var items []Item
	for key, portMap := range grouped {
		portNums := make([]int, 0, len(portMap))
		for p := range portMap {
			portNums = append(portNums, p)
		}
		slices.Sort(portNums)

		var targets []string
		var details []Detail
		for _, p := range portNums {
			b := portMap[p]
			targets = append(targets, fmt.Sprintf(":%d (%s)", b.port, b.service))
			details = append(details, Detail{
				Label: b.service,
				Value: fmt.Sprintf("%s:%d (reachable from LAN)", b.addr, b.port),
				Tone:  ToneWarn,
			})
		}
		if key.path != "" {
			details = append(details, Detail{Label: "Process", Value: key.path})
		}

		targetSummary := strings.Join(targets, ", ")
		if len(targets) > 2 {
			targetSummary = fmt.Sprintf("%s +%d more", strings.Join(targets[:2], ", "), len(targets)-2)
		}

		portTag := fmt.Sprintf(":%d", portNums[0])
		if len(portNums) > 1 {
			portTag = fmt.Sprintf("%d ports", len(portNums))
		}

		items = append(items, Item{
			ID:        "mac-port|" + key.name + "|" + strconv.Itoa(portNums[0]),
			Kind:      KindExposure,
			Area:      AreaMac,
			Verdict:   VerdictPassive,
			Target:    targetSummary,
			TargetSub: "Reachable on local network",
			Origin:    "service · " + key.name,
			OriginSub: key.path,
			FlowLabel: "listens on",
			FlowMeta:  portTag,
			Badge:     "Advisory",
			Summary: fmt.Sprintf(
				"No outbound leak has been observed. Local process %s listens on %s across all network interfaces, making it reachable by other devices on the same Wi-Fi or LAN.",
				key.name, targetSummary,
			),
			SeenAt:  at,
			Details: details,
			Steps: []string{
				fmt.Sprintf("Reconfigure %s to bind to 127.0.0.1 (localhost) instead of 0.0.0.0 or * unless other machines need to connect to it.", key.name),
				"If remote access is intentional, make sure authentication is enabled and macOS Firewall restricts incoming connections.",
			},
		})
	}
	SortItems(items)
	return items
}

// isReachableBindAddr returns true when a bind address accepts connections
// from other hosts on the network (wildcard "*", "", "0.0.0.0", "::", or a
// non-loopback IP). Loopback addresses (127.0.0.0/8, ::1, localhost) return
// false.
func isReachableBindAddr(addr string) bool {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" || trimmed == "*" {
		return true
	}
	trimmed = strings.Trim(trimmed, "[]")
	host, _, _ := strings.Cut(trimmed, "%")
	if strings.EqualFold(host, "localhost") {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsUnspecified() || !ip.IsLoopback()
}

func displayBindAddr(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" || trimmed == "*" {
		return "0.0.0.0"
	}
	return trimmed
}

// isSystemOrVMProxy filters out macOS system daemons (AirPlay, AirDrop,
// Continuity) and container VM proxies whose published ports are already
// attributed to their exact container by DockerExposure.
func isSystemOrVMProxy(command, execPath string) bool {
	if strings.HasPrefix(execPath, "/System/") ||
		strings.HasPrefix(execPath, "/usr/libexec/") ||
		strings.HasPrefix(execPath, "/usr/sbin/") {
		return true
	}
	lowerCmd := strings.ToLower(command)
	lowerPath := strings.ToLower(execPath)
	for _, sys := range []string{
		"controlcenter", "rapportd", "airplayxpchelper", "mdnsresponder",
		"sharingd", "identityservicesd",
	} {
		if lowerCmd == sys {
			return true
		}
	}
	for _, proxy := range []string{
		"com.docker.backend", "docker-proxy", "vpnkit", "orbstack",
		"limactl", "gvproxy", "qemu-system", "vfkit", "podman",
	} {
		if strings.Contains(lowerCmd, proxy) || strings.Contains(lowerPath, proxy) {
			return true
		}
	}
	return false
}
