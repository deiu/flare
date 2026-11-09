package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/testfeed"
)

type noProcs struct{}

func (noProcs) Running() ([]macapps.Process, error) { return nil, nil }

// TestMacAppsOddPlistGivesNotSureAndNotChecked is the matcher half of the odd
// plist test (Review Focus 2): a mapped app whose
// version cannot be ordered is not sure with the reason version_not_comparable,
// and an app with no Info.plist neither crashes the scan nor vanishes.
func TestMacAppsOddPlistGivesNotSureAndNotChecked(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	o.Procs = noProcs{}
	apps := filepath.Join(o.Root, "Applications")
	if err := os.MkdirAll(filepath.Join(apps, "Empty.app", "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	contents := filepath.Join(apps, "Chrome.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>1.0 (beta)</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Findings) == 0 {
		t.Fatal("the mapped app must give findings")
	}
	for _, f := range out.Findings {
		if f.Confidence != match.NotSure || !slices.Contains(f.Reasons, match.ReasonVersionNotComparable) {
			t.Errorf("%s: confidence %s, reasons %v", f.Key, f.Confidence, f.Reasons)
		}
	}
	if len(out.NotChecked) != 1 || filepath.Base(out.NotChecked[0].Location) != "Empty.app" {
		t.Errorf("not checked = %+v", out.NotChecked)
	}
}

// TestAFeedWithoutTheAppsShardListsItMissing checks Review Focus 1: a feed
// with no apps shard (an older feed) lists the shard as missing, and the scan
// still gives the app findings with their update action, because the
// guidance changes no match (R508).
func TestAFeedWithoutTheAppsShardListsItMissing(t *testing.T) {
	o := codeOptions(t, feedWithout(t, "apps.jsonl"))
	o.Areas = []string{AreaMac}
	o.Procs = noProcs{}
	contents := filepath.Join(o.Root, "Applications", "Google Chrome.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>100.0.4896.60</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Missing, []string{"apps"}) {
		t.Errorf("missing = %v, want [apps]", out.Missing)
	}
	// With no shard the built-in defaults apply, and {name} is the app's own
	// name, as the title gives it (R504).
	want := []string{
		"Open Google Chrome.",
		"In the menu bar, choose Google Chrome, then Check for Updates. Some apps put it under Help or in Settings.",
		"If Google Chrome came from the App Store, open the App Store and choose Updates instead.",
	}
	updates := 0
	for _, f := range out.Findings {
		if f.Action.Type != finding.ActionUpdateApp {
			continue
		}
		updates++
		if !slices.Equal(f.Action.Steps, want) || f.Action.Command != "" || f.App != nil {
			t.Errorf("%s: steps %q, command %q, app %v; want the default steps only", f.Key, f.Action.Steps, f.Action.Command, f.App)
		}
	}
	if updates == 0 {
		t.Errorf("no Chrome finding has the update_app action: %v", keysOf(out.Findings))
	}
}

// TestAChromeThatHomebrewInstalledGetsItsStepsAndTheCaskCommand checks the
// wiring of app guidance in Run (spec 5.3 and 5.4): the steps come from the
// apps shard of the feed, and the cask folder that the Homebrew scan saw
// gives the one command, although Resolve drops the cask component of an app
// that is also in /Applications (R510).
func TestAChromeThatHomebrewInstalledGetsItsStepsAndTheCaskCommand(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	golden := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "mac-apps", "input", "root", "Applications", "Google Chrome.app", "Contents", "Info.plist")
	plist, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	contents := filepath.Join(o.Root, "Applications", "Google Chrome.app", "Contents")
	cask := filepath.Join(o.Root, "opt", "homebrew", "Caskroom", "google-chrome", "100.0.4896.60")
	for _, d := range []string{contents, cask} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), plist, 0o644); err != nil {
		t.Fatal(err)
	}

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Open Google Chrome.",
		"In Google Chrome, choose Help, then About Google Chrome, and click Relaunch.",
		"Or, because Homebrew installed Google Chrome, run the command below.",
	}
	chrome := 0
	for _, f := range out.Findings {
		if f.Component.Kind != inventory.KindApp {
			continue
		}
		chrome++
		if f.Action.Command != "brew upgrade --cask google-chrome" || !slices.Equal(f.Action.Steps, want) {
			t.Errorf("%s: command %q, steps %q", f.Key, f.Action.Command, f.Action.Steps)
		}
	}
	if chrome == 0 {
		t.Errorf("no Chrome finding: %v", keysOf(out.Findings))
	}
}

// TestAppGuidanceThatCannotBeReadKeepsTheScan checks that a stored apps entry
// that cannot be decoded never stops the scan: the app updates get the
// built-in default steps, and one error says why (R508, fix round 1 of the
// Task 6 review).
func TestAppGuidanceThatCannotBeReadKeepsTheScan(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	contents := filepath.Join(o.Root, "Applications", "Google Chrome.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
		`<key>CFBundleShortVersionString</key><string>100.0.4896.60</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	damageRow(t, o, "app_guides")
	// With no sync the damaged rows stay, as after a feed that is down.
	o.NoSync = true

	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("the scan stopped: %v", err)
	}
	if len(out.Errors) != 1 {
		t.Errorf("errors = %q, want one line about the app guidance", out.Errors)
	}
	var want []string
	for _, step := range finding.BuiltInAppDefaults()[0].UpdateSteps {
		want = append(want, strings.ReplaceAll(step, "{name}", "Google Chrome"))
	}
	updates := 0
	for _, f := range out.Findings {
		if f.Action.Type != finding.ActionUpdateApp {
			continue
		}
		updates++
		if !slices.Equal(f.Action.Steps, want) || f.App != nil {
			t.Errorf("%s: steps %q, app %v; want the default steps", f.Key, f.Action.Steps, f.App)
		}
	}
	if updates == 0 {
		t.Errorf("no Chrome finding has the update_app action: %v", keysOf(out.Findings))
	}
}
