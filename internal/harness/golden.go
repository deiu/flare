// Package harness checks the engine against inputs whose findings are known.
// This file runs the golden layer 1 cases (engine design 4.1): small inputs in
// Git, each aimed at one rule, scanned against the frozen test feed.
package harness

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/testfeed"
)

// goldenInputToken stands for the folder the case input was copied to. Keys
// and paths hold it in expected.json, so a case gives the same keys on every
// Mac and in every temp folder.
const goldenInputToken = "$INPUT"

// goldenDotGit is the name a case uses for a .git folder: Git cannot commit a
// folder named .git, and the finding key depends on where a repository starts.
const goldenDotGit = "dot-git"

// goldenNow is the scan time of every case, so that no result depends on the
// clock.
var goldenNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// goldenErrors names the errors that expected.json may give in "error".
var goldenErrors = map[string]error{
	"feed_refused": engine.ErrFeedRefused,
}

// goldenCase is case.json. Unknown fields fail the case, so a typo cannot
// turn off part of it without a word.
type goldenCase struct {
	// Areas are the scan areas, as in engine.Options.
	Areas []string `json:"areas"`
	// Feed lists the seq folders of the frozen feed to build, in order.
	Feed []string `json:"feed"`
	// FeedTamper breaks the built feed. "signature" changes one byte of the
	// manifest signature.
	FeedTamper string `json:"feed_tamper"`
	// FakeProcesses is the process list that the Mac app scan sees. The case
	// never reads the processes of the real Mac. ExecPath may hold $INPUT.
	FakeProcesses []goldenProcess `json:"fake_processes"`
	// FakeListeners are the listening sockets that the exposure step sees, and
	// FakeExecPaths gives the executable path of each process id (as a
	// string key), with $INPUT allowed. The case never runs lsof on the real
	// Mac.
	FakeListeners []goldenListener  `json:"fake_listeners"`
	FakeExecPaths map[string]string `json:"fake_exec_paths"`
	// PreviousInput names a folder beside input/ that is scanned first, at the
	// same path, before input/ replaces it: the stored result of the first
	// scan is what the second one compares against (a stored app version).
	PreviousInput string `json:"previous_input"`
	// Marks are stored in the engine database before the scan, as the owner
	// or the harness would have stored them.
	Marks []goldenMark `json:"marks"`
	// FakeDocker is the Docker that the docker area sees. Left out, Docker
	// is not running. The case never reads the Docker of the real Mac.
	FakeDocker *goldenDocker `json:"fake_docker"`
	// NeedsGo marks a case that runs the Go call check, which needs the go
	// command. Without go on PATH the case is skipped, not failed: the
	// engine then has no call data, and the tiers would differ for a reason
	// that is not a defect.
	NeedsGo bool `json:"needs_go"`
}

// goldenDocker is a fake Docker: its images, each with its file system in a
// folder of the case input, and its running containers.
type goldenDocker struct {
	Images     []goldenImage     `json:"images"`
	Containers []goldenContainer `json:"containers"`
}

// goldenImage is one image. FS is the folder, relative to the case input,
// that holds the final file system of the image.
type goldenImage struct {
	ID     string   `json:"id"`
	Digest string   `json:"digest"`
	Tags   []string `json:"tags"`
	Size   int64    `json:"size"`
	FS     string   `json:"fs"`
	// Digests are whole RepoDigests entries (name@sha256:...); Source is the
	// image source label.
	Digests []string `json:"digests"`
	Source  string   `json:"source"`
}

