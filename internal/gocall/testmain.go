package gocall

import (
	"fmt"
	"os"
)

// testChildEnv marks a run of a test binary as the child process of Check.
const testChildEnv = "FLARE_GOCALL_TEST_CHILD"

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
		return Main(os.Args[1:], os.Stdout, os.Stderr)
	}
	childCommand = func() ([]string, error) { return []string{os.Args[0]}, nil }
	if err := os.Setenv(testChildEnv, "1"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}
