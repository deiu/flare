package finding

import (
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

// PseudoNote says that the fix of a Go module is a pseudo-version: a commit
// that has no release tag yet, which go get takes as it does a tag (dry run 2,
// P15, R652). The records that need it are named, so that the person can see
// that one advisory asks for an untagged commit and decide whether to wait for
// a release. It is "" for any other version. The module name and the record
// IDs are text of the feed or of go.mod and go into this sentence only, never
// into a command.
func PseudoNote(name, version string, ids []string) string {
	v := "v" + strings.TrimPrefix(version, "v")
	if !module.IsPseudoVersion(v) {
		return ""
	}
	note := name + " " + v + " is a commit with no release tag yet. go get takes it as it takes a tag."
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) > 0 {
		note += " The fix is needed for " + strings.Join(ids, ", ") + "."
	}
	return note
}
