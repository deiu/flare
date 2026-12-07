package finding

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// Finding kinds. They are the record kinds; "eol" is reserved for the
// end-of-life findings that arrive later.
const (
	KindVuln      = feed.KindVuln
	KindMalicious = feed.KindMalicious
	KindOSRelease = feed.KindOSRelease
	KindEOL       = "eol"
)

// Finding is one component affected by one vulnerability (main design 8).
// The JSON names are the contract that the harness, the agent and the app
// read.
type Finding struct {
	Key       string              `json:"key"`
	Component inventory.Component `json:"component"`
	Kind      string              `json:"kind"`
	VulnID    string              `json:"vuln_id"`
	RecordID  string              `json:"record_id"`
	Aliases   []string            `json:"aliases"`
	Summary   string              `json:"summary"`
	Severity  feed.Severity       `json:"severity"`
	// KEV is nil when none of the record's CVEs is in the KEV list.
	KEV            *feed.KEVInfo `json:"kev"`
	AppleExploited bool          `json:"apple_exploited"`
	// GoogleExploited is Google's note in the Chrome release notes.
	GoogleExploited bool         `json:"google_exploited"`
	EPSS            float64      `json:"epss"`
	Percentile      float64      `json:"percentile"`
	Exposed         bool         `json:"exposed"`
	ExposedReason   string       `json:"exposed_reason"`
	Confidence      string       `json:"confidence"`
	Reasons         []string     `json:"reasons"`
	Ranges          []feed.Range `json:"ranges"`
	Fix             match.Fix    `json:"fix"`
	Action          Action       `json:"action"`
	Proof           []string     `json:"proof"`
	// FirstSeen is set to the scan time by Build. The store that remembers
	// earlier scans replaces it with the first time the key was seen.
	FirstSeen time.Time `json:"first_seen"`
	Tier      string    `json:"tier"`
	Blast     Blast     `json:"blast"`
	Mark      *Mark     `json:"mark,omitempty"`
	// Pull says why a new pull of the image does not fix this image package
	// flaw, set by ApplyPullAdvice (R686, R687); nil for every other finding.
	Pull *PullAdvice `json:"pull_advice,omitempty"`
	// Lockstep is the move of this holder that the repo plan decides, set by
	// ApplyLockstep on the findings whose fix is in the line of the move
	// (R718, R719); nil for every other finding.
	Lockstep *Lockstep `json:"lockstep,omitempty"`
	// Notes are sentences about this flaw alone that its record title calls
	// for, set by ApplyRecordNotes (R726, R727): a package that the component
	// bundles, or a summary that names only another OS. They change no
	// confidence, tier or alert. Left out of the JSON when empty, so the
	// schema stays 4.
	Notes []string `json:"notes,omitempty"`
	// Facts is what the tier was computed from. Marks and notifications
	// compare it with an earlier scan (MoreUrgent). It is not part of the
	// JSON, because its content is already shown by the fields above.
	Facts Facts `json:"-"`
	// App is the named apps shard entry of the app of the finding, set by
	// ApplyAppGuides; it is nil for a default entry and for any other
	// component. internal/things reads it for the description, the links
	// and the effort of an app (R511). It is not part of the JSON, because
	// the thing gives those fields once for the whole app.
	App *feed.AppGuide `json:"-"`
}

// Blast says how far a problem reaches, so the developer can judge it. It
// changes the urgency and never removes a finding (engine design 5).
type Blast struct {
	Direct      bool     `json:"direct"`
	DirectKnown bool     `json:"direct_known"`
	Dev         bool     `json:"dev"`
	Chain       []string `json:"chain"`
	// Places counts the findings with the same ecosystem, name, version and
	// vulnerability ID: the number of places that carry the problem.
	Places   int   `json:"places"`
	GoCalled *bool `json:"go_called"`
}

// Mark is a verdict that a person gave a finding.
type Mark struct {
	Who     string    `json:"who"`
	Verdict string    `json:"verdict"`
	Reason  string    `json:"reason"`
	Date    time.Time `json:"date"`
}

// PrimaryID returns the first CVE ID among the record ID and its aliases, in
// sorted order, else the record ID. The same flaw has one ID in every
// ecosystem's record this way, so two records of it make one finding.
//
// An OS release is the exception: its aliases are the CVEs that the release
// fixes, and the release itself is the problem, so its key ID is the record ID.
// One finding for each release then lets Group name the highest fix.
func PrimaryID(rec feed.Record) string {
	if rec.Kind == feed.KindOSRelease {
		return rec.ID
	}
	ids := recordIDs(rec)
	for _, id := range ids {
		if strings.HasPrefix(id, "CVE-") {
			return id
		}
	}
	return rec.ID
}

