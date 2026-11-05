// Package gocall checks whether a Go module calls the vulnerable functions
// that Go records name (engine design 5.3). It runs the govulncheck source
// analysis against Flare's own records, in a child process, so that the
// memory the analysis needs is freed when it ends and a crash or a hang in it
// cannot stop the engine.
package gocall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/vuln/scan"

	"github.com/deiu/flare/internal/feed"
)

// Child process limits (engine design 5.3, main design 11.1). The analysis
// loads and type checks the whole module, so it gets a memory limit and a
// time limit of its own.
//
// The soft limit is the GOMEMLIMIT of the child: the Go runtime works harder
// to stay under it. The hard limit is a watchdog in the child (watchMemory):
// a live run used 724 to 1,134 MB for the call analysis, and above the hard
// limit the child stops and gives no data, so that one module cannot take
// the memory of the Mac. The limits are for the child only; the 300 MB
// target stays for the engine process (ruling R57).
const (
	childMemSoft = "1GiB"
	childMemHard = 1536 << 20
	// memHardEnv carries the hard limit, in bytes, from Check to the child.
	memHardEnv = "FLARE_GOCALL_MEM_HARD"
	// exitMemory is the exit code of a child that stopped itself above the
	// hard limit.
	exitMemory = 3
	// memWatchEvery is how often the child reads its memory.
	memWatchEvery = 100 * time.Millisecond
	// childWaitDelay is how long Check waits for the child's output to close
	// after the timeout kills it, because a `go list` started by the child
	// can keep the output open.
	childWaitDelay = 5 * time.Second
)

// childTimeout is the longest one child may run. Tests shorten it.
var childTimeout = 2 * time.Minute

// maxOutput is the most child output that Check keeps in memory. The stream
// holds the records Check wrote and the call traces, which for one module is
// far smaller; more means something is wrong, and Check gives no data. Tests
// lower it.
var maxOutput = 64 << 20

// errOutputTooLarge means the child wrote more than maxOutput bytes.
var errOutputTooLarge = errors.New("gocall: the child output is larger than the limit")

// userGoEnv lists the go settings of the user's environment that the child
// does not inherit, because each one could let the go command write to the
// module or reach the network. childEnviron sets its own values instead.
var userGoEnv = []string{
	"GOFLAGS", "GOPROXY", "GONOPROXY", "GOSUMDB", "GONOSUMDB", "GONOSUMCHECK", "GOPRIVATE",
	"GOINSECURE", "GOWORK", "GOTOOLCHAIN", "GOMEMLIMIT", "GOMAXPROCS",
}

// childCommand returns the command line that starts the child process,
// without the module and database arguments. In the engine the child is the
// engine binary itself with the hidden `gocall` subcommand. A test binary is
// not flare-engine, so MainForTests replaces this function with one that
// starts the test binary.
var childCommand = func() ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return []string{exe, "gocall"}, nil
}

// Key names one result of Check: a record, and the module that holds the
// vulnerable code. One record can name several modules, and the module in
// moduleDir can depend on more than one of them, so the record ID alone
// does not say which dependency the answer is about.
type Key struct {
	ID     string
	Module string
}

// Errors of Check that the engine treats apart from a failed analysis.
var (
	// ErrChildUnavailable means the child process could not start, or it
	// was not a binary with the gocall subcommand (it exited with the usage
	// code 64). It says nothing about the module.
	ErrChildUnavailable = errors.New("gocall: the child process is not available")
	// ErrTimeout means the analysis ran for the whole child time limit.
	ErrTimeout = errors.New("gocall: the analysis took too long")
	// ErrMemoryLimit means the child passed its hard memory limit and
	// stopped itself.
	ErrMemoryLimit = errors.New("gocall: the analysis passed its memory limit")
	// ErrModulesNotDownloaded means the go command could not load the
	// module because a dependency is not in the module cache (the check
	// never downloads). The person can run `go mod download` in the folder.
	ErrModulesNotDownloaded = errors.New("gocall: the modules are not downloaded")
)

// The two modes of the child: `imports` lists the import paths of the
// package graph of the module with `go list -deps` and is cheap; `symbol`
// runs the govulncheck call analysis, which needs far more memory (724 to
// 1,134 MB in a live run).
const (
	scanImports = "imports"
	scanSymbol  = "symbol"
)

