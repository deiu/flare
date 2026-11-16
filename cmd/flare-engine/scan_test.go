package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/testfeed"
)

// savedWholeScan stores the folders and the output of a whole recording scan
// of a fake Mac in a new data folder. The command cannot fake Docker, the
// processes or the ports, so the scan runs in this process with fakes.
func savedWholeScan(t *testing.T, feedDir, home, root, repo string) string {
	t.Helper()
	data := t.TempDir()
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSettings(edb.Settings{Folders: []string{repo}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	o := engine.DefaultOptions()
	o.DataDir, o.FeedURL, o.PubKeyPath = data, feedDir, testfeed.PubKeyPath()
	o.Home, o.Root, o.Workers = home, root, 1
	o.Procs, o.Ports = noProcs{}, noPorts{}
	o.Docker = func(context.Context, string) (docker.API, error) { return nil, docker.ErrNotRunning }
	o.LocalGos = func() []engine.LocalGo { return nil }
	if _, _, err := engine.Run(context.Background(), o); err != nil {
		t.Fatalf("whole scan: %v", err)
	}
	return data
}

// addSavedError adds an error line to the saved output, as a whole scan in
// which one input could not be read leaves it.
func addSavedError(t *testing.T, data string) {
	t.Helper()
	db, err := edb.Open(filepath.Join(data, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	body, ok, err := db.LastOutput()
	if err != nil || !ok {
		t.Fatalf("saved output: %v, found %v", err, ok)
	}
	var out finding.Output
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	out.Errors = append(out.Errors, "code: one lock file could not be read")
	if body, err = json.Marshal(out); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveOutput(body, out.Generated); err != nil {
		t.Fatal(err)
	}
}

func TestScanMergeExitCodes(t *testing.T) {
	seq1 := t.TempDir()
	testfeed.Build(t, seq1, filepath.Join(testfeed.Root(), "seq1"))
	// The check syncs a newer feed than the whole scan did, so its own seq
	// differs from the seq of the merged output.
	seq2 := t.TempDir()
	newer := testfeed.Build(t, seq2, filepath.Join(testfeed.Root(), "seq1"), filepath.Join(testfeed.Root(), "seq2"))
	repo := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "code-malicious", "input", "code")
	home, root := t.TempDir(), t.TempDir()

	tests := []struct {
		name     string
		saved    bool
		savedErr bool // the saved scan has an error line of its own
		extra    []string
		want     int
	}{
		{"merge with two areas is 64", true, false, []string{"--areas", "code,docker", "--keep-state"}, exitUsage},
		{"merge with no notify and no keep state is 64", true, false, []string{"--areas", "code"}, exitUsage},
		{"merge with folders is 64", true, false, []string{"--areas", "code", "--keep-state", "--folders", repo}, exitUsage},
		{"merge with no saved scan is 6", false, false, []string{"--areas", "code", "--keep-state"}, exitNoScan},
		{"a merge prints the merged scan with its check block", true, false, []string{"--areas", "code", "--keep-state"}, exitOK},
		{"an error line of the saved scan does not fail a merge", true, true, []string{"--areas", "code", "--keep-state"}, exitOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			if tc.saved {
				data = savedWholeScan(t, seq1, home, root, repo)
			}
			if tc.savedErr {
				addSavedError(t, data)
			}
			args := append([]string{"scan", "--merge", "--feed", seq2, "--pubkey", testfeed.PubKeyPath(), "--data", data,
				"--home", home, "--root", root}, tc.extra...)
			var stdout bytes.Buffer
			if code := dispatch(args, &stdout, &bytes.Buffer{}); code != tc.want {
				t.Fatalf("exit code = %d, want %d", code, tc.want)
			}
			if tc.want != exitOK {
				return
			}
			var out finding.Output
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("stdout is not the output JSON: %v", err)
			}
			if out.Check == nil || out.Check.Area != engine.AreaCode || out.Check.FeedSeq != newer.Seq {
				t.Errorf("check = %+v, want area %s and feed seq %d", out.Check, engine.AreaCode, newer.Seq)
			}
			db, err := edb.Open(filepath.Join(data, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			body, ok, err := db.LastOutput()
			if err != nil || !ok {
				t.Fatalf("saved output: %v, found %v", err, ok)
			}
			var saved map[string]json.RawMessage
			if err := json.Unmarshal(body, &saved); err != nil {
				t.Fatal(err)
			}
			if _, ok := saved["check"]; ok {
				t.Errorf("the saved output has a check block: %s", saved["check"])
			}
		})
	}
}
