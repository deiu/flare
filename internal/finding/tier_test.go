package finding

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func no() *bool  { b := false; return &b }
func yes() *bool { b := true; return &b }

func TestTier(t *testing.T) {
	tests := []struct {
		name string
		f    Facts
		want string
	}{
		// Rule 1: malicious. A not sure malicious match is like a not sure
		// KEV match: near the top, never a notification (main design 7.2, 7.4).
		{"malicious not sure dev code", Facts{Malicious: true, Confidence: "not_sure", Class: "code", Dev: true, Severity: feed.SeverityUnknown}, Top},
		{"malicious not sure critical", Facts{Malicious: true, Confidence: "not_sure", Class: "code", Severity: feed.SeverityCritical}, Top},
		{"malicious empty confidence is doubt", Facts{Malicious: true, Class: "code", Severity: feed.SeverityCritical}, Top},
		{"malicious certain dev code", Facts{Malicious: true, Confidence: "certain", Class: "code", Dev: true, Severity: feed.SeverityCritical}, Notify},
		{"malicious certain image", Facts{Malicious: true, Confidence: "certain", Class: "image", Severity: feed.SeverityCritical}, Notify},
		{"malicious with go not called", Facts{Malicious: true, Confidence: "certain", Class: "code", GoCalled: no(), Severity: feed.SeverityCritical}, Notify},

		// Rule 2: not sure.
		{"not sure critical", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityCritical, Exposed: true}, Top},
		{"not sure high", Facts{Confidence: "not_sure", Class: "code", Severity: feed.SeverityHigh}, Top},
		{"not sure critical KEV", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityCritical, KEV: true}, Top},
		{"not sure low KEV", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityLow, KEV: true}, Hidden},
		{"not sure medium", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityMedium}, Hidden},
		{"not sure low", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityLow}, Hidden},
		{"not sure unknown", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityUnknown}, Hidden},
		{"not sure medium EOL", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityMedium, EOL: true}, Hidden},
		{"empty confidence is doubt", Facts{Class: "tool", Severity: feed.SeverityCritical, Exposed: true}, Top},
		// Ruling R452, a builder ruling that changes the tier table of the
		// engine design, section 3.3, which the owner approved, and that
		// waits for the owner's approval (docs/DECISIONS.md, section 4, item
		// 13): the row "not_sure high or critical gives top" now excludes an
		// unknown fix. Such a finding is listed, never hidden, and a lower
		// severity stays hidden as before.
		{"not sure critical with an unknown fix is listed", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityCritical, FixUnknown: true}, List},
		{"not sure high KEV with an unknown fix is listed", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityHigh, KEV: true, FixUnknown: true}, List},
		{"not sure medium with an unknown fix stays hidden", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityMedium, FixUnknown: true}, Hidden},
		{"not sure high with a proven no fix stays top", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityHigh, NoFix: true}, Top},
		// Ruling R485: an unknown fix that is only a last_affected bound says
		// that the installed version has the flaw, so the tier stays.
		{"not sure high with a last affected fix stays top", Facts{Confidence: "not_sure", Class: "code", Severity: feed.SeverityHigh, FixUnknown: true, FixLastAffected: true}, Top},
		{"certain high with a last affected fix keeps its tier", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityHigh, FixUnknown: true, FixLastAffected: true}, List},
		{"malicious not sure with an unknown fix keeps its rule", Facts{Malicious: true, Confidence: "not_sure", Class: "code", Severity: feed.SeverityCritical, FixUnknown: true}, Top},

		// Rule 3: KEV.
		{"certain KEV low code dev", Facts{Confidence: "certain", KEV: true, Class: "code", Dev: true, Severity: feed.SeverityLow}, Notify},
		{"certain KEV go not called", Facts{Confidence: "certain", KEV: true, Class: "code", GoCalled: no(), Severity: feed.SeverityHigh}, Notify},
		{"certain KEV unknown image not exposed", Facts{Confidence: "certain", KEV: true, Class: "image", Severity: feed.SeverityUnknown}, Notify},

		// Rule 4: end of life.
		{"certain EOL", Facts{Confidence: "certain", EOL: true, Class: "tool", Severity: feed.SeverityUnknown}, List},
		{"certain EOL critical exposed", Facts{Confidence: "certain", EOL: true, Class: "tool", Severity: feed.SeverityCritical, Exposed: true}, List},

		// Rule 5: low.
		{"certain low", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityLow, Exposed: true}, Hidden},

		// Rule 6: critical, by class.
		{"critical tool exposed", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityCritical, Exposed: true}, Notify},
		{"critical tool not exposed", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityCritical}, Top},
		// Dev is false when the lock file gives no dev flag (FactsOf leaves
		// it false with no Dep), so this row is also the missing flag:
		// missing data counts as runtime.
		{"critical code runtime or with no dev flag", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical}, Notify},
		{"critical code go called", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical, GoCalled: yes()}, Notify},
		// Ruling R668 (owner, 2026-11-12): a dev dependency runs on the Mac
		// during a build or a test, so its critical flaw is near the top,
		// and it still never notifies.
		{"critical code dev is top", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical, Dev: true}, Top},
		{"critical code go not called", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical, GoCalled: no()}, List},
		{"critical code dev and go not called is list", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical, Dev: true, GoCalled: no()}, List},
		{"critical code exposed flag is ignored", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityCritical, Dev: true, Exposed: true}, Top},
		{"critical image not exposed", Facts{Confidence: "certain", Class: "image", Severity: feed.SeverityCritical}, Top},
		{"critical image exposed", Facts{Confidence: "certain", Class: "image", Severity: feed.SeverityCritical, Exposed: true}, Notify},
		{"critical with no class never notifies", Facts{Confidence: "certain", Severity: feed.SeverityCritical, Exposed: true}, Top},

		// Ruling R558: an unused image, or an image package flaw with no fix,
		// is never urgent: the list tier at most.
		{"an unused image with a KEV flaw is list", Facts{Confidence: "certain", KEV: true, Class: "image", Severity: feed.SeverityHigh, ImageUnused: true}, List},
		{"a build stage only image with a critical exposed flaw is list", Facts{Confidence: "certain", Class: "image", Severity: feed.SeverityCritical, Exposed: true, ImageUnused: true}, List},
		{"an image package flaw with no fix and KEV is list", Facts{Confidence: "certain", KEV: true, Class: "image", Severity: feed.SeverityHigh, NoFix: true}, List},
		{"an unused image with a low flaw stays hidden", Facts{Confidence: "certain", Class: "image", Severity: feed.SeverityLow, ImageUnused: true}, Hidden},
		{"an image whose use is not proven keeps notify", Facts{Confidence: "certain", KEV: true, Class: "image", Severity: feed.SeverityHigh}, Notify},
		{"an unused image with a not sure high flaw is list", Facts{Confidence: "not_sure", Class: "image", Severity: feed.SeverityHigh, ImageUnused: true}, List},
		{"an unused tool flag never caps a tool", Facts{Confidence: "certain", KEV: true, Class: "tool", Severity: feed.SeverityHigh, ImageUnused: true}, Notify},

		{"a malicious package in a used image with no fix keeps notify", Facts{Confidence: "certain", Malicious: true, Class: "image", Severity: feed.SeverityCritical, NoFix: true}, Notify},
		{"a malicious package in an unused image is list", Facts{Confidence: "certain", Malicious: true, Class: "image", Severity: feed.SeverityCritical, NoFix: true, ImageUnused: true}, List},
		{"an unknown fix is not capped for an image", Facts{Confidence: "certain", KEV: true, Class: "image", Severity: feed.SeverityHigh, FixUnknown: true}, Notify},

		// Ruling R667: a flaw of the Command Line Tools Python that Flare is
		// not sure of is the list tier at most, by owner decision of
		// 2026-11-12. A certain, malicious or exploited one keeps its tier.
		{"a not sure high flaw of the Command Line Tools Python is list", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityHigh, CommandLineTools: true}, List},
		{"a not sure critical exposed flaw of the Command Line Tools Python is list", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityCritical, Exposed: true, CommandLineTools: true}, List},
		{"a not sure KEV flaw of the Command Line Tools Python keeps top", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityHigh, KEV: true, CommandLineTools: true}, Top},
		{"a not sure vendor exploited flaw of the Command Line Tools Python keeps top", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityCritical, VendorExploited: true, CommandLineTools: true}, Top},
		{"a not sure malicious record of the Command Line Tools Python keeps top", Facts{Malicious: true, Confidence: "not_sure", Class: "tool", Severity: feed.SeverityUnknown, CommandLineTools: true}, Top},
		{"a certain critical exposed flaw of the Command Line Tools Python keeps notify", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityCritical, Exposed: true, CommandLineTools: true}, Notify},
		{"a not sure medium flaw of the Command Line Tools Python stays hidden", Facts{Confidence: "not_sure", Class: "tool", Severity: feed.SeverityMedium, CommandLineTools: true}, Hidden},

		// Rule 7: the rest.
		{"high tool exposed", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityHigh, Exposed: true}, List},
		{"high code runtime", Facts{Confidence: "certain", Class: "code", Severity: feed.SeverityHigh}, List},
		{"medium image exposed", Facts{Confidence: "certain", Class: "image", Severity: feed.SeverityMedium, Exposed: true}, List},
		{"unknown", Facts{Confidence: "certain", Class: "tool", Severity: feed.SeverityUnknown, Exposed: true}, List},
		{"unrecognised severity counts as unknown", Facts{Confidence: "certain", Class: "tool", Severity: "bogus", Exposed: true}, List},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Tier(tt.f); got != tt.want {
				t.Errorf("Tier(%+v) = %q, want %q", tt.f, got, tt.want)
			}
		})
	}
}

