package feed

import "strings"

// Fixed shard names.
const (
	ShardSignals = "signals"
	ShardEOL     = "eol"
	ShardMapping = "mapping"
	// ShardApps holds app update guidance, one entry per app, written by the
	// pipeline from mapping/apps.yaml (spec 5.1).
	ShardApps = "apps"
)

// The shards that replace the legacy signals shard (spec 5.7). An app that
// only asks "do attackers use this?" downloads only kev.
const (
	ShardKEV      = "kev"
	ShardEPSS     = "epss"
	ShardSeverity = "severity"
)

// SignalShards are the shards that replace the legacy signals shard, in a
// fixed order so that every writer and reader walks them the same way.
var SignalShards = []string{ShardKEV, ShardEPSS, ShardSeverity}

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
