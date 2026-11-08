package inventory

// releaseNames maps the Debian and Ubuntu release names used as image tags to
// their endoflife.date cycles, by endoflife.date product. The table is here,
// and not in the Docker scan, because the scan reads a release name from a tag
// and the end-of-life finding writes one back into the tag of a rebuild, and
// the finding package cannot import the scan.
var releaseNames = map[string]map[string]string{
	"debian": {"jessie": "8", "stretch": "9", "buster": "10", "bullseye": "11", "bookworm": "12", "trixie": "13", "forky": "14"},
	"ubuntu": {"trusty": "14.04", "xenial": "16.04", "bionic": "18.04", "focal": "20.04", "jammy": "22.04", "noble": "24.04"},
}

// HasReleaseNames reports whether the releases of a distro (an endoflife.date
// product) have names in the table.
func HasReleaseNames(distro string) bool {
	_, ok := releaseNames[distro]
	return ok
}

// ReleaseCycle returns the endoflife.date cycle of a release name of one
// distro: "bookworm" of "debian" is "12".
func ReleaseCycle(distro, name string) (cycle string, ok bool) {
	cycle, ok = releaseNames[distro][name]
	return cycle, ok
}

// ReleaseName returns the release name of an endoflife.date cycle of one
// distro: cycle "13" of "debian" is "trixie". A cycle that the table does not
// know gives false, and the caller must not guess a name.
func ReleaseName(distro, cycle string) (name string, ok bool) {
	for n, c := range releaseNames[distro] {
		if c == cycle {
			return n, true
		}
	}
	return "", false
}

// ReleaseOf returns the distro and the endoflife.date cycle of a Debian or
// Ubuntu release name. The names of the two distros never overlap, so the
// answer does not depend on the order of the map.
func ReleaseOf(name string) (distro, cycle string, ok bool) {
	for d, names := range releaseNames {
		if c, found := names[name]; found {
			return d, c, true
		}
	}
	return "", "", false
}
