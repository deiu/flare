package feed

import (
	"slices"
	"strings"
)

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

// The distro signal shards hold the EPSS and severity parts of the CVEs that
// only the records of one distro name (design 5.1, R524), so a Mac with no
// image of that distro does not download them. kev is not split: it is
// small, and the changelog and the R384 check read it as one shard.
const (
	ShardEPSSDebian     = "epss-debian"
	ShardSeverityDebian = "severity-debian"
	ShardEPSSAlpine     = "epss-alpine"
	ShardSeverityAlpine = "severity-alpine"
)

// The distros that have their own signal shards. Ubuntu is not one: its
// records stay in the general shards until it is configured (design 5b).
const (
	DistroDebian = "debian"
	DistroAlpine = "alpine"
)

// Distros are the distros that have their own signal shards. DistroOfShard
// reads this list, and a test ties it to DistroSignalShards: a distro that
// one of them names and the other does not would make the signals source
// write into a shard it never opened.
var Distros = []string{DistroDebian, DistroAlpine}

// DistroSignalShards are the four distro signal shards, in a fixed order. It
// is a list of its own, not part of SignalShards, because SignalShards are
// the shards that every engine reads, and an engine reads a distro pair only
// when the Mac has an image of that distro (R525).
var DistroSignalShards = []string{ShardEPSSDebian, ShardSeverityDebian, ShardEPSSAlpine, ShardSeverityAlpine}

// SignalBase returns the base shard whose fields a signal shard holds: kev,
// epss or severity for those three and for the four distro shards, and ""
// for any other shard. It is an exact list, so a shard such as kev-debian,
// which the feed never has, is not a signal shard.
func SignalBase(shard string) string {
	switch shard {
	case ShardKEV:
		return ShardKEV
	case ShardEPSS, ShardEPSSDebian, ShardEPSSAlpine:
		return ShardEPSS
	case ShardSeverity, ShardSeverityDebian, ShardSeverityAlpine:
		return ShardSeverity
	}
	return ""
}

// SignalShard returns the shard of base for a distro: the base itself for no
// distro, else "<base>-<distro>". kev ignores the distro, because it is one
// shard for every reader.
func SignalShard(base, distro string) string {
	if distro == "" || base == ShardKEV {
		return base
	}
	return base + "-" + distro
}

// DistroOfShard returns the distro of a record shard that has its own signal
// shards: debian for a debian-N shard, alpine for an alpine-* shard, and ""
// for any other shard, an Ubuntu shard included (design 5b).
func DistroOfShard(recordShard string) string {
	for _, d := range Distros {
		if strings.HasPrefix(recordShard, d+"-") {
			return d
		}
	}
	return ""
}

// SignalHomes returns the distros whose signal shards hold a CVE that the
// records of recordShards name (R524). It is nil when no record names it. It
// is [""] (the general shards) when any of the shards has no distro, because
// every engine that can match such a record reads the general shards. Else
// it is the sorted distinct distros, so a CVE that only Debian and Alpine
// records name goes to both pairs, and each engine finds it in the pair it
// reads.
func SignalHomes(recordShards []string) []string {
	if len(recordShards) == 0 {
		return nil
	}
	var distros []string
	for _, s := range recordShards {
		d := DistroOfShard(s)
		if d == "" {
			return []string{""}
		}
		if !slices.Contains(distros, d) {
			distros = append(distros, d)
		}
	}
	slices.Sort(distros)
	return distros
}

// SignalShardsFor returns the distro signal shards that a scan needs for an
// ecosystem: the Debian pair for a Debian release, the Alpine pair for an
// Alpine release, and nil for any other ecosystem (R525). It goes through
// ShardID, so it agrees with DistroOfShard on what a distro shard is.
func SignalShardsFor(ecosystem string) []string {
	switch DistroOfShard(ShardID(ecosystem)) {
	case DistroDebian:
		return []string{ShardEPSSDebian, ShardSeverityDebian}
	case DistroAlpine:
		return []string{ShardEPSSAlpine, ShardSeverityAlpine}
	}
	return nil
}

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
