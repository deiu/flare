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

// Listening runs `lsof -nP -iTCP -sTCP:LISTEN -FpcnT` and parses its field
// output. lsof exits with status 1 when it finds nothing, which is not an
// error here.
func (LsofLister) Listening(ctx context.Context) ([]Listener, error) {
	ctx, cancel := context.WithTimeout(ctx, lsofTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-FpcnT").Output()
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) || len(out) > 0 || ctx.Err() != nil {
			return nil, fmt.Errorf("lsof: %w", err)
		}
	}
	return parseLsofF(out)
}

// parseLsofF reads lsof -F output. A "p" line starts a process, "c" names its
// command, and each "n" line is the name of one socket, as host:port. Other
// field lines (f, T) are not needed.
func parseLsofF(out []byte) ([]Listener, error) {
	var ls []Listener
	var pid int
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
				return nil, fmt.Errorf("lsof pid %q: %w", val, err)
			}
			pid, cmd = n, ""
		case 'c':
			cmd = val
		case 'n':
			addr, port, err := splitHostPort(val)
			if err != nil {
				return nil, err
			}
			ls = append(ls, Listener{PID: pid, Command: cmd, Addr: addr, Port: port})
		}
	}
	return ls, nil
}

// splitHostPort splits an lsof socket name. net.SplitHostPort handles the
// bracketed IPv6 form and the "*:port" wildcard form alike.
func splitHostPort(name string) (string, int, error) {
	host, p, err := net.SplitHostPort(name)
	if err != nil {
		return "", 0, fmt.Errorf("lsof socket name %q: %w", name, err)
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		return "", 0, fmt.Errorf("lsof port in %q: %w", name, err)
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
// match.Resolve sets to the product ID.
func Apply(comps []inventory.Component, ls []Listener, execPath func(pid int) (string, error), products []feed.Product) []inventory.Component {
	out := make([]inventory.Component, len(comps))
	copy(out, comps)

	paths := map[int]string{} // one procargs2 read per pid, "" when unreadable
	for _, l := range ls {
		if isLoopback(l.Addr) {
			continue
		}
		p, seen := paths[l.PID]
		if !seen {
			var err error
			if p, err = execPath(l.PID); err != nil {
				p = ""
			}
			paths[l.PID] = p
		}
		if p == "" {
			continue
		}
		i := owner(out, p)
		if i < 0 {
			continue
		}
		e := &out[i].Exposure
		if e.Exposed && e.Port != 0 && e.Port <= l.Port {
			continue
		}
		*e = inventory.Exposure{Exposed: true, Reason: "listens on port " + strconv.Itoa(l.Port), Port: l.Port}
	}

	internet := map[string]bool{}
	for _, pr := range products {
		if pr.Exposed == productInternet {
			internet[pr.ID] = true
		}
	}
	for i := range out {
		if !out[i].Exposure.Exposed && internet[out[i].Name] {
			out[i].Exposure = inventory.Exposure{Exposed: true, Reason: reasonInternetContent}
		}
	}
	return out
}

// isLoopback reports whether a bind address is reachable only from this Mac.
// A wildcard ("*", "0.0.0.0", "::") and any other address are reachable.
func isLoopback(addr string) bool {
	if addr == "localhost" {
		return true
	}
	ip := net.ParseIP(addr)
	return ip != nil && ip.IsLoopback()
}

// owner returns the index of the component whose Location.Path is the longest
// path prefix of execPath on a segment boundary, or -1.
func owner(comps []inventory.Component, execPath string) int {
	best, bestLen := -1, 0
	for i, c := range comps {
		root := strings.TrimRight(c.Location.Path, "/")
		if root == "" || len(root) <= bestLen {
			continue
		}
		if execPath == root || strings.HasPrefix(execPath, root+"/") {
			best, bestLen = i, len(root)
		}
	}
	return best
}
