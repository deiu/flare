package feed

import "strings"

// Fixed shard names.
const (
	ShardSignals = "signals"
	ShardEOL     = "eol"
	ShardMapping = "mapping"
)

// ShardID returns the shard name for an ecosystem: lowercase, with each rune
// outside [a-z0-9.] replaced by "-".
func ShardID(ecosystem string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' {
			return r
		}
		return '-'
	}, strings.ToLower(ecosystem))
}