// recordIDs returns the record ID and its aliases, sorted.
func recordIDs(rec feed.Record) []string {
	ids := append([]string{rec.ID}, rec.Aliases...)
	sort.Strings(ids)
	return slices.Compact(ids)
}

// Build turns matches into findings, one for each component and primary ID.
// When two matches give the same key, the certain one wins and the proof
// links of both are kept: a Homebrew node can match a Homebrew record and a
// Flare runtime record for the same CVE, and it is one problem. The result is
// sorted by key, so two scans of the same Mac give the same list.
func Build(ms []match.Match, sig map[string]feed.Signal, now time.Time) []Finding {
	type entry struct {
		f       Finding
		version string
	}
	byKey := map[string]*entry{}
	for _, m := range ms {
		f := fromMatch(m, sig, now)
		e, ok := byKey[f.Key]
		if !ok {
			byKey[f.Key] = &entry{f: f, version: m.Version}
			continue
		}
		// Both proof lists stay, whichever finding wins.
		// Certain wins; on a tie the lowest record ID wins, so the result
		// does not depend on the order of the matches.
		loser := f
		if f.Confidence == match.Certain && e.f.Confidence != match.Certain ||
			f.Confidence == e.f.Confidence && f.RecordID < e.f.RecordID {
			loser = e.f
			e.f, e.version = f, m.Version
		}
		for _, p := range loser.Proof {
			if !slices.Contains(e.f.Proof, p) {
				e.f.Proof = append(e.f.Proof, p)
			}
		}
		sort.Strings(e.f.Proof)
	}

	out := make([]Finding, 0, len(byKey))
	places := map[string]int{}
	placeKey := func(f Finding, version string) string {
		return strings.Join([]string{f.Component.Ecosystem, f.Component.Name, version, f.VulnID}, "|")
	}
	for _, e := range byKey {
		places[placeKey(e.f, e.version)]++
	}
	for _, e := range byKey {
		e.f.Blast.Places = places[placeKey(e.f, e.version)]
		out = append(out, e.f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	noteGoGetSiblings(out)
	return out
}

// FixOf is the fix of one match: the fix that ChooseFix gives, the unknown or
// last_affected state of a match with no usable fix, and the clean target of
// the match step (R614, R641). fromMatch and the engine pass that raises a Go
// target (R641) both use it, so that they agree on the version.
func FixOf(m match.Match) match.Fix {
	c := m.Component
	fix := match.ChooseFix(fixEcosystem(c), m.Version, m.Affected.Action.FixedVersions)
	if fix.NoFix {
		// A range that closes with last_affected proves the flaw only up to
		// that version, so "no fix" is not proven (ruling R483).
		if x, ok := match.LastAffectedBound(m.Affected, m.Version); ok {
			fix = match.Fix{Unknown: true, LastAffected: x}
		} else if fixUnknown(m) {
			fix = match.Fix{Unknown: true}
		} else if match.NamesFixOfOtherLine(fixEcosystem(c), m.Version, m.Affected.Action.FixedVersions) {
			// A date of another version line was the only fix the record
			// named: it proves nothing about a fix of this line (design
			// 2026-12-07, and its review).
			fix = match.Fix{Unknown: true}
		}
	}
	// The match step checked the fix against every record of the package
	// and may have moved it to a version with no known flaw (R614). An
	// unknown fix and no fix stay as they are.
	return fix.WithTarget(m.Target)
}

// fromMatch makes the finding of one match.
func fromMatch(m match.Match, sig map[string]feed.Signal, now time.Time) Finding {
	c := m.Component
	rec := m.Record
	id := PrimaryID(rec)

	// The key and the fix use the version that decided the match, which is
	// the running version of an app (ruling R12).
	keyed := c
	keyed.Version = m.Version

	fix := FixOf(m)

	f := Finding{
		Key:           Key(keyed, rec.Kind, id),
		Component:     c,
		Kind:          rec.Kind,
		VulnID:        id,
		RecordID:      rec.ID,
		Aliases:       nonNil(rec.Aliases),
		Summary:       rec.Summary,
		Severity:      Severity(rec, sig),
		Exposed:       c.Exposure.Exposed,
		ExposedReason: c.Exposure.Reason,
		Confidence:    m.Confidence,
		Reasons:       nonNil(m.Reasons),
		Ranges:        m.Affected.Ranges,
		Fix:           fix,
		Proof:         nonNil(rec.Refs),
		FirstSeen:     now,
		Blast:         Blast{Chain: []string{}},
	}
	if f.Ranges == nil {
		f.Ranges = []feed.Range{}
	}

	// KEV, Apple and EPSS data come from the signals of every ID of the
	// record. The first KEV entry in ID order is shown, so the result does
	// not depend on map order.
	for _, sid := range recordIDs(rec) {
		s, ok := sig[sid]
		if !ok {
			continue
		}
		if s.KEV != nil && f.KEV == nil {
			k := *s.KEV
			f.KEV = &k
		}
		f.AppleExploited = f.AppleExploited || s.AppleExploited
		f.GoogleExploited = f.GoogleExploited || s.GoogleExploited
		f.EPSS = max(f.EPSS, s.EPSS)
		f.Percentile = max(f.Percentile, s.Percentile)
	}

	f.Facts = FactsOf(f)
	if d := c.Dep; d != nil {
		f.Blast = Blast{
			Direct: d.Direct, DirectKnown: d.DirectKnown, Dev: d.Dev,
			Chain: nonNil(d.Chain), GoCalled: d.GoCalled,
		}
	}
	f.Tier = Tier(f.Facts)
	f.Action = buildAction(m, fix)
	return f
}

// FactsOf returns the facts of a finding from its fields. Build uses it, and
// so does a mark of a stored finding, whose JSON has no facts: with one
// function the two can never disagree, and a mark never compares with facts
// that a scan would not give.
func FactsOf(f Finding) Facts {
	facts := Facts{
		Severity:   f.Severity.Level,
		KEV:        f.KEV != nil,
		Malicious:  f.Kind == KindMalicious,
		Exposed:    f.Exposed,
		Confidence: f.Confidence,
		Class:      ClassOf(f.Component.Kind),
		EOL:        f.Kind == KindEOL,

		VendorExploited: f.AppleExploited || f.GoogleExploited,
		NoFix:           f.Fix.NoFix,
		FixUnknown:      f.Fix.Unknown,
		FixLastAffected: f.Fix.LastAffected != "",
	}
	if d := f.Component.Dep; d != nil {
		facts.Dev = d.Dev
		facts.GoCalled = d.GoCalled
	}
	// Only a proven non-use counts (R556, R558); "" and "used" leave it false.
	if d := f.Component.Docker; d != nil {
		facts.ImageUnused = d.Use == inventory.UseBuildStage || d.Use == inventory.UseUnused
	}
	facts.CommandLineTools = isCommandLineTools(f.Component)
	// Rule 2 waits, unless a running container uses the image and attackers
	// use the flaw or the package is malicious: that stays in sight (R687).
	if f.Pull != nil && f.Pull.Rule == PullRebuildPending {
		facts.PullWaits = !(runningContainer(f.Component.Docker) && (facts.Malicious || Exploited(facts)))
	}
	return facts
}

// fixUnknown reports whether a match leaves the fix unknown when ChooseFix
// finds none (agent dry run, M3). When the matched entry has no range and no
// versions, the installed version cannot be compared or an inverted range
// leaves the match in doubt, "no fixed version above the installed one"
// proves nothing: a Microsoft record whose bound was the word "publication"
// has no range at all when the pipeline had no release dates for it, and
// saying "no fix exists" for it would send the person to remove a product
// that an update fixes. Any other doubt (a vendor build, a mapping that is
// not exact) still has a usable range, so its "no fix" stands.
//
// The reason no_version_range counts only when the matched entry has no
// range and no versions: the converters set that hint on the whole record
// when one product or package lost its ranges, so it also reaches the match
// of another entry whose range is usable and proves "no fix" (ruling R472).
// The matcher adds the reason to every match of an entry with no range, so
// the two tests together are true exactly for such an entry.
func fixUnknown(m match.Match) bool {
	noRange := len(m.Affected.Ranges) == 0 && len(m.Affected.Versions) == 0
	for _, r := range m.Reasons {
		switch {
		case r == match.HintNoVersionRange && noRange,
			r == match.ReasonVersionNotComparable, r == match.ReasonRangeInverted:
			return true
		}
	}
	return false
}

// fixEcosystem returns the ecosystem name that ChooseFix compares with. The
// Go standard library and toolchain follow the Go release line, not module
// versions (ruling R9). Node.js follows its own major line, not the two
// number line of the other runtimes.
func fixEcosystem(c inventory.Component) string {
	if c.Ecosystem == "Go" && (c.Name == "stdlib" || c.Name == "toolchain") {
		return "Go:" + c.Name
	}
	if c.Ecosystem == feed.EcoRuntime && c.Name == "node" {
		return feed.EcoRuntime + ":node"
	}
	return c.Ecosystem
}

// nonNil returns a copy of s that is never nil, so the JSON shows an empty
// list and not null.
func nonNil(s []string) []string {
	return append([]string{}, s...)
}

// runningContainer reports whether a container of the image is running.
func runningContainer(d *inventory.DockerUse) bool {
	if d == nil {
		return false
	}
	for _, c := range d.Containers {
		if c.State == "running" {
			return true
		}
	}
	return false
}
