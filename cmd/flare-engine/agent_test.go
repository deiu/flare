package main

import (
	"bytes"
	"os"
	"testing"
)

// The Flare app reads `agent setup --format json` to show one agent at a
// time (R700), so the output is a contract between two programs. The same
// file is decoded by the app's tests (AgentModelTests.swift), so a change of
// either side fails one of them.
func TestAgentSetupGivesEachAgentApartAsJSON(t *testing.T) {
	old := enginePath
	enginePath = func() (string, error) { return "/Applications/Flare.app/Contents/MacOS/flare-engine", nil }
	t.Cleanup(func() { enginePath = old })
	want, err := os.ReadFile("../../app/Tests/FlareKitTests/Fixtures/agent-setup.json")
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := dispatch([]string{"agent", "setup", "--format", "json"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, want %d (%s)", code, exitOK, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), want) {
		t.Errorf("json output =\n%s\nwant the fixture\n%s", stdout.Bytes(), want)
	}

	// The text form stays for a terminal, and another format is a usage error.
	stdout.Reset()
	if code := dispatch([]string{"agent", "setup"}, &stdout, &stderr); code != exitOK || !bytes.Contains(stdout.Bytes(), []byte("Claude Code (run in a terminal)")) {
		t.Errorf("text form: exit code = %d, output %q", code, stdout.String())
	}
	stdout.Reset()
	if code := dispatch([]string{"agent", "setup", "--format", "yaml"}, &stdout, &stderr); code != exitUsage {
		t.Errorf("--format yaml: exit code = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 {
		t.Errorf("--format yaml printed %q, want nothing", stdout.String())
	}
}
