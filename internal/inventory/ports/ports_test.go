package ports

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// The IPv4 and wildcard lines are a real capture from `lsof -nP -iTCP
// -sTCP:LISTEN -FpcnT` on macOS with the process names and PIDs replaced. lsof
// prints a wildcard listener as `*:port` and an IPv6 address in brackets; this
// Mac had no IPv6 listener, so those lines follow the lsof manual's format.
const lsofSample = `p404
cappone
f9
n*:53305
TST=LISTEN
TQR=0
TQS=0
f13
n*:53305
TST=LISTEN
TQR=0
TQS=0
p506
cservicetwo
f10
n127.0.0.1:5000
TST=LISTEN
p777
cthree
f4
n[::1]:8080
TST=LISTEN
f5
n[fe80:1::2]:9090
TST=LISTEN
`

func TestParseLsofF(t *testing.T) {
	got := parseLsofF([]byte(lsofSample))
	want := []Listener{
		{PID: 404, Command: "appone", Addr: "*", Port: 53305},
		{PID: 404, Command: "appone", Addr: "*", Port: 53305},
		{PID: 506, Command: "servicetwo", Addr: "127.0.0.1", Port: 5000},
		{PID: 777, Command: "three", Addr: "::1", Port: 8080},
		{PID: 777, Command: "three", Addr: "fe80:1::2", Port: 9090},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d listeners, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("listener %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func execFrom(m map[int]string) func(int) (string, error) {
	return func(pid int) (string, error) {
		if p, ok := m[pid]; ok {
			return p, nil
		}
		return "", errors.New("not permitted")
	}
}

func comp(name, path string) inventory.Component {
	return kindComp(inventory.KindApp, name, path)
}

func kindComp(k inventory.Kind, name, path string) inventory.Component {
	return inventory.Component{Kind: k, Name: name, Location: inventory.Location{Path: path}}
}

func TestLoopbackIgnored(t *testing.T) {
	for _, tc := range []struct {
		addr    string
		exposed bool
	}{
		{"127.0.0.1", false},
		{"127.5.6.7", false},
		{"::1", false},
		{"localhost", false},
		{"*", true},
		{"0.0.0.0", true},
		{"::", true},
		{"192.168.1.20", true},
		{"[::ffff:127.0.0.1]", false},
		{"::ffff:127.0.0.1", false},
		{"::1%lo0", false},
		{"fe80::1%en0", true},
		{"not-an-address", false},
		{"", false},
	} {
		t.Run(tc.addr, func(t *testing.T) {
			comps := []inventory.Component{comp("redis", "/opt/homebrew/Cellar/redis/7.2.0")}
			ls := []Listener{{PID: 1, Addr: tc.addr, Port: 6379}}
			exec := execFrom(map[int]string{1: "/opt/homebrew/Cellar/redis/7.2.0/bin/redis-server"})
			got := Apply(comps, ls, exec, nil)
			if got[0].Exposure.Exposed != tc.exposed {
				t.Errorf("exposed = %v, want %v", got[0].Exposure.Exposed, tc.exposed)
			}
			if tc.exposed && (got[0].Exposure.Port != 6379 || got[0].Exposure.Reason != "listens on port 6379") {
				t.Errorf("exposure = %+v", got[0].Exposure)
			}
		})
	}
}

func TestApplyConnectsExecPathOnSegmentBoundary(t *testing.T) {
	comps := []inventory.Component{
		comp("foo", "/Applications/Foo.app"),
		comp("foo2", "/Applications/Foo.app2"),
		comp("inner", "/Applications/Foo.app/Contents/Helpers/Inner"),
		comp("lonely", "/Applications/Bar.app"),
	}
	ls := []Listener{
		{PID: 1, Addr: "*", Port: 9000},
		{PID: 2, Addr: "*", Port: 9001},
		{PID: 3, Addr: "*", Port: 9002},
		{PID: 4, Addr: "*", Port: 9003},
	}
	exec := execFrom(map[int]string{
		1: "/Applications/Foo.app/Contents/MacOS/foo",
		2: "/Applications/Foo.app2/Contents/MacOS/foo2",
		3: "/Applications/Foo.app/Contents/Helpers/Inner/run",
		// Bar.app2 shares the text prefix of Bar.app but is another folder.
		4: "/Applications/Bar.app2/Contents/MacOS/bar",
	})
	got := Apply(comps, ls, exec, nil)
	for i, wantPort := range []int{9000, 9001, 9002, 0} {
		if got[i].Exposure.Port != wantPort {
			t.Errorf("%s port = %d, want %d", got[i].Name, got[i].Exposure.Port, wantPort)
		}
	}
}

func TestApplyKeepsLowestPortAndSkipsUnreadableProcess(t *testing.T) {
	comps := []inventory.Component{comp("redis", "/opt/homebrew/Cellar/redis/7.2.0")}
	ls := []Listener{
		{PID: 1, Addr: "*", Port: 7000},
		{PID: 1, Addr: "*", Port: 6379},
		{PID: 99, Addr: "*", Port: 80},
	}
	exec := execFrom(map[int]string{1: "/opt/homebrew/Cellar/redis/7.2.0/bin/redis-server"})
	got := Apply(comps, ls, exec, nil)
	if got[0].Exposure.Port != 6379 {
		t.Errorf("port = %d, want 6379", got[0].Exposure.Port)
	}
}

func TestApplyInternetContentExposesWithoutPort(t *testing.T) {
	comps := []inventory.Component{
		comp("chrome", "/Applications/Google Chrome.app"),
		comp("redis", "/opt/homebrew/Cellar/redis/7.2.0"),
		comp("browser2", "/Applications/B.app"),
	}
	products := []feed.Product{
		{ID: "chrome", Exposed: "internet_content"},
		{ID: "redis"},
		{ID: "browser2", Exposed: "internet_content"},
	}
	ls := []Listener{{PID: 5, Addr: "*", Port: 4000}}
	exec := execFrom(map[int]string{5: "/Applications/B.app/Contents/MacOS/b"})
	got := Apply(comps, ls, exec, products)
	if e := got[0].Exposure; !e.Exposed || e.Reason != "opens internet content" || e.Port != 0 {
		t.Errorf("chrome exposure = %+v", e)
	}
	if got[1].Exposure.Exposed {
		t.Errorf("redis must not be exposed: %+v", got[1].Exposure)
	}
	if e := got[2].Exposure; e.Reason != "listens on port 4000" || e.Port != 4000 {
		t.Errorf("a port reason must win over internet content: %+v", e)
	}
}

func TestParseLsofFSkipsABadLineAndKeepsTheRest(t *testing.T) {
	out := "pxyz\ncbad\nn*:1111\np5\ncgood\nnno-port-here\nn*:2222\n"
	got := parseLsofF([]byte(out))
	want := []Listener{{PID: 5, Command: "good", Addr: "*", Port: 2222}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestApplyOneProcessOnLoopbackAndWildcardIsExposed(t *testing.T) {
	comps := []inventory.Component{comp("redis", "/opt/homebrew/Cellar/redis/7.2.0")}
	ls := []Listener{
		{PID: 1, Addr: "127.0.0.1", Port: 6379},
		{PID: 1, Addr: "*", Port: 7000},
	}
	exec := execFrom(map[int]string{1: "/opt/homebrew/Cellar/redis/7.2.0/bin/redis-server"})
	got := Apply(comps, ls, exec, nil)
	if e := got[0].Exposure; !e.Exposed || e.Port != 7000 {
		t.Errorf("exposure = %+v, want exposed on port 7000", e)
	}
}

func TestApplyFollowsALinkToTheCellar(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cellar := filepath.Join(dir, "Cellar", "redis", "7.2.0")
	if err := os.MkdirAll(filepath.Join(cellar, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cellar, "bin", "redis-server"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "opt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cellar, filepath.Join(dir, "opt", "redis")); err != nil {
		t.Fatal(err)
	}
	comps := []inventory.Component{comp("redis", cellar)}
	ls := []Listener{{PID: 1, Addr: "*", Port: 6379}}
	exec := execFrom(map[int]string{1: filepath.Join(dir, "opt", "redis", "bin", "redis-server")})
	got := Apply(comps, ls, exec, nil)
	if got[0].Exposure.Port != 6379 {
		t.Errorf("exposure = %+v, want port 6379", got[0].Exposure)
	}
}

func TestApplyInternetContentIgnoresPackagesAndRuntimesWithAProductName(t *testing.T) {
	comps := []inventory.Component{
		kindComp(inventory.KindPackage, "chrome", "/code/app/package-lock.json"),
		kindComp(inventory.KindRuntime, "chrome", "/opt/x"),
		kindComp(inventory.KindCask, "chrome", "/opt/homebrew/Caskroom/google-chrome/1"),
		kindComp(inventory.KindExtension, "chrome", "/ext"),
	}
	got := Apply(comps, nil, nil, []feed.Product{{ID: "chrome", Exposed: "internet_content"}})
	for i, want := range []bool{false, false, true, true} {
		if got[i].Exposure.Exposed != want {
			t.Errorf("%s: exposed = %v, want %v", got[i].Kind, got[i].Exposure.Exposed, want)
		}
	}
}

func TestApplyExposesEveryComponentAtTheWinningPath(t *testing.T) {
	cellar := "/opt/homebrew/Cellar/node/20.1.0"
	comps := []inventory.Component{
		kindComp(inventory.KindFormula, "node", cellar),
		kindComp(inventory.KindRuntime, "node", cellar),
		kindComp(inventory.KindFormula, "other", "/opt/homebrew/Cellar"),
	}
	ls := []Listener{{PID: 1, Addr: "*", Port: 3000}}
	got := Apply(comps, ls, execFrom(map[int]string{1: cellar + "/bin/node"}), nil)
	for i, want := range []bool{true, true, false} {
		if got[i].Exposure.Exposed != want {
			t.Errorf("component %d (%s): exposed = %v, want %v", i, got[i].Kind, got[i].Exposure.Exposed, want)
		}
	}
}
