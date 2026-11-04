package edb

import "strings"

// NormalizeName returns the form of a package name that the engine compares
// and stores. PyPI names follow PEP 503 (lowercase, runs of "-", "_" and "."
// become one "-"). Homebrew names are lowercase. Other ecosystems are case
// sensitive and stay as they are.
func NormalizeName(ecosystem, name string) string {
	switch ecosystem {
	case "PyPI":
		var b strings.Builder
		sep := false
		for _, r := range strings.ToLower(name) {
			if r == '-' || r == '_' || r == '.' {
				if !sep {
					b.WriteByte('-')
				}
				sep = true
				continue
			}
			sep = false
			b.WriteRune(r)
		}
		return b.String()
	case "Homebrew":
		return strings.ToLower(name)
	}
	return name
}