// Check reports, for each Go record in recs, whether the module in moduleDir
// calls one of the record's vulnerable symbols. It runs the import check
// (the package graph from `go list -deps`) first: a record none of whose
// vulnerable import paths is in the graph is "not called", and only the
// others go to the call analysis. A child above its hard memory
// limit gives ErrMemoryLimit. The result maps a record and
// the vulnerable module to true when govulncheck finds a call path to a
// vulnerable symbol, and to false when none of the record's vulnerable
// import paths is in the package graph, or when govulncheck saw the module
// at a vulnerable version but found no call. A record that govulncheck did
// not report at all, or that has a Go entry with no import paths, has no entry:
// that is missing data, and missing data never lowers urgency (engine design
// 5.3). Check writes its database in a new folder under tmpDir and removes it
// at the end. Any failure returns an error and no result:
// ErrChildUnavailable, ErrTimeout, the context's error when ctx ends, or
// another error when the module cannot be loaded or analysed. Check never
// changes the files of the module and never lets the go command reach the
// network (childEnviron). goDir is the folder of the go command that the
// caller found; the engine always passes it, from PATH or from an install
// place (ruling R45). The child puts it first in its PATH so that the
// analysis runs that go command; an empty goDir leaves the PATH as it is.
func Check(ctx context.Context, moduleDir string, recs []feed.Record, tmpDir, goDir string) (map[Key]bool, error) {
	absModule, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	dbDir, err := os.MkdirTemp(tmpDir, "gocall-db-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dbDir)

	ids, err := writeDB(dbDir, recs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return map[Key]bool{}, nil
	}

	// The import check first: a record whose vulnerable packages are all
	// outside the package graph is not called, and that costs a fraction of
	// the memory of the call analysis. The graph comes from `go list`, not
	// from govulncheck's package findings: govulncheck reports a record only
	// when its own version compare says the module is affected, and a
	// disagreement with Flare's compare must never lower a finding
	// (convention doubt-means-not-sure). Only a record with a path in the
	// graph goes to the symbol scan.
	out, err := runChild(ctx, absModule, dbDir, goDir, scanImports)
	if err != nil {
		return nil, err
	}
	graph := map[string]bool{}
	for _, line := range strings.Fields(string(out)) {
		graph[line] = true
	}
	result := map[Key]bool{}
	var symRecs []feed.Record
	for _, r := range recs {
		if !ids[r.ID] {
			continue
		}
		inGraph := false
		// absent holds the modules of the record with no vulnerable path in
		// the graph; a module with one entry in the graph is not in it.
		absent := map[string]bool{}
		for _, a := range r.Affected {
			if a.Ecosystem != "Go" {
				continue
			}
			here := slices.ContainsFunc(a.Imports, func(im feed.GoImport) bool { return graph[im.Path] })
			inGraph = inGraph || here
			if prev, seen := absent[a.Package]; !seen || prev {
				absent[a.Package] = !here
			}
		}
		if inGraph {
			symRecs = append(symRecs, r)
			continue
		}
		for m := range absent {
			result[Key{ID: r.ID, Module: m}] = false
		}
	}
	if len(symRecs) == 0 {
		return result, nil
	}

	symDir, err := os.MkdirTemp(tmpDir, "gocall-db-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(symDir)
	symIDs, err := writeDB(symDir, symRecs)
	if err != nil {
		return nil, err
	}
	out, err = runChild(ctx, absModule, symDir, goDir, scanSymbol)
	if err != nil {
		return nil, err
	}
	calls, err := parseFindings(out, symIDs)
	if err != nil {
		return nil, err
	}
	maps.Copy(result, calls)
	return result, nil
}

// Main is the body of the hidden `gocall` subcommand of every binary that
// runs engine.Run (flare-engine and flare-harness): Check starts the running
// binary as its child. args are the module folder, the database folder and
// the mode (imports or symbol). It returns the exit code: 0, 1 when the
// analysis failed, exitMemory when it passed the hard memory limit, or 64 for
// wrong arguments, which runChild reads as "not a gocall child".
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) != 3 || (args[2] != scanImports && args[2] != scanSymbol) {
		fmt.Fprintln(stderr, "usage: gocall <module folder> <database folder> imports|symbol")
		return exitUsage
	}
	if err := Child(context.Background(), args[0], args[1], args[2], stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "gocall: %v\n", err)
		return 1
	}
	return 0
}

// exitUsage is the exit code of a binary that was given a subcommand or
// arguments it does not know, in flare-engine, flare-harness and Main.
const exitUsage = 64

