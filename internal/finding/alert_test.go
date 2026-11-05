package finding

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func TestWhichFindingsAlert(t *testing.T) {
	// withFacts builds a finding whose tier comes from its facts, as Build does.
	withFacts := func(facts Facts, fix match.Fix) Finding {
		f := Finding{Facts: facts, Fix: fix}
		f.Tier = Tier(facts)
		return f
	}
	engine := func(facts Facts) Finding {
		f := withFacts(facts, match.Fix{Version: "2"})
		f.Component = inventory.Component{Kind: inventory.KindApp, Name: "Arc", App: &inventory.AppInfo{HostProduct: "chrome"}}
		f.Reasons = []string{match.ReasonBrowserEngine}
		// The engine finding is not sure, so its own tier is not Notify.
		f.Tier = Top
		return f
	}
	hasFix := match.Fix{Version: "2"}
	tests := []struct {
		name string
		f    Finding
		want bool
	}{
		{"certain KEV with a fix", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), true},
		{"certain KEV without a fix", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh, NoFix: true}, match.Fix{NoFix: true}), false},
		{"certain vendor note with a fix", withFacts(Facts{Confidence: "certain", VendorExploited: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), true},
		{"certain malicious without a fix", withFacts(Facts{Confidence: "certain", Malicious: true, Class: ClassCode, NoFix: true}, match.Fix{NoFix: true}), true},
		{"certain critical exposed, not exploited", withFacts(Facts{Confidence: "certain", Exposed: true, Class: ClassTool, Severity: feed.SeverityCritical}, hasFix), false},
		{"certain critical code runtime dependency", withFacts(Facts{Confidence: "certain", Class: ClassCode, Severity: feed.SeverityCritical}, hasFix), false},
		{"not sure KEV", withFacts(Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), false},
		{"engine finding with KEV and a fix", engine(Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}), true},
		{"engine finding critical, not exploited", engine(Facts{Confidence: "not_sure", Class: ClassTool, Severity: feed.SeverityCritical, Exposed: true}), false},
		{"hidden finding", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityLow, EOL: false}, hasFix), false},
	}
	// The last row is hidden by its tier, whatever its facts say.
	tests[len(tests)-1].f.Tier = Hidden
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Alerts(tt.f); got != tt.want {
				t.Errorf("Alerts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAFixThatComesIsSeenOnlyWhenTheOldFactsHadNone(t *testing.T) {
	if !fixCame(Facts{NoFix: true}, Facts{}) {
		t.Error("a fix that came was not seen")
	}
	if fixCame(Facts{}, Facts{}) || fixCame(Facts{NoFix: true}, Facts{NoFix: true}) || fixCame(Facts{}, Facts{NoFix: true}) {
		t.Error("fixCame is true without a change from no fix to a fix")
	}
}