// goldenContainer is one container and the ports it publishes. State is
// "running" when empty, so a case that names no state keeps its meaning.
type goldenContainer struct {
	ImageID    string `json:"image_id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Ports      []struct {
		IP         string `json:"ip"`
		PublicPort int    `json:"public_port"`
	} `json:"ports"`
}

// goldenDockerAPI serves a goldenDocker to the image scan.
type goldenDockerAPI struct {
	d     goldenDocker
	input string
}

func (g goldenDockerAPI) Images(context.Context) ([]docker.Image, error) {
	out := make([]docker.Image, 0, len(g.d.Images))
	for _, im := range g.d.Images {
		out = append(out, docker.Image{ID: im.ID, Digest: im.Digest, Digests: im.Digests, Tags: im.Tags, Size: im.Size, Source: im.Source})
	}
	return out, nil
}

func (g goldenDockerAPI) Containers(context.Context) ([]docker.Container, error) {
	out := make([]docker.Container, 0, len(g.d.Containers))
	for _, c := range g.d.Containers {
		ct := docker.Container{ImageID: c.ImageID, Name: c.Name, State: c.State, Project: c.Project, WorkingDir: c.WorkingDir}
		if ct.State == "" {
			ct.State = "running"
		}
		for _, p := range c.Ports {
			ct.Ports = append(ct.Ports, docker.Port{IP: p.IP, PublicPort: p.PublicPort})
		}
		out = append(out, ct)
	}
	return out, nil
}

func (g goldenDockerAPI) ImageFS(_ context.Context, id string) (scalibrfs.FS, func(), error) {
	for _, im := range g.d.Images {
		if im.ID == id {
			return scalibrfs.DirFS(filepath.Join(g.input, im.FS)), func() {}, nil
		}
	}
	return nil, nil, fmt.Errorf("fake docker has no image %s", id)
}

// goldenDockerConnect is engine.Options.Docker for a case.
func goldenDockerConnect(d *goldenDocker, input string) func(context.Context, string) (docker.API, error) {
	return func(context.Context, string) (docker.API, error) {
		if d == nil {
			return nil, docker.ErrNotRunning
		}
		return goldenDockerAPI{d: *d, input: input}, nil
	}
}

// goldenMark is one stored mark or review (edb.MarkRecord). Its value may
// hold $INPUT, and its date is the scan time.
type goldenMark struct {
	Scope   string          `json:"scope"`
	Value   string          `json:"value"`
	Who     string          `json:"who"`
	Verdict string          `json:"verdict"`
	Reason  string          `json:"reason"`
	Tier    string          `json:"tier"`
	Facts   json.RawMessage `json:"facts"`
}

// goldenListener is one fake listening socket.
type goldenListener struct {
	PID  int    `json:"pid"`
	Addr string `json:"addr"`
	Port int    `json:"port"`
}

// goldenPorts is the fixed listener list of a case.
type goldenPorts []ports.Listener

func (g goldenPorts) Listening(context.Context) ([]ports.Listener, error) { return g, nil }

// goldenProcess is one fake running process. Start is an RFC 3339 time; a
// time long ago is before every file in the copied input, which are new.
type goldenProcess struct {
	ExecPath string `json:"exec_path"`
	Start    string `json:"start"`
}

// goldenProcs is the fixed process list of a case.
type goldenProcs []macapps.Process

func (g goldenProcs) Running() ([]macapps.Process, error) { return g, nil }

// goldenExpected is expected.json. A list that is left out must be empty in
// the output: an entry that no one expected is a change too.
type goldenExpected struct {
	Findings []goldenFinding `json:"findings"`
	// Marked are the findings that a mark took out of the list.
	Marked     []goldenFinding        `json:"marked"`
	NotChecked []inventory.NotChecked `json:"not_checked"`
	// Error names the error that engine.Run must return (a key of
	// goldenErrors). Empty means no error and no lines in Output.Errors.
	Error string `json:"error"`
	// Stale is Output.Stale: each shard that could not be brought up to
	// date, with the reason. Left out, the output must have none, so that a
	// shard that turns stale in a case (and with it the coverage of stored
	// findings) shows.
	Stale map[string]string `json:"stale"`
	// Missing is Output.Missing: the needed shards that the feed does not
	// list (ruling R46). Left out, the output must have none.
	Missing []string `json:"missing"`
}

// goldenFinding is the part of a finding that a case pins: what decides
// whether Flare notifies, and what it tells the person to do.
type goldenFinding struct {
	Key        string    `json:"key"`
	Confidence string    `json:"confidence"`
	Tier       string    `json:"tier"`
	ActionType string    `json:"action_type"`
	Fix        match.Fix `json:"fix"`
	// ExposedReason is checked only when expected.json gives it, because most
	// cases do not care why a finding is exposed.
	ExposedReason string `json:"exposed_reason,omitempty"`
}

// RunGolden runs one golden case folder: it builds the frozen feed, copies
// the case input to a temp folder, runs engine.Run on it and compares the
// result with expected.json. A finding that is new, missing, or has another
// confidence, tier, action type or fix fails the test with a diff, and so
// does a marked finding.
func RunGolden(t *testing.T, caseDir string) {
	t.Helper()
	var c goldenCase
	goldenReadJSON(t, filepath.Join(caseDir, "case.json"), &c)
	if c.NeedsGo {
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip("the case runs the Go call check, and the go command is not on PATH")
		}
	}
	var want goldenExpected
	goldenReadJSON(t, filepath.Join(caseDir, "expected.json"), &want)
	if len(c.Areas) == 0 || len(c.Feed) == 0 {
		t.Fatalf("%s: case.json must name the areas and the feed folders", caseDir)
	}

	feedDir := t.TempDir()
	testfeed.Build(t, feedDir, c.Feed...)
	goldenTamper(t, feedDir, c.FeedTamper)

	first := "input"
	if c.PreviousInput != "" {
		first = c.PreviousInput
	}
	input := goldenCopyInput(t, filepath.Join(caseDir, first))
	procs := goldenProcs{}
	for _, p := range c.FakeProcesses {
		start, err := time.Parse(time.RFC3339, p.Start)
		if err != nil {
			t.Fatalf("%s: fake process start: %v", caseDir, err)
		}
		procs = append(procs, macapps.Process{PID: len(procs) + 1, ExecPath: strings.ReplaceAll(p.ExecPath, goldenInputToken, input), Start: start})
	}
	listeners := goldenPorts{}
	for _, l := range c.FakeListeners {
		listeners = append(listeners, ports.Listener{PID: l.PID, Addr: l.Addr, Port: l.Port})
	}
	o := engine.Options{
		DataDir:       t.TempDir(),
		FeedURL:       feedDir,
		PubKeyPath:    testfeed.PubKeyPath(),
		Areas:         c.Areas,
		Workers:       1,
		Home:          filepath.Join(input, "home"),
		Root:          filepath.Join(input, "root"),
		Now:           func() time.Time { return goldenNow },
		NoNotifyState: true,
		// The scan never reads the processes of the real Mac. The first scan
		// of a two step case sees no process, so nothing is pending yet.
		Procs: goldenProcs{},
		Ports: listeners,
		ExecPath: func(pid int) (string, error) {
			p, ok := c.FakeExecPaths[strconv.Itoa(pid)]
			if !ok {
				return "", fmt.Errorf("no fake exec path for process %d", pid)
			}
			return strings.ReplaceAll(p, goldenInputToken, input), nil
		},
		Docker: goldenDockerConnect(c.FakeDocker, input),
		// No local Go, so a case never depends on the Gos of the Mac.
		LocalGos: func() []engine.LocalGo { return nil },
	}
	if _, err := os.Stat(filepath.Join(input, "code")); err == nil {
		o.Folders = []string{filepath.Join(input, "code")}
	}
	goldenStoreMarks(t, o.DataDir, c.Marks, input)

	if c.PreviousInput != "" {
		if _, _, err := engine.Run(context.Background(), o); err != nil {
			t.Fatalf("first scan of %s: %v", c.PreviousInput, err)
		}
		// The second scan reads the same path with the new files.
		if err := os.RemoveAll(input); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(input, os.DirFS(filepath.Join(caseDir, "input"))); err != nil {
			t.Fatal(err)
		}
	}
	o.Procs = procs
	out, _, err := engine.Run(context.Background(), o)
	if want.Error != "" {
		target, ok := goldenErrors[want.Error]
		if !ok {
			t.Fatalf("expected.json names an unknown error %q", want.Error)
		}
		if !errors.Is(err, target) {
			t.Fatalf("engine.Run error = %v, want %s", err, want.Error)
		}
	} else if err != nil {
		t.Fatalf("engine.Run: %v", err)
	}
	if want.Error == "" && len(out.Errors) > 0 {
		t.Errorf("output errors = %q, want none", out.Errors)
	}

	got := goldenFindingsOf(out.Findings, input)
	if diff := goldenDiff(want.Findings, got); diff != "" {
		t.Errorf("findings differ from %s:\n%s", filepath.Join(caseDir, "expected.json"), diff)
	}
	gotMarked := goldenFindingsOf(out.Marked, input)
	if diff := goldenDiff(want.Marked, gotMarked); diff != "" {
		t.Errorf("marked findings differ from %s:\n%s", filepath.Join(caseDir, "expected.json"), diff)
	}
	gotNC := goldenNotCheckedOf(out.NotChecked, input)
	if diff := goldenNotCheckedDiff(want.NotChecked, gotNC); diff != "" {
		t.Errorf("not checked list differs:\n%s", diff)
	}
	if want.Error == "" && !maps.Equal(want.Stale, out.Stale) {
		t.Errorf("stale shards = %v, want %v", out.Stale, want.Stale)
	}
	if want.Error == "" && !slices.Equal(want.Missing, out.Missing) && len(want.Missing)+len(out.Missing) > 0 {
		t.Errorf("missing shards = %v, want %v", out.Missing, want.Missing)
	}
}

// goldenReadJSON decodes a case file and fails on fields it does not know.
func goldenReadJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// goldenStoreMarks stores the marks of a case in the engine database of
// dataDir, with $INPUT replaced by the input folder.
func goldenStoreMarks(t *testing.T, dataDir string, marks []goldenMark, input string) {
	t.Helper()
	if len(marks) == 0 {
		return
	}
	db, err := edb.Open(filepath.Join(dataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, m := range marks {
		err := db.AddMark(edb.MarkRecord{
			Scope: m.Scope, Value: strings.ReplaceAll(m.Value, goldenInputToken, input), Who: m.Who,
			Verdict: m.Verdict, Reason: m.Reason, Date: goldenNow, Tier: m.Tier, Facts: m.Facts,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// goldenTamper breaks the built feed the way the case asks.
func goldenTamper(t *testing.T, feedDir, how string) {
	t.Helper()
	switch how {
	case "":
		return
	case "signature":
		path := filepath.Join(feedDir, "manifest.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var env map[string]string
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		sig, err := base64.StdEncoding.DecodeString(env["sig"])
		if err != nil || len(sig) == 0 {
			t.Fatalf("manifest signature cannot be read: %v", err)
		}
		sig[0] ^= 0xff
		env["sig"] = base64.StdEncoding.EncodeToString(sig)
		if raw, err = json.Marshal(env); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("case.json names an unknown feed_tamper %q", how)
	}
}

// goldenCopyInput copies the case input to a temp folder, renames each
// dot-git folder to .git and returns the copy. The path has its symbolic
// links resolved, because the scanners resolve them too (the macOS temp
// folder is under a link), and the $INPUT replacement must see the same text.
func goldenCopyInput(t *testing.T, src string) string {
	t.Helper()
	dst, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dst = filepath.Join(dst, "input")
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatalf("copy the case input: %v", err)
	}
	var gits []string
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == goldenDotGit {
			gits = append(gits, path)
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gits {
		if err := os.Rename(g, filepath.Join(filepath.Dir(g), ".git")); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

// goldenFindingsOf keeps the pinned fields of each finding, with the input
// folder replaced by $INPUT.
func goldenFindingsOf(findings []finding.Finding, input string) []goldenFinding {
	out := make([]goldenFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, goldenFinding{
			Key:           strings.ReplaceAll(f.Key, input, goldenInputToken),
			Confidence:    f.Confidence,
			Tier:          f.Tier,
			ActionType:    f.Action.Type,
			Fix:           f.Fix,
			ExposedReason: f.ExposedReason,
		})
	}
	return out
}

// goldenNotCheckedOf replaces the input folder by $INPUT in each location.
func goldenNotCheckedOf(ncs []inventory.NotChecked, input string) []inventory.NotChecked {
	out := make([]inventory.NotChecked, 0, len(ncs))
	for _, nc := range ncs {
		nc.Location = strings.ReplaceAll(nc.Location, input, goldenInputToken)
		out = append(out, nc)
	}
	return out
}

// goldenDiff returns one line for each missing finding, each new finding,
// each pinned field that differs and each key that a list holds twice,
// sorted. It is empty when the lists match. A repeated key fails, because a
// map by key would hide the second finding.
func goldenDiff(want, got []goldenFinding) string {
	var lines []string
	byKey := func(list string, fs []goldenFinding) map[string]goldenFinding {
		by := map[string]goldenFinding{}
		for _, f := range fs {
			if _, ok := by[f.Key]; ok {
				lines = append(lines, fmt.Sprintf("%s lists %s more than once", list, f.Key))
			}
			by[f.Key] = f
		}
		return by
	}
	wantBy := byKey("expected", want)
	gotBy := byKey("output", got)
	for key, w := range wantBy {
		g, ok := gotBy[key]
		if !ok {
			lines = append(lines, fmt.Sprintf("missing %s: expected %s", key, goldenString(w)))
			continue
		}
		for _, d := range []struct{ field, want, got string }{
			{"confidence", w.Confidence, g.Confidence},
			{"tier", w.Tier, g.Tier},
			{"action_type", w.ActionType, g.ActionType},
			{"fix", goldenFixString(w.Fix), goldenFixString(g.Fix)},
			{"exposed_reason", w.ExposedReason, g.ExposedReason},
		} {
			if d.field == "exposed_reason" && d.want == "" {
				continue
			}
			if d.want != d.got {
				lines = append(lines, fmt.Sprintf("%s: %s: expected %s, got %s", key, d.field, d.want, d.got))
			}
		}
	}
	for key, g := range gotBy {
		if _, ok := wantBy[key]; !ok {
			lines = append(lines, fmt.Sprintf("new %s: got %s", key, goldenString(g)))
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// goldenNotCheckedDiff returns the missing and the new not checked entries
// and each entry that a list holds twice, one per line.
func goldenNotCheckedDiff(want, got []inventory.NotChecked) string {
	var lines []string
	count := func(list string, ncs []inventory.NotChecked) map[inventory.NotChecked]bool {
		seen := map[inventory.NotChecked]bool{}
		for _, nc := range ncs {
			if seen[nc] {
				lines = append(lines, fmt.Sprintf("%s lists %+v more than once", list, nc))
			}
			seen[nc] = true
		}
		return seen
	}
	wantSet := count("expected", want)
	gotSet := count("output", got)
	for w := range wantSet {
		if !gotSet[w] {
			lines = append(lines, fmt.Sprintf("missing %+v", w))
		}
	}
	for g := range gotSet {
		if !wantSet[g] {
			lines = append(lines, fmt.Sprintf("new %+v", g))
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func goldenString(f goldenFinding) string {
	return fmt.Sprintf("confidence %s, tier %s, action_type %s, fix %s", f.Confidence, f.Tier, f.ActionType, goldenFixString(f.Fix))
}

func goldenFixString(f match.Fix) string {
	switch {
	case f.NoFix:
		return "no_fix"
	case f.Unknown:
		return "unknown"
	case f.OtherMajor:
		return f.Version + " (other major)"
	}
	return f.Version
}
