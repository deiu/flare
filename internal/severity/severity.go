// Package severity maps CVSS vectors and text labels to feed severity levels.
package severity

import (
	"fmt"
	"strings"

	cvss20 "github.com/pandatix/go-cvss/20"
	cvss30 "github.com/pandatix/go-cvss/30"
	cvss31 "github.com/pandatix/go-cvss/31"
	cvss40 "github.com/pandatix/go-cvss/40"

	"github.com/deiu/flare/internal/feed"
)

// FromVector computes the base score of a CVSS v2, v3.0, v3.1 or v4.0 vector
// and maps it to a level. On error it returns the zero Severity.
func FromVector(vector, source string) (feed.Severity, error) {
	vector = strings.TrimSpace(vector)
	var level string
	switch {
	case strings.HasPrefix(vector, "CVSS:4.0/"):
		v, err := cvss40.ParseVector(vector)
		if err != nil {
			return feed.Severity{}, fmt.Errorf("parse CVSS 4.0 vector: %w", err)
		}
		level = bandV3(baseScore40(v))
	case strings.HasPrefix(vector, "CVSS:3.1/"):
		v, err := cvss31.ParseVector(vector)
		if err != nil {
			return feed.Severity{}, fmt.Errorf("parse CVSS 3.1 vector: %w", err)
		}
		level = bandV3(v.BaseScore())
	case strings.HasPrefix(vector, "CVSS:3.0/"):
		v, err := cvss30.ParseVector(vector)
		if err != nil {
			return feed.Severity{}, fmt.Errorf("parse CVSS 3.0 vector: %w", err)
		}
		level = bandV3(v.BaseScore())
	case strings.HasPrefix(vector, "CVSS:"):
		return feed.Severity{}, fmt.Errorf("unsupported CVSS version in vector %q", vector)
	default:
		v, err := cvss20.ParseVector(vector)
		if err != nil {
			return feed.Severity{}, fmt.Errorf("parse CVSS 2.0 vector: %w", err)
		}
		level = bandV2(v.BaseScore())
	}
	return feed.Severity{Level: level, Vector: vector, Source: source}, nil
}

// baseMetrics40 lists the CVSS v4.0 base metrics.
var baseMetrics40 = []string{"AV", "AC", "AT", "PR", "UI", "VC", "VI", "VA", "SC", "SI", "SA"}

// baseScore40 scores only the base metrics of a v4.0 vector. The library
// score also applies threat and environmental metrics, so those are dropped.
func baseScore40(v *cvss40.CVSS40) float64 {
	var b strings.Builder
	b.WriteString("CVSS:4.0")
	for _, m := range baseMetrics40 {
		val, err := v.Get(m)
		if err != nil {
			return v.Score()
		}
		b.WriteString("/" + m + ":" + val)
	}
	base, err := cvss40.ParseVector(b.String())
	if err != nil {
		return v.Score()
	}
	return base.Score()
}

// bandV3 applies the v3 and v4 bands. A score of 0 (no impact) is low.
func bandV3(score float64) string {
	switch {
	case score >= 9.0:
		return feed.SeverityCritical
	case score >= 7.0:
		return feed.SeverityHigh
	case score >= 4.0:
		return feed.SeverityMedium
	}
	return feed.SeverityLow
}

// bandV2 applies the v2 bands, which have no critical level. A score of 0 is low.
func bandV2(score float64) string {
	switch {
	case score >= 7.0:
		return feed.SeverityHigh
	case score >= 4.0:
		return feed.SeverityMedium
	}
	return feed.SeverityLow
}

// FromLabel maps a text label to a level. Unrecognised labels give unknown.
func FromLabel(label, source string) feed.Severity {
	level := feed.SeverityUnknown
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "critical":
		level = feed.SeverityCritical
	case "high":
		level = feed.SeverityHigh
	case "moderate", "medium":
		level = feed.SeverityMedium
	case "low", "negligible":
		level = feed.SeverityLow
	}
	return feed.Severity{Level: level, Source: source}
}

// Best returns the first candidate whose level is not unknown, else an
// unknown Severity.
func Best(cands ...feed.Severity) feed.Severity {
	for _, c := range cands {
		if c.Level != "" && c.Level != feed.SeverityUnknown {
			return c
		}
	}
	return feed.Severity{Level: feed.SeverityUnknown}
}