func TestClassOf(t *testing.T) {
	tests := []struct {
		kind inventory.Kind
		want string
	}{
		{inventory.KindApp, "tool"},
		{inventory.KindCask, "tool"},
		{inventory.KindFormula, "tool"},
		{inventory.KindExtension, "tool"},
		{inventory.KindRuntime, "tool"},
		{inventory.KindOS, "tool"},
		{inventory.KindPackage, "code"},
		{inventory.KindImagePackage, "image"},
		{inventory.KindBaseImage, "image"},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			if got := ClassOf(tt.kind); got != tt.want {
				t.Errorf("ClassOf(%q) = %q, want %q", tt.kind, got, tt.want)
			}
		})
	}
}

func TestMoreUrgent(t *testing.T) {
	base := Facts{Severity: feed.SeverityHigh, Confidence: "certain", Class: "tool"}
	tests := []struct {
		name             string
		old, new         Facts
		oldTier, newTier string
		want             bool
	}{
		{"list to top", base, base, List, Top, true},
		{"hidden to list", base, base, Hidden, List, true},
		{"top to notify", base, base, Top, Notify, true},
		{"top to list", base, base, Top, List, false},
		{"notify to hidden", base, base, Notify, Hidden, false},
		{"nothing changed", base, base, List, List, false},
		{"new KEV in the same tier", base, withKEV(base), Notify, Notify, true},
		{"KEV already known", withKEV(base), withKEV(base), Notify, Notify, false},
		{"KEV dropped", withKEV(base), base, Notify, Notify, false},
		{"severity rises", base, withSev(base, feed.SeverityCritical), List, List, true},
		{"unknown to low", withSev(base, feed.SeverityUnknown), withSev(base, feed.SeverityLow), Hidden, Hidden, true},
		{"severity falls", withSev(base, feed.SeverityCritical), base, List, List, false},
		{"becomes exposed", base, withExposed(base), List, List, true},
		{"stays exposed", withExposed(base), withExposed(base), List, List, false},
		{"becomes not exposed", withExposed(base), base, List, List, false},
		{"tier falls but KEV is new", base, withKEV(base), Top, List, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MoreUrgent(tt.old, tt.new, tt.oldTier, tt.newTier); got != tt.want {
				t.Errorf("MoreUrgent = %v, want %v", got, tt.want)
			}
		})
	}
}

