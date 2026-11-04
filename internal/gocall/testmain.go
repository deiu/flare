package gocall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// testChildEnv marks a run of a test binary as the child process of Check.
const testChildEnv = "FLARE_GOCALL_TEST_CHILD"

// The settings of the fake child. When fakeLogEnv is set, the test child does
// not run go or govulncheck: it appends one line, "<mode> <record IDs of the
// database>", to that file. In imports mode it prints the import paths in
// fakeImportedEnv (a comma list), one per line, as `go list -deps` does. In
// symbol mode it writes a call finding for each record of its database, or
// none when fakeSilentEnv is set. When
// fakeMemoryEnv names a mode, the child of that mode exits with exitMemory
// as a child above its hard memory limit does. Tests of other packages never
// set them.
const (
	fakeLogEnv      = "FLARE_GOCALL_TEST_FAKE_LOG"
	fakeImportedEnv = "FLARE_GOCALL_TEST_FAKE_IMPORTED"
	fakeMemoryEnv   = "FLARE_GOCALL_TEST_FAKE_MEMORY"
	fakeSilentEnv   = "FLARE_GOCALL_TEST_FAKE_SILENT"
)

// fakeChild is the child that the settings above describe. It returns the
// exit code.
func fakeChild(args []string, stdout, stderr *os.File) int {
	if len(args) != 3 {
		return exitUsage
	}
	dbDir, mode := args[1], args[2]
	files, _ := filepath.Glob(filepath.Join(dbDir, "*.json"))
	var ids []string
	for _, f := range files {
		ids = append(ids, strings.TrimSuffix(filepath.Base(f), ".json"))
	}
	log, err := os.OpenFile(os.Getenv(fakeLogEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(log, "%s %s\n", mode, strings.Join(ids, ","))
	log.Close()
	if os.Getenv(fakeMemoryEnv) == mode {
		fmt.Fprintln(stderr, "gocall: memory limit")
		return exitMemory
	}
	if mode == scanImports {
		for _, p := range strings.Split(os.Getenv(fakeImportedEnv), ",") {
			if p != "" {
				fmt.Fprintln(stdout, p)
			}
		}
		return 0
	}
	fmt.Fprintln(stdout, `{"config":{"protocol_version":"v1.0.0"}}`)
	if os.Getenv(fakeSilentEnv) == "" {
		for _, id := range ids {
			fmt.Fprintf(stdout, `{"finding":{"osv":%q,"trace":[{"module":"example.com/vulnlib","function":"F"}]}}`+"\n", id)
		}
	}
	return 0
}

// MainForTests is the body of TestMain in every package whose tests reach
// Check (gocall itself, and the engine and harness through engine.Run). In
// the engine, Check starts the engine binary with the hidden gocall
// subcommand. Under `go test` the running binary is a test binary with no
// such subcommand: started as the child, it would run the tests again, and
// each run would start another child. So MainForTests points Check at the
// test binary and marks the child with an environment variable; the test
// binary started as the child then runs Main, as `flare-engine gocall`
// does, and never the tests.
//
// It takes the Run method of *testing.M, so that this package does not
// import testing into the engine binary. Use it as
// `func TestMain(m *testing.M) { os.Exit(gocall.MainForTests(m)) }`.
func MainForTests(m interface{ Run() int }) int {
	if os.Getenv(testChildEnv) == "1" {
		if os.Getenv(fakeLogEnv) != "" {
			return fakeChild(os.Args[1:], os.Stdout, os.Stderr)
		}
		return Main(os.Args[1:], os.Stdout, os.Stderr)
	}
	childCommand = func() ([]string, error) { return []string{os.Args[0]}, nil }
	if err := os.Setenv(testChildEnv, "1"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}