// Child runs the govulncheck source analysis of the module in moduleDir
// against the OSV files in dbDir and writes its JSON stream to stdout. It is
// the body of the hidden `flare-engine gocall` subcommand. It runs in the
// child process only, because the analysis can use far more memory than the
// rest of the engine. scanMode is imports or symbol. A watchdog stops the
// process with exitMemory when its memory passes the hard limit that Check
// put in the environment: the scan runs in this process, so the runtime
// metrics see its memory.
func Child(ctx context.Context, moduleDir, dbDir, scanMode string, stdout, stderr io.Writer) error {
	if hard, err := strconv.ParseUint(os.Getenv(memHardEnv), 10, 64); err == nil && hard > 0 {
		wctx, stopWatch := context.WithCancel(ctx)
		defer stopWatch()
		go watchMemory(wctx, hard, memWatchEvery, readMemory, func() {
			fmt.Fprintln(stderr, "gocall: memory limit")
			os.Exit(exitMemory)
		})
	}
	if scanMode == scanImports {
		// Import paths only, offline: the child's environment has GOPROXY=off
		// and the readonly or vendor flags. A module that cannot be loaded
		// fails here, as any other failure.
		cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-f", "{{.ImportPath}}", "./...")
		cmd.Dir = moduleDir
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.Stdin = strings.NewReader("")
		return cmd.Run()
	}
	cmd := scan.Command(ctx, "-C", moduleDir, "-db", "file://"+filepath.ToSlash(dbDir),
		"-format", "json", "-mode", "source", "-scan", scanMode, "./...")
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// The scan never reads stdin in source mode; an empty reader keeps it
	// from holding the engine's stdin.
	cmd.Stdin = strings.NewReader("")
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Wait()
}

// readMemory returns the memory that the Go runtime of this process holds:
// all that it mapped, less the heap memory it gave back to the OS. The total
// alone counts released memory, which is no longer in use on the Mac, so a
// child whose heap shrank after a peak could be stopped for memory it had
// already returned (ruling R57). A metric that this runtime does not have
// counts as 0, so the watchdog never stops the child on a number it cannot
// read.
func readMemory() uint64 {
	sample := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
	}
	metrics.Read(sample)
	var v [2]uint64
	for i, s := range sample {
		if s.Value.Kind() == metrics.KindUint64 {
			v[i] = s.Value.Uint64()
		}
	}
	if v[1] > v[0] {
		return 0
	}
	return v[0] - v[1]
}

// watchMemory reads the memory every interval and calls stop once, then
// returns, when read gives more than limit. It also returns when ctx ends.
func watchMemory(ctx context.Context, limit uint64, every time.Duration, read func() uint64, stop func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if read() > limit {
				stop()
				return
			}
		}
	}
}

// runChild starts the child process in scanMode and returns its standard
// output.
func runChild(ctx context.Context, moduleDir, dbDir, goDir, scanMode string) ([]byte, error) {
	argv, err := childCommand()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrChildUnavailable, err)
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, childTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], append(argv[1:], moduleDir, dbDir, scanMode)...)
	cmd.Env = childEnviron(moduleDir, goDir)
	// The child runs `go list`, which starts more processes. A new process
	// group lets the timeout kill all of them; a kill of the child alone
	// would leave `go list` running.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = childWaitDelay
	stdout := &limitedBuffer{max: maxOutput}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrChildUnavailable, err)
	}
	err = cmd.Wait()
	// A failed child can end while processes it started still run: the
	// watchdog exits with exitMemory in the middle of `go list`, and
	// cmd.Cancel kills the group only on a timeout. They are all in the
	// child's group, so a kill of the group leaves none behind. A child that
	// succeeded has waited for its own processes, so it needs no kill.
	if err != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	var exit *exec.ExitError
	switch {
	case stdout.over:
		return nil, errOutputTooLarge
	case err == nil:
		return stdout.buf.Bytes(), nil
	case parent.Err() != nil:
		// The caller ended the check (a cancelled scan, or the end of its
		// time budget): that says nothing about the module.
		return nil, fmt.Errorf("gocall: %w", parent.Err())
	case ctx.Err() != nil:
		return nil, ErrTimeout
	case errors.As(err, &exit) && exit.ExitCode() == exitMemory:
		return nil, ErrMemoryLimit
	case errors.As(err, &exit) && exit.ExitCode() == exitUsage:
		return nil, fmt.Errorf("%w: %s", ErrChildUnavailable, lastLine(stderr.String()))
	case modulesNotDownloaded(stderr.String()):
		return nil, fmt.Errorf("%w: %s", ErrModulesNotDownloaded, lastLine(stderr.String()))
	default:
		return nil, fmt.Errorf("gocall: %w: %s", err, lastLine(stderr.String()))
	}
}

