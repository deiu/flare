package feed

// This file is the one place that says which field of a Signal goes into
// which signal shard (spec 5.7, R381). The pipeline writes the shards with
// SignalPart and the engine joins them with MergeSignalPart, so both sides
// cannot drift apart.

// SignalPart returns the part of s that belongs in shard, with CVE set and
// every other field zero, and false when s has no data for that shard. A
// distro signal shard takes the fields of its base (SignalBase, R524).
//
// kev holds KEV, AppleExploited and GoogleExploited, because all three say
// "attackers use this". epss holds EPSS and Percentile. severity holds
// Severity. An unknown level is no data, so a CVE with no known severity is
// in no severity shard and the engine's join restores "unknown".
func SignalPart(shard string, s Signal) (Signal, bool) {
	part := Signal{CVE: s.CVE}
	switch SignalBase(shard) {
	case ShardKEV:
		part.KEV = s.KEV
		part.AppleExploited = s.AppleExploited
		part.GoogleExploited = s.GoogleExploited
		return part, s.KEV != nil || s.AppleExploited || s.GoogleExploited
	case ShardEPSS:
		part.EPSS = s.EPSS
		part.Percentile = s.Percentile
		return part, s.EPSS != 0 || s.Percentile != 0
	case ShardSeverity:
		part.Severity = s.Severity
		return part, s.Severity.Level != "" && s.Severity.Level != SeverityUnknown
	}
	return Signal{}, false
}

// MergeSignalPart copies the fields of shard from part into dst and ignores
// every other field of part, so a feed that puts a field in the wrong shard
// cannot change the joined signal. A distro signal shard merges the fields
// of its base. An unknown shard changes nothing.
func MergeSignalPart(dst *Signal, shard string, part Signal) {
	switch SignalBase(shard) {
	case ShardKEV:
		dst.KEV = part.KEV
		dst.AppleExploited = part.AppleExploited
		dst.GoogleExploited = part.GoogleExploited
	case ShardEPSS:
		dst.EPSS = part.EPSS
		dst.Percentile = part.Percentile
	case ShardSeverity:
		dst.Severity = part.Severity
	}
}
