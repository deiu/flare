package severity

import (
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func TestFromVector(t *testing.T) {
	tests := []struct {
		name   string
		vector string
		want   string
	}{
		{"v3.1 critical", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", feed.SeverityCritical},
		{"v3.1 medium", "CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:U/C:H/I:N/A:N", feed.SeverityMedium},
		{"v3.0 critical", "CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", feed.SeverityCritical},
		{"v4 critical", "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N", feed.SeverityCritical},
		{"v2 high", "AV:N/AC:L/Au:N/C:P/I:P/A:P", feed.SeverityHigh},
		{"v2 critical band absent", "AV:N/AC:L/Au:N/C:C/I:C/A:C", feed.SeverityHigh},
		{"v2 medium", "AV:N/AC:M/Au:N/C:P/I:N/A:N", feed.SeverityMedium},
		{"v4 base only with threat metric", "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N/E:U", feed.SeverityCritical},
		{"v4 base only with env and supplemental", "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N/CR:L/MVC:N/MVI:N/MVA:N/S:P", feed.SeverityCritical},
		{"v3.1 base only with temporal", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H/E:U/RL:O/RC:U", feed.SeverityCritical},
		{"v3.1 base only with environmental", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H/CR:L/MC:N/MI:N/MA:N", feed.SeverityCritical},
		{"v3.1 no impact is low", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N", feed.SeverityLow},
		{"v4 no impact is low", "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:N/VI:N/VA:N/SC:N/SI:N/SA:N", feed.SeverityLow},
		{"v2 no impact is low", "AV:N/AC:L/Au:N/C:N/I:N/A:N", feed.SeverityLow},
		{"v2 low", "AV:L/AC:H/Au:M/C:P/I:N/A:N", feed.SeverityLow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromVector(tt.vector, "nvd")
			if err != nil {
				t.Fatalf("FromVector: %v", err)
			}
			want := feed.Severity{Level: tt.want, Vector: tt.vector, Source: "nvd"}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestFromVectorTrims(t *testing.T) {
	got, err := FromVector("  CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H\n", "nvd")
	if err != nil {
		t.Fatal(err)
	}
	want := feed.Severity{Level: feed.SeverityCritical, Vector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", Source: "nvd"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestBandBoundaries(t *testing.T) {
	v3 := []struct {
		score float64
		want  string
	}{
		{0, feed.SeverityLow}, {0.1, feed.SeverityLow}, {3.9, feed.SeverityLow},
		{4.0, feed.SeverityMedium}, {6.9, feed.SeverityMedium},
		{7.0, feed.SeverityHigh}, {8.9, feed.SeverityHigh},
		{9.0, feed.SeverityCritical}, {10, feed.SeverityCritical},
	}
	for _, tt := range v3 {
		if got := bandV3(tt.score); got != tt.want {
			t.Errorf("bandV3(%v) = %s, want %s", tt.score, got, tt.want)
		}
	}
	v2 := []struct {
		score float64
		want  string
	}{
		{0, feed.SeverityLow}, {3.9, feed.SeverityLow}, {4.0, feed.SeverityMedium},
		{6.9, feed.SeverityMedium}, {7.0, feed.SeverityHigh}, {10, feed.SeverityHigh},
	}
	for _, tt := range v2 {
		if got := bandV2(tt.score); got != tt.want {
			t.Errorf("bandV2(%v) = %s, want %s", tt.score, got, tt.want)
		}
	}
}

func TestFromVectorErrors(t *testing.T) {
	for _, v := range []string{"garbage", "", "CVSS:3.1/AV:N", "CVSS:9.9/AV:N"} {
		got, err := FromVector(v, "nvd")
		if err == nil {
			t.Errorf("FromVector(%q): want error", v)
		}
		if got != (feed.Severity{}) {
			t.Errorf("FromVector(%q): got %+v, want zero", v, got)
		}
	}
}

func TestFromLabel(t *testing.T) {
	tests := []struct{ in, want string }{
		{"MODERATE", feed.SeverityMedium},
		{"Medium", feed.SeverityMedium},
		{"negligible", feed.SeverityLow},
		{"low", feed.SeverityLow},
		{"  High ", feed.SeverityHigh},
		{"CRITICAL", feed.SeverityCritical},
		{"", feed.SeverityUnknown},
		{"bogus", feed.SeverityUnknown},
	}
	for _, tt := range tests {
		got := FromLabel(tt.in, "ghsa")
		want := feed.Severity{Level: tt.want, Source: "ghsa"}
		if got != want {
			t.Errorf("FromLabel(%q) = %+v, want %+v", tt.in, got, want)
		}
	}
}

func TestBest(t *testing.T) {
	unk := feed.Severity{Level: feed.SeverityUnknown}
	hi := feed.Severity{Level: feed.SeverityHigh, Source: "a"}
	lo := feed.Severity{Level: feed.SeverityLow, Source: "b"}
	if got := Best(unk, hi, lo); !reflect.DeepEqual(got, hi) {
		t.Errorf("got %+v, want %+v", got, hi)
	}
	if got := Best(unk, unk); got.Level != feed.SeverityUnknown {
		t.Errorf("got %+v, want unknown", got)
	}
	if got := Best(); got.Level != feed.SeverityUnknown {
		t.Errorf("empty: got %+v, want unknown", got)
	}
}
