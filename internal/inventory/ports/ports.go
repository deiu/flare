// Package ports marks inventory components as exposed: a component is exposed
// when its process listens on a network port that other machines can reach, or
// when its product opens internet content (main design 6.2). A listener on a
// loopback address is not exposed (plan ruling 2).
package ports

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// lsofTimeout bounds the one lsof call per scan, so a stuck lsof cannot hold
// up the whole scan.
const lsofTimeout = 5 * time.Second

const lsofPath = "/usr/sbin/lsof"

// Listener is one listening TCP socket. Addr is the bind address without
// brackets: "*" for a wildcard bind, otherwise an IPv4 or IPv6 address.
type Listener struct {
	PID     int
	Command string
	Addr    string
	Port    int
}

// Lister lists the listening TCP sockets of the Mac. A test gives Apply a fake
// Lister's output instead of running lsof.
type Lister interface {
	Listening(ctx context.Context) ([]Listener, error)
}

// LsofLister is the production Lister. It runs lsof once.
type LsofLister struct{}

// Listening runs `/usr/sbin/lsof -nP -iTCP -sTCP:LISTEN -FpcnT` and parses its
// field output. The path is absolute so that a program earlier in PATH cannot
// stand in for lsof. lsof exits with status 1 when it cannot open some file
// or finds nothing, and it still prints what it found, so that status is not
// an error: the output is parsed.
func (LsofLister) Listening(ctx context.Context) ([]Listener, error) {
	ctx, cancel := context.WithTimeout(ctx, lsofTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, lsofPath, "-nP", "-iTCP", "-sTCP:LISTEN", "-FpcnT").Output()
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1 {
			return nil, fmt.Errorf("lsof: %w", err)
		}
	}
	return parseLsofF(out), nil
}

// parseLsofF reads lsof -F output. A "p" line starts a process, "c" names its
// command, and each "n" line is the name of one socket, as host:port. Other
// field lines (f, T) are not needed. A line that cannot be read is skipped,
// not fatal: one odd socket must not hide every other listener, and a
// skipped listener only means one component fewer is marked exposed.
func parseLsofF(out []byte) []Listener {
	var ls []Listener
	pid := -1 // -1 until a readable "p" line; n lines of a bad process are skipped
	var cmd string
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		val := line[1:]
		switch line[0] {
		case 'p':
			n, err := strconv.Atoi(val)
			if err != nil {
				n = -1
			}
			pid, cmd = n, ""
		case 'c':
			cmd = val
		case 'n':
			host, port, err := splitHostPort(val)
			if err != nil || pid < 0 {
				continue
			}
			ls = append(ls, Listener{PID: pid, Command: cmd, Addr: host, Port: port})
		}
	}
	return ls
}

// splitHostPort splits an lsof socket name. net.SplitHostPort handles the
// bracketed IPv6 form and the "*:port" wildcard form alike.
func splitHostPort(name string) (string, int, error) {
	host, p, err := net.SplitHostPort(name)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		return "", 0, err
	}
	return host, port, nil
}

// ExecPath returns the executable path of a process from the
// kern.procargs2 sysctl, with no subprocess. It fails for processes of other
// users, which the caller skips.
func ExecPath(pid int) (string, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", fmt.Errorf("procargs2 of %d: %w", pid, err)
	}
	// The buffer starts with argc (4 bytes, skipped), then the executable path
	// as a NUL-terminated string.
	if len(raw) < 4 {
		return "", fmt.Errorf("procargs2 of %d: short buffer", pid)
	}
	rest := raw[4:]
	end := bytes.IndexByte(rest, 0)
	if end <= 0 {
		return "", fmt.Errorf("procargs2 of %d: no executable path", pid)
	}
	return string(rest[:end]), nil
}

const (
	reasonInternetContent = "opens internet content"
	productInternet       = "internet_content"
)

// Apply returns comps with Exposure set. A listener counts only on a
// non-loopback address. Its process's executable path belongs to the component
// whose Location.Path is the longest path prefix of it, cut at a path segment
// (so Foo.app does not match Foo.app2). When several listeners belong to one
// component, the lowest port is kept, so the result does not depend on the
// order lsof lists them. A process whose path cannot be read (another user's)
// is skipped: it cannot be proven to belong to a component of this user. A
// component whose product has exposed "internet_content" is exposed with no
// port, unless a port already set it, because the port reason is more
// specific. Products are matched by ID against Component.Name, which
// match.Resolve sets to the product ID, for apps, casks and extensions only.
func Apply(comps []inventory.Component, ls []Listener, execPath func(pid int) (string, error), products []feed.Product) []inventory.Component {
	out := make([]inventory.Component, len(comps))
	copy(out, comps)

	paths := map[int]string{} // one procargs2 read per pid, "" when unreadable
	for _, l := range ls {
		if !reachable(l.Addr) {
			continue
		}
		p, seen := paths[l.PID]
		if !seen {
			var err error
			if p, err = execPath(l.PID); err != nil {
				p = ""
			} else if real, err := filepath.EvalSymlinks(p); err == nil {
				// A Homebrew service runs from /opt/homebrew/opt/<name>, a
				// link into the Cellar folder that the component names.
				p = real
			}
			paths[l.PID] = p
		}
		if p == "" {
			continue
		}
		for _, i := range owners(out, p) {
			e := &out[i].Exposure
			if e.Exposed && e.Port != 0 && e.Port <= l.Port {
				continue
			}
			*e = inventory.Exposure{Exposed: true, Reason: "listens on port " + strconv.Itoa(l.Port), Port: l.Port}
		}
	}

	internet := map[string]bool{}
	for _, pr := range products {
		if pr.Exposed == productInternet {
			internet[pr.ID] = true
		}
	}
	for i := range out {
		if !out[i].Exposure.Exposed && opensInternet(out[i].Kind) && internet[out[i].Name] {
			out[i].Exposure = inventory.Exposure{Exposed: true, Reason: reasonInternetContent}
		}
	}
	return out
}

// reachable reports whether a bind address can be reached from another
// machine. A wildcard ("*", "0.0.0.0", "::") is reachable, a loopback address
// (127.0.0.0/8, ::1, an IPv4-mapped loopback, "localhost") is not, and a
// "%zone" suffix is dropped before parsing. An address that does not parse is
// treated as not reachable: no exposure can be proven from it, and doubt must
// not raise an alarm (the tier would notify on it).
func reachable(addr string) bool {
	if addr == "*" {
		return true
	}
	host, _, _ := strings.Cut(addr, "%")
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsUnspecified() || !ip.IsLoopback()
}

// opensInternet reports whether a component kind can be a product that opens
// internet content. A product ID is a name in the mapping of apps, casks and
// extensions only; an npm package or a runtime that has the same name (a
// package called "chrome") is not that product.
func opensInternet(k inventory.Kind) bool {
	return k == inventory.KindApp || k == inventory.KindCask || k == inventory.KindExtension
}

// owners returns the indexes of every component whose Location.Path is the
// longest path prefix of execPath on a segment boundary. More than one
// component can share that path: the Homebrew formula and the Homebrew
// runtime both name Cellar/<name>/<version>, and both are exposed by its
// process.
func owners(comps []inventory.Component, execPath string) []int {
	var best []int
	bestLen := 0
	for i, c := range comps {
		root := strings.TrimRight(c.Location.Path, "/")
		if root == "" || len(root) < bestLen {
			continue
		}
		if execPath != root && !strings.HasPrefix(execPath, root+"/") {
			continue
		}
		if len(root) > bestLen {
			best, bestLen = nil, len(root)
		}
		best = append(best, i)
	}
	return best
}
