package feed

import (
	"fmt"
	"slices"
)

// OSVLinkPrefix is the start of the osv.dev page of a record. The OSV
// converter writes OSVLinkPrefix + ID as the first ref of every record, so
// the compact form can leave it out and the engine can write it back.
const OSVLinkPrefix = "https://osv.dev/vulnerability/"

// The compact form of a malicious record (design 5.3, ruling R529). Most of
// the malicious npm records differ only in the package name: the summary,
// the severity, the action of the one entry and the first ref are the same
// text built around it. The feed leaves out each of them that equals the
// value derived here, and the engine derives it again when it reads the
// record (edb.decodeRecord), so every reader sees the full record.

// maliciousSummary is the summary that the malicious packages database
// gives a record of one package.
func maliciousSummary(a Affected) string {
	return fmt.Sprintf("Malicious code in %s (%s)", a.Package, a.Ecosystem)
}

// maliciousSeverity is the severity that the OSV converter gives a record
// with no vector and no label, which the malicious records of the
// database have. A record with another severity stays full.
var maliciousSeverity = Severity{Level: SeverityUnknown, Source: "osv"}

// isRemovePackage reports whether the action is the one that actions.For
// gives the malicious records of the database. A list of fixed versions
// makes it another action, which the record keeps. An empty list is not nil, so it is
// another action too: the round trip must give back the same value.
func isRemovePackage(a Action) bool {
	return a.Type == ActionRemovePackage && a.FixedVersions == nil
}

// CompactRecord returns the compact form of r, or r unchanged when r is not
// a malicious record of one entry whose first ref is its osv.dev link. Only
// that shape is compact: a record with two entries could derive only one
// summary, and a record with no link would get one it never had.
//
// A field leaves only when it equals the derived value, so a summary in
// another form, a severity with a level or an action with a fixed version
// stays as data. A record with an empty summary, a zero severity or a zero
// action stays full, because ExpandRecord fills an empty field, and the
// engine would read a value that the record never had.
//
// It never writes into r: the pipeline keeps the full record beside the
// slim one.
func CompactRecord(r Record) Record {
	if r.Kind != KindMalicious || len(r.Affected) != 1 || len(r.Refs) == 0 || r.Refs[0] != OSVLinkPrefix+r.ID {
		return r
	}
	a := r.Affected[0]
	if r.Summary == "" || r.Severity == (Severity{}) || a.Action.Type == "" {
		return r
	}
	r.Compact = true
	// New slices, never r.Refs[1:] or a write into r.Affected: both would
	// share the arrays of the caller's record.
	r.Refs = cloneTail(r.Refs)
	if r.Summary == maliciousSummary(a) {
		r.Summary = ""
	}
	if r.Severity == maliciousSeverity {
		r.Severity = Severity{}
	}
	if isRemovePackage(a.Action) {
		a.Action = Action{}
	}
	r.Affected = []Affected{a}
	return r
}

// ExpandRecord returns the full form of a compact record: each field that
// the compact form left out gets its derived value again, the link goes
// first in the refs, and the flag is cleared, so nothing downstream acts on
// it. A record without the flag, or of another kind, comes back unchanged,
// also with empty fields, because a record of another source may have them.
// The kind check is the one of CompactRecord, so the pair is symmetric.
//
// The summary and the action derive from the one entry. A compact record
// with another number of entries is not a shape that CompactRecord writes;
// it still gets the link and the severity, and never fails, because every
// stored record goes through here.
func ExpandRecord(r Record) Record {
	if !r.Compact || r.Kind != KindMalicious {
		return r
	}
	r.Compact = false
	r.Refs = append([]string{OSVLinkPrefix + r.ID}, r.Refs...)
	if r.Severity == (Severity{}) {
		r.Severity = maliciousSeverity
	}
	if len(r.Affected) != 1 {
		return r
	}
	a := r.Affected[0]
	if r.Summary == "" {
		r.Summary = maliciousSummary(a)
	}
	if a.Action.Type == "" && a.Action.FixedVersions == nil {
		a.Action = Action{Type: ActionRemovePackage}
	}
	r.Affected = []Affected{a}
	return r
}

// cloneTail is s without its first element, in a new array, or nil when
// nothing is left.
func cloneTail(s []string) []string {
	if len(s) <= 1 {
		return nil
	}
	return slices.Clone(s[1:])
}
