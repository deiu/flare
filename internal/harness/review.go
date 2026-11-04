package harness

// This file holds the reviews of the differences (engine design 4.4 and
// 6.2): which record answers a difference, and where the records of each
// layer are kept.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/lock"
)

// ErrBadReview means a review has a field that the harness does not accept,
// so a typo is refused and not stored as an answer.
var ErrBadReview = errors.New("harness: bad review")

// layer2Token stands for the layer 2 clone folder in the review file. The
// file is in Git and the clone folder holds the owner's user name, so a key
// with the folder in it is stored with the token and read back with the
// folder of this Mac.
const layer2Token = "$LAYER2"

// scopeRank orders the scopes from the most specific, like the marks of the
// engine: a verdict on one key says more than a pattern.
var scopeRank = map[string]int{edb.ScopeKey: 0, edb.ScopeComponent: 1, edb.ScopeImage: 2, edb.ScopeVuln: 3}

// reviewVerdicts are the verdicts a review may give. Irrelevant is the
// owner's mark, made with `flare-engine mark`; the harness does not write it,
// because in the engine store it hides a finding.
var reviewVerdicts = []string{edb.VerdictFlareWrong, edb.VerdictToolWrong, edb.VerdictAccepted}

// Reviewed returns the verdict that answers a difference. A flare_only_certain
// difference is a possible false alarm, so only an owner record answers it;
// every other type is answered by an owner or a builder record (engine
// design 4.4). Marks with who agent are not reviews (engine design 12.5),
// and neither is a record with a who that this build does not know.
func Reviewed(d Difference, marks []edb.MarkRecord) (verdict string, ok bool) {
	return verdictOf(d, marks, d.Type == FlareOnlyCertain)
}

// verdictOf returns the verdict of the record that decides for d. When
// several records cover d, the owner's wins over the builder's, because the
// owner checks the builder; for one person the most specific scope wins,
// then the newest date. With ownerOnly, builder records do not count.
func verdictOf(d Difference, marks []edb.MarkRecord, ownerOnly bool) (string, bool) {
	var best *edb.MarkRecord
	for i := range marks {
		m := &marks[i]
		if m.Who != edb.WhoOwner && (ownerOnly || m.Who != edb.WhoBuilder) {
			continue
		}
		if !covers(*m, d) {
			continue
		}
		if best == nil || decides(*m, *best) {
			best = m
		}
	}
	if best == nil {
		return "", false
	}
	return best.Verdict, true
}

// decides reports whether a wins over b when both cover one difference.
func decides(a, b edb.MarkRecord) bool {
	if (a.Who == edb.WhoOwner) != (b.Who == edb.WhoOwner) {
		return a.Who == edb.WhoOwner
	}
	if scopeRank[a.Scope] != scopeRank[b.Scope] {
		return scopeRank[a.Scope] < scopeRank[b.Scope]
	}
	return a.Date.After(b.Date)
}

// covers reports whether a record applies to a difference. A difference with
// a Flare finding uses the scope rules of the engine marks, so one record
// means the same thing to the engine and the harness. A missed difference has
// only the tool's finding, so the same rules are applied to its fields.
func covers(m edb.MarkRecord, d Difference) bool {
	if d.Flare != nil {
		return finding.MarkCovers(m, *d.Flare)
	}
	if m.Scope == edb.ScopeKey {
		return m.Value == d.Key
	}
	for _, t := range d.Tools {
		switch m.Scope {
		case edb.ScopeVuln:
			// Tools differ in the case of IDs, and the review may use any ID
			// the tool gave.
			for _, id := range t.IDs {
				if idKey(id) == idKey(m.Value) {
					return true
				}
			}
		case edb.ScopeComponent:
			eco, name, ok := strings.Cut(m.Value, "|")
			if ok && eco == t.Ecosystem && edb.NormalizeName(eco, name) == edb.NormalizeName(t.Ecosystem, t.Package) {
				return true
			}
		case edb.ScopeImage:
			// An image tool names the image as name@digest.
			if t.Location == m.Value || strings.HasSuffix(t.Location, "@"+m.Value) {
				return true
			}
		}
	}
	return false
}

// reviewJSON is one record of the layer 2 review file, with the fields of
// edb.MarkRecord (engine design 6.2).
type reviewJSON struct {
	Scope   string          `json:"scope"`
	Value   string          `json:"value"`
	Who     string          `json:"who"`
	Verdict string          `json:"verdict"`
	Reason  string          `json:"reason"`
	Date    time.Time       `json:"date"`
	Tier    string          `json:"tier,omitempty"`
	Facts   json.RawMessage `json:"facts,omitempty"`
}