// modulesNotDownloaded says whether the child's standard error shows a
// dependency that is not on the Mac. The text is the whole of it, not the last
// line, because the child ends with its own "exit status" line.
func modulesNotDownloaded(stderr string) bool {
	return strings.Contains(stderr, "module lookup disabled by GOPROXY=off") ||
		strings.Contains(stderr, "missing go.sum entry")
}

// childEnviron returns the environment of the child process: the user's
// environment without the go settings in userGoEnv, plus fixed values.
//
// The engine never changes the user's files (main design non-goal) and
// sends requests only to the feed URL (convention
// inventory-stays-on-the-mac). So the go command that the analysis runs
// must not update go.mod or go.sum, download a module (which sends the
// dependency names to a proxy), ask the checksum database, or download a
// toolchain. GOFLAGS is set, not only removed, because without it a GOFLAGS
// from `go env -w` would apply. A module with a vendor folder needs
// -mod=vendor; any other module gets -mod=readonly. A module whose
// dependencies are not on the Mac, or whose go.mod is not tidy, then fails
// to load, and Check returns an error and no data.
//
// GOMAXPROCS is at most the engine's own and at most half the CPUs, the
// limits of a background scan and of a user scan (main design 11.1), so
// the child never takes more of the Mac than the scan that started it.
//
// A goDir that is not empty goes first in PATH: the analysis runs `go list`
// by name, and the engine may have found go outside a minimal PATH (ruling
// R45).
func childEnviron(moduleDir, goDir string) []string {
	mod := "-mod=readonly"
	if _, err := os.Stat(filepath.Join(moduleDir, "vendor", "modules.txt")); err == nil {
		mod = "-mod=vendor"
	}
	var env []string
	path := ""
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "PATH":
			path = value
		case !slices.Contains(userGoEnv, name):
			env = append(env, kv)
		}
	}
	if goDir != "" {
		path = goDir + string(os.PathListSeparator) + path
		path = strings.TrimSuffix(path, string(os.PathListSeparator))
	}
	env = append(env, "PATH="+path)
	return append(env,
		"GOFLAGS="+mod,
		"GOPROXY=off",
		"GOSUMDB=off",
		"GOWORK=off",
		"GOTOOLCHAIN=local",
		"GOMEMLIMIT="+childMemSoft,
		memHardEnv+"="+strconv.Itoa(childMemHard),
		"GOMAXPROCS="+strconv.Itoa(min(runtime.GOMAXPROCS(0), max(1, runtime.NumCPU()/2))),
	)
}

// limitedBuffer keeps at most max bytes. A write past the limit fails, which
// stops the copy of the child's output and closes the pipe, so the child
// stops too.
type limitedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

// Write keeps p, or fails with errOutputTooLarge when p would pass the
// limit.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.over = true
		return 0, errOutputTooLarge
	}
	return b.buf.Write(p)
}

// lastLine returns the last non-empty line of the child's error output,
// which is where govulncheck and the go command put the reason they stopped.
func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// osvEntry is the part of an OSV record that govulncheck reads.
type osvEntry struct {
	ID       string        `json:"id"`
	Modified time.Time     `json:"modified"`
	Aliases  []string      `json:"aliases,omitempty"`
	Details  string        `json:"details"`
	Affected []osvAffected `json:"affected"`
}

type osvAffected struct {
	Package           osvPackage     `json:"package"`
	Ranges            []osvRange     `json:"ranges,omitempty"`
	EcosystemSpecific osvEcoSpecific `json:"ecosystem_specific"`
}

type osvPackage struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
}

type osvRange struct {
	Type   string     `json:"type"`
	Events []osvEvent `json:"events"`
}

type osvEvent struct {
	Introduced string `json:"introduced,omitempty"`
	Fixed      string `json:"fixed,omitempty"`
}

type osvEcoSpecific struct {
	Imports []osvImport `json:"imports,omitempty"`
}

type osvImport struct {
	Path    string   `json:"path"`
	Symbols []string `json:"symbols,omitempty"`
}

