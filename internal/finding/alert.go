package finding

// Alerts reports whether a finding interrupts the person at once (ruling
// R69). Only a proven threat does: a certain malicious package, or a certain
// finding that attackers use and that has a fix. A finding that attackers use
// and that has no fix waits in the summary, and alerts when the fix comes
// (fixCame). The engine finding of a host browser is never certain, so it has
// its own path (ruling R66): it alerts on the same proof, and its text says
// "not sure".
func Alerts(f Finding) bool {
	if f.Tier == Hidden {
		return false
	}
	facts := f.Facts
	if facts.Confidence == certain && (facts.Malicious || Exploited(facts) && !facts.NoFix) {
		return true
	}
	return EngineDue(f) && Exploited(facts) && !facts.NoFix
}

// fixCame reports whether a fix came for a finding that had none, which is the
// moment that a finding used by attackers alerts after it waited in the summary.
func fixCame(old, cur Facts) bool {
	return old.NoFix && !cur.NoFix
}