// LoadReviews returns the reviews of a layer: the review file in Git for
// layer 2, and the marks table of the real engine database for layer 3, where
// the owner's marks and the layer 3 reviews are one store (engine design
// 6.2).
func LoadReviews(layer int, o RunOptions) ([]edb.MarkRecord, error) {
	switch layer {
	case 2:
		return readReviewFile(o.ReviewsPath, o.CacheDir)
	case 3:
		var marks []edb.MarkRecord
		err := withEngineDB(o.DataDir, func(db *edb.DB) error {
			var err error
			marks, err = db.Marks()
			return err
		})
		return marks, err
	}
	return nil, fmt.Errorf("%w: unknown layer %d", ErrBadOptions, layer)
}

// AddReview stores a review. A review with the same scope, value and who
// replaces the stored one, as in the engine store: one person has one verdict
// on one thing. A key review gets the tier and facts of the stored finding,
// so that it records what the finding was when it was reviewed.
func AddReview(layer int, o RunOptions, m edb.MarkRecord) error {
	if err := checkReview(m); err != nil {
		return err
	}
	if layer != 2 && layer != 3 {
		return fmt.Errorf("%w: unknown layer %d", ErrBadOptions, layer)
	}
	if m.Date.IsZero() {
		m.Date = o.now()
	}
	if layer == 2 {
		m.Value = strings.ReplaceAll(m.Value, layer2Token, o.CacheDir)
		if err := checkNoLocalPath(o, m); err != nil {
			return err
		}
	}
	if m.Scope == edb.ScopeKey {
		if err := fillFromFinding(o.DataDir, &m); err != nil {
			return err
		}
	}
	if layer == 3 {
		return withEngineDB(o.DataDir, func(db *edb.DB) error {
			// The store keeps one record per scope, value and who, so an
			// owner review would replace the owner's irrelevant mark on the
			// same thing and show a finding the owner hid.
			marks, err := db.Marks()
			if err != nil {
				return err
			}
			for _, x := range marks {
				if x.Scope == m.Scope && x.Value == m.Value && x.Who == m.Who && x.Verdict == edb.VerdictIrrelevant {
					return fmt.Errorf("%w: the %s has an irrelevant mark on %s %q; a review would replace it, so remove the mark first or review with another scope",
						ErrBadReview, m.Who, m.Scope, m.Value)
				}
			}
			return db.AddMark(m)
		})
	}
	marks, err := readReviewFile(o.ReviewsPath, o.CacheDir)
	if err != nil {
		return err
	}
	marks = slices.DeleteFunc(marks, func(x edb.MarkRecord) bool {
		return x.Scope == m.Scope && x.Value == m.Value && x.Who == m.Who
	})
	marks = append(marks, m)
	return writeReviewFile(o.ReviewsPath, o.CacheDir, marks)
}

// checkNoLocalPath refuses a layer 2 review that names a path in the home
// folder outside the clone folder: the review file is in Git, and such a
// path holds the owner's user name (inventory-stays-on-the-mac). The clone
// folder itself is allowed, because the file stores it as the token.
func checkNoLocalPath(o RunOptions, m edb.MarkRecord) error {
	home := o.Engine.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return nil
	}
	value := m.Value
	if o.CacheDir != "" {
		value = strings.ReplaceAll(value, o.CacheDir, layer2Token)
	}
	if strings.Contains(value, home) || strings.Contains(m.Reason, home) {
		return fmt.Errorf("%w: a layer 2 review goes into Git and must not name a path in %s", ErrBadReview, home)
	}
	return nil
}

// CoveredByLastReport counts the differences of the last report of a layer
// that a record covers. The review command prints it, so that a pattern that
// answers more differences than meant is seen before the next run. The
// report holds the differences that are still open: the unreviewed ones and
// those with a flare_wrong verdict.
func CoveredByLastReport(layer int, o RunOptions, m edb.MarkRecord) (int, error) {
	r, err := lastReport(o.RunsDir)
	if err != nil {
		return 0, err
	}
	if layer == 2 {
		m.Value = strings.ReplaceAll(m.Value, layer2Token, o.CacheDir)
	}
	n := 0
	seen := map[string]bool{}
	for _, d := range slices.Concat(r.Unreviewed, r.OpenFlareWrong) {
		id := d.Type + "\x00" + d.Key
		if !seen[id] && covers(m, d) {
			n++
		}
		seen[id] = true
	}
	return n, nil
}