// writeDB writes each Go record of recs as <ID>.json in dir, the flat folder
// layout that govulncheck accepts for a file:// database. It returns the IDs
// it wrote.
//
// A record is written only when each of its Go entries names import paths.
// For an entry without them, govulncheck counts every function of the module
// as vulnerable, so its answer says whether the code calls the module at
// all, not the vulnerable function. A record written without that entry
// could give "not called" while the code calls the function that entry
// covers, so the whole record is skipped and gets no entry (convention
// doubt-means-not-sure).
//
// Only SEMVER ranges are written, with introduced and fixed events, because
// those are all that govulncheck reads. A last_affected event is dropped,
// which makes the range open-ended; that can only turn a "not called" into
// "called" or into no entry, never lower urgency. Versions lose a leading
// "v", as OSV writes Go versions.
func writeDB(dir string, recs []feed.Record) (map[string]bool, error) {
	ids := map[string]bool{}
	for _, r := range recs {
		// The ID becomes a file name, so a record whose ID is not a plain
		// name is skipped rather than written outside dir.
		if r.ID == "" || r.ID != filepath.Base(r.ID) || strings.HasPrefix(r.ID, ".") {
			continue
		}
		if slices.ContainsFunc(r.Affected, func(a feed.Affected) bool {
			return a.Ecosystem == "Go" && len(a.Imports) == 0
		}) {
			continue
		}
		e := osvEntry{ID: r.ID, Modified: r.Modified, Aliases: r.Aliases}
		for _, a := range r.Affected {
			if a.Ecosystem != "Go" {
				continue
			}
			oa := osvAffected{Package: osvPackage{Ecosystem: "Go", Name: a.Package}}
			for _, rg := range a.Ranges {
				if rg.Type != "SEMVER" {
					continue
				}
				or := osvRange{Type: "SEMVER"}
				for _, ev := range rg.Events {
					switch {
					case ev.Introduced != "":
						or.Events = append(or.Events, osvEvent{Introduced: strings.TrimPrefix(ev.Introduced, "v")})
					case ev.Fixed != "":
						or.Events = append(or.Events, osvEvent{Fixed: strings.TrimPrefix(ev.Fixed, "v")})
					}
				}
				oa.Ranges = append(oa.Ranges, or)
			}
			for _, im := range a.Imports {
				oa.EcosystemSpecific.Imports = append(oa.EcosystemSpecific.Imports,
					osvImport{Path: im.Path, Symbols: im.Symbols})
			}
			e.Affected = append(e.Affected, oa)
		}
		if len(e.Affected) == 0 {
			continue
		}
		b, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, r.ID+".json"), b, 0o600); err != nil {
			return nil, err
		}
		ids[r.ID] = true
	}
	return ids, nil
}

// message is the part of a govulncheck JSON stream message that Check reads.
// govulncheck emits a finding per level: a module-level finding has a frame
// with only a module, a package-level one adds the package, and only a
// symbol-level finding has frames with a function.
type message struct {
	Config *struct {
		ProtocolVersion string `json:"protocol_version"`
	} `json:"config"`
	Finding *struct {
		OSV   string `json:"osv"`
		Trace []struct {
			Module   string `json:"module"`
			Function string `json:"function"`
		} `json:"trace"`
	} `json:"finding"`
}

// errNoConfig means the child's output was not a govulncheck stream.
var errNoConfig = errors.New("gocall: the output has no govulncheck config message")

// parseFindings reads the JSON stream and gives the result of Check for the
// IDs in ids. The module of a result is that of the first frame of the
// trace: the vulnerable symbol, package or module. A record and module with
// a function frame is called. One with only module or package findings is
// not called: govulncheck matched the module version, loaded the code and
// found no call path. Others get no entry.
func parseFindings(out []byte, ids map[string]bool) (map[Key]bool, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	sawConfig := false
	result := map[Key]bool{}
	for {
		var m message
		err := dec.Decode(&m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("gocall: read the govulncheck output: %w", err)
		}
		if m.Config != nil {
			sawConfig = true
		}
		f := m.Finding
		if f == nil || !ids[f.OSV] || len(f.Trace) == 0 || f.Trace[0].Module == "" {
			continue
		}
		k := Key{ID: f.OSV, Module: f.Trace[0].Module}
		if _, seen := result[k]; !seen {
			result[k] = false
		}
		for _, fr := range f.Trace {
			if fr.Function != "" {
				result[k] = true
				break
			}
		}
	}
	if !sawConfig {
		return nil, errNoConfig
	}
	return result, nil
}