func withKEV(f Facts) Facts           { f.KEV = true; return f }
func withExposed(f Facts) Facts       { f.Exposed = true; return f }
func withSev(f Facts, s string) Facts { f.Severity = s; return f }

func TestSeverityFromSignals(t *testing.T) {
	sig := func(level string) feed.Signal {
		return feed.Signal{Severity: feed.Severity{Level: level, Vector: "v:" + level, Source: "src:" + level}}
	}
	rec := func(kind, id, level string, aliases ...string) feed.Record {
		return feed.Record{ID: id, Kind: kind, Aliases: aliases, Severity: feed.Severity{Level: level, Vector: "rec", Source: "osv"}}
	}
	tests := []struct {
		name string
		rec  feed.Record
		sig  map[string]feed.Signal
		want feed.Severity
	}{
		{"alias CVE signal beats the record", rec(feed.KindVuln, "GHSA-1", "medium", "CVE-1"),
			map[string]feed.Signal{"CVE-1": sig("critical")}, feed.Severity{Level: "critical", Vector: "v:critical", Source: "src:critical"}},
		{"highest of several CVE signals", rec(feed.KindVuln, "GHSA-1", "low", "CVE-1", "CVE-2"),
			map[string]feed.Signal{"CVE-1": sig("high"), "CVE-2": sig("critical")}, feed.Severity{Level: "critical", Vector: "v:critical", Source: "src:critical"}},
		{"record ID signal counts", rec(feed.KindVuln, "CVE-1", "low"),
			map[string]feed.Signal{"CVE-1": sig("high")}, feed.Severity{Level: "high", Vector: "v:high", Source: "src:high"}},
		{"signal wins even when lower than the record", rec(feed.KindVuln, "GHSA-1", "critical", "CVE-1"),
			map[string]feed.Signal{"CVE-1": sig("medium")}, feed.Severity{Level: "medium", Vector: "v:medium", Source: "src:medium"}},
		{"unknown signal does not beat the record", rec(feed.KindVuln, "GHSA-1", "high", "CVE-1"),
			map[string]feed.Signal{"CVE-1": sig("unknown")}, feed.Severity{Level: "high", Vector: "rec", Source: "osv"}},
		{"unknown signal does not beat a known signal", rec(feed.KindVuln, "GHSA-1", "high", "CVE-1", "CVE-2"),
			map[string]feed.Signal{"CVE-1": sig("low"), "CVE-2": sig("unknown")}, feed.Severity{Level: "low", Vector: "v:low", Source: "src:low"}},
		{"no signals keeps the record", rec(feed.KindVuln, "GHSA-1", "medium", "CVE-1"),
			nil, feed.Severity{Level: "medium", Vector: "rec", Source: "osv"}},
		{"alias that is not a CVE is ignored", rec(feed.KindVuln, "GHSA-1", "medium", "GHSA-2"),
			map[string]feed.Signal{"GHSA-2": sig("critical")}, feed.Severity{Level: "medium", Vector: "rec", Source: "osv"}},
		{"malicious is critical", rec(feed.KindMalicious, "MAL-1", "unknown"),
			nil, feed.Severity{Level: "critical", Source: "malicious"}},
		{"malicious ignores signals", rec(feed.KindMalicious, "MAL-1", "low", "CVE-1"),
			map[string]feed.Signal{"CVE-1": sig("low")}, feed.Severity{Level: "critical", Source: "malicious"}},
		{"os release takes the highest over every alias", rec(feed.KindOSRelease, "APPLE-1", "unknown", "APPLE-2", "CVE-1"),
			map[string]feed.Signal{"APPLE-2": sig("high"), "CVE-1": sig("medium")}, feed.Severity{Level: "high", Vector: "v:high", Source: "src:high"}},
		{"os release with no signal keeps the record", rec(feed.KindOSRelease, "APPLE-1", "unknown", "APPLE-2"),
			nil, feed.Severity{Level: "unknown", Vector: "rec", Source: "osv"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Severity(tt.rec, tt.sig); got != tt.want {
				t.Errorf("Severity = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAVendorNoteCountsLikeKEVForTheTier(t *testing.T) {
	f := Facts{Confidence: "certain", Severity: feed.SeverityHigh, Class: ClassTool, VendorExploited: true}
	if got := Tier(f); got != Notify {
		t.Errorf("Tier = %q, want notify", got)
	}
}

func TestANewVendorNoteIsMoreUrgent(t *testing.T) {
	base := Facts{Confidence: "certain", Severity: feed.SeverityHigh, Class: ClassTool}
	withNote := base
	withNote.VendorExploited = true
	if !MoreUrgent(base, withNote, List, List) {
		t.Error("a new vendor note was not more urgent")
	}
	kev := base
	kev.KEV = true
	both := kev
	both.VendorExploited = true
	if MoreUrgent(kev, both, Notify, Notify) {
		t.Error("a vendor note on a finding that had KEV was more urgent")
	}
}

// TestOnlyTheCommandLineToolsPythonIsCapped checks where the fact of R667 is
// set: from the component of a finding, by its manager. The same not sure high
// CPython flaw is list for the Command Line Tools Python and stays top for a
// Python of any other manager. The end-of-life finding of the Command Line
// Tools Python is certain and list by its own rule.
func TestOnlyTheCommandLineToolsPythonIsCapped(t *testing.T) {
	for _, tt := range []struct {
		name, manager, want string
	}{
		{"the Command Line Tools Python", "apple", List},
		{"a Homebrew Python", "homebrew", Top},
		{"a pyenv Python", "pyenv", Top},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := npmMatch(runtimeComp(feed.EcoRuntime, "python", "3.9.6", tt.manager), "CVE-2026-0400", "3.9.25")
			m.Confidence = "not_sure"
			if got := Build([]match.Match{m}, nil, now)[0].Tier; got != tt.want {
				t.Errorf("tier = %q, want %q", got, tt.want)
			}
		})
	}
	eol, err := BuildEOL([]inventory.Component{runtimeComp(feed.EcoRuntime, "python", "3.8.10", "apple")}, eolData, now)
	if err != nil || len(eol) != 1 || eol[0].Tier != List || eol[0].Confidence != "certain" {
		t.Fatalf("end of life finding = %+v, %v; want one certain list finding", eol, err)
	}
}

// waitingImage is an image package finding of node:22 whose tag was pulled
// after Flare showed the flaw, run through ApplyPullAdvice as a scan does.
func waitingImage(t *testing.T, tag string, mod func(*Finding)) Finding {
	t.Helper()
	f := pullFinding(tag, nodeRelease("22", "", tag), pulledAt)
	if tag == "node:16" {
		f.Component.Docker.Release = nodeRelease("16", "", tag)
	}
	f.Severity = feed.Severity{Level: feed.SeverityCritical}
	mod(&f)
	f.Facts = FactsOf(f)
	f.Tier = Tier(f.Facts)
	fs := []Finding{f}
	shown := map[ImageFlaw]time.Time{{Ref: tag, Flaw: f.VulnID}: shownAt}
	if err := ApplyPullAdvice(fs, pullData, shown, time.UTC); err != nil {
		t.Fatal(err)
	}
	return fs[0]
}

func TestAPulledImageWaitsInTheListUnlessARunningContainerMeetsAnAttack(t *testing.T) {
	running := []inventory.ContainerRef{{Name: "web", State: "running"}}
	stopped := []inventory.ContainerRef{{Name: "web", State: "exited"}}
	tests := []struct {
		name       string
		tag        string
		mod        func(*Finding)
		before     string
		wantTier   string
		wantAlerts bool
	}{
		{"a high flaw of a used image", "node:22", func(f *Finding) {}, Top, List, false},
		{"a KEV flaw with a fix and a stopped container", "node:22", func(f *Finding) {
			f.KEV, f.Component.Docker.Containers = &feed.KEVInfo{}, stopped
		}, Notify, List, false},
		{"a KEV flaw with a fix and a running container", "node:22", func(f *Finding) {
			f.KEV, f.Component.Docker.Containers = &feed.KEVInfo{}, running
		}, Notify, Notify, true},
		{"a malicious package and a running container", "node:22", func(f *Finding) {
			f.Kind, f.Component.Docker.Containers = KindMalicious, running
		}, Notify, Notify, true},
		{"a low flaw stays hidden", "node:22", func(f *Finding) {
			f.Severity = feed.Severity{Level: feed.SeverityLow}
		}, Hidden, Hidden, false},
		{"rule 1 keeps the tier", "node:16", func(f *Finding) {}, Top, Top, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := waitingImage(t, tt.tag, tt.mod)
			if f.Pull == nil {
				t.Fatal("no pull advice was set")
			}
			if f.Tier != tt.wantTier || Alerts(f) != tt.wantAlerts {
				t.Errorf("tier %s, alerts %v; want %s and %v", f.Tier, Alerts(f), tt.wantTier, tt.wantAlerts)
			}
			b, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			var back Finding
			if err := json.Unmarshal(b, &back); err != nil {
				t.Fatal(err)
			}
			if got := FactsOf(back); !reflect.DeepEqual(got, f.Facts) {
				t.Errorf("facts of the stored finding = %+v, want %+v", got, f.Facts)
			}
		})
	}
}