func checkReview(m edb.MarkRecord) error {
	if _, ok := scopeRank[m.Scope]; !ok {
		return fmt.Errorf("%w: unknown scope %q", ErrBadReview, m.Scope)
	}
	if m.Who != edb.WhoOwner && m.Who != edb.WhoBuilder {
		return fmt.Errorf("%w: who must be owner or builder, not %q", ErrBadReview, m.Who)
	}
	if !slices.Contains(reviewVerdicts, m.Verdict) {
		return fmt.Errorf("%w: verdict must be one of %v, not %q", ErrBadReview, reviewVerdicts, m.Verdict)
	}
	if strings.TrimSpace(m.Value) == "" || strings.TrimSpace(m.Reason) == "" {
		return fmt.Errorf("%w: a review needs a value and a reason", ErrBadReview)
	}
	return nil
}

// fillFromFinding sets the tier and facts of a key review from the finding
// that the layer's engine stored. A missed difference has no stored finding,
// and a layer that never ran has no database; both leave the fields empty.
func fillFromFinding(dataDir string, m *edb.MarkRecord) error {
	if _, err := os.Stat(filepath.Join(dataDir, "engine.db")); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return withEngineDB(dataDir, func(db *edb.DB) error {
		body, ok, err := db.FindingJSON(m.Value)
		if err != nil || !ok {
			return err
		}
		var f finding.Finding
		if err := json.Unmarshal(body, &f); err != nil {
			return fmt.Errorf("harness: stored finding %q cannot be read: %w", m.Value, err)
		}
		facts, err := json.Marshal(finding.FactsOf(f))
		if err != nil {
			return err
		}
		m.Tier, m.Facts = f.Tier, facts
		return nil
	})
}

// withEngineDB opens an engine database under engine.lock, because only one
// process may write it, and the engine may be scanning.
func withEngineDB(dataDir string, fn func(db *edb.DB) error) error {
	if dataDir == "" {
		return fmt.Errorf("%w: the engine data folder must be set", ErrBadOptions)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	release, err := lock.Acquire(filepath.Join(dataDir, "engine.lock"))
	if err != nil {
		return err
	}
	defer release()
	db, err := edb.Open(filepath.Join(dataDir, "engine.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}

// readReviewFile reads the layer 2 review file. A missing file is an error:
// the file is in Git, so a missing one means the harness runs outside the
// repo and would treat every difference as unreviewed.
func readReviewFile(path, cacheDir string) ([]edb.MarkRecord, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: the layer 2 review file must be set", ErrBadOptions)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rs []reviewJSON
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rs); err != nil {
		return nil, fmt.Errorf("harness: %s: %w", path, err)
	}
	out := make([]edb.MarkRecord, 0, len(rs))
	for _, r := range rs {
		out = append(out, edb.MarkRecord{
			Scope: r.Scope, Value: strings.ReplaceAll(r.Value, layer2Token, cacheDir), Who: r.Who,
			Verdict: r.Verdict, Reason: r.Reason, Date: r.Date, Tier: r.Tier, Facts: r.Facts,
		})
	}
	return out, nil
}

// writeReviewFile writes the layer 2 review file in a fixed order, so that a
// new review is a small diff in Git. It writes a temp file and renames it, so
// a crash never leaves half a file.
func writeReviewFile(path, cacheDir string, marks []edb.MarkRecord) error {
	slices.SortFunc(marks, func(a, b edb.MarkRecord) int {
		return strings.Compare(a.Scope+"\x00"+a.Value+"\x00"+a.Who, b.Scope+"\x00"+b.Value+"\x00"+b.Who)
	})
	rs := make([]reviewJSON, 0, len(marks))
	for _, m := range marks {
		value := m.Value
		if cacheDir != "" {
			value = strings.ReplaceAll(value, cacheDir, layer2Token)
		}
		facts := m.Facts
		if string(facts) == "null" {
			facts = nil
		}
		rs = append(rs, reviewJSON{
			Scope: m.Scope, Value: value, Who: m.Who, Verdict: m.Verdict, Reason: m.Reason,
			Date: m.Date.UTC(), Tier: m.Tier, Facts: facts,
		})
	}
	body, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}
	// The temp file is in the same folder, because a rename across file
	// systems fails; .gitignore lists its name, so a crash leaves nothing to
	// commit by mistake.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(body, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
