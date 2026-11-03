package nodejs

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/deiu/flare/internal/fetch"
)

// parseConstraint parses a vulnerable or patched string. If the library
// rejects it, it tries once more after normalising whitespace and separating
// AND clauses with ", " (">= 4.0.0 < 4.8.4" becomes ">=4.0.0, <4.8.4").
func parseConstraint(s string) (*semver.Constraints, error) {
	c, err := semver.NewConstraint(s)
	if err == nil {
		return c, nil
	}
	n := normalize(s)
	if n == "" || n == s {
		return nil, err
	}
	if c, err2 := semver.NewConstraint(n); err2 == nil {
		return c, nil
	}
	return nil, err
}

var opOnly = regexp.MustCompile(`^(?:[<>]=?|=|\^|~|!=)$`)

// normalize rewrites each "||" alternative as comma-separated clauses with
// the operator joined to its version. A hyphen range is left alone.
func normalize(s string) string {
	var parts []string
	for _, alt := range strings.Split(s, "||") {
		toks := strings.Fields(alt)
		if len(toks) == 0 {
			return ""
		}
		if slices.Contains(toks, "-") {
			parts = append(parts, strings.Join(toks, " "))
			continue
		}
		var clauses []string
		for i := 0; i < len(toks); i++ {
			t := toks[i]
			if opOnly.MatchString(t) && i+1 < len(toks) {
				t += toks[i+1]
				i++
			}
			clauses = append(clauses, t)
		}
		parts = append(parts, strings.Join(clauses, ", "))
	}
	return strings.Join(parts, " || ")
}

func readAll(resp *fetch.Response) ([]byte, error) { return io.ReadAll(resp.Body) }

// writeAtomic writes b to path through a temporary file in the same folder.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nodejs-index-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return werr
	}
	return os.Rename(tmp.Name(), path)
}
