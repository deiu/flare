package finding

import (
	"path/filepath"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// Key identifies a finding across scans (engine design 6.1):
// kind|ecosystem|name|location|version|id. Marks and "already notified"
// records attach to it, so two scans of the same problem must give the same
// key and a new version must give a new one. The caller passes the version
// that decided the match in c.Version.
func Key(c inventory.Component, kind, primaryID string) string {
	return strings.Join([]string{kind, c.Ecosystem, c.Name, locationOf(c), c.Version, primaryID}, "|")
}

// EOLID is the id part of the key of an end-of-life finding, which has no
// vulnerability ID.
func EOLID(product, cycle string) string {
	return "eol:" + product + ":" + cycle
}

// locationOf returns where a component lives: the image digest, else the
// repository with the lock file relative to it, else the path. A relative
// lock file keeps the key the same when the repository moves on disk.
func locationOf(c inventory.Component) string {
	l := c.Location
	if l.ImageDigest != "" {
		return l.ImageDigest
	}
	if l.Repo != "" && c.Dep != nil && c.Dep.LockFile != "" {
		lock := c.Dep.LockFile
		if filepath.IsAbs(lock) {
			if rel, err := filepath.Rel(l.Repo, lock); err == nil && !strings.HasPrefix(rel, "..") {
				lock = rel
			}
		}
		return l.Repo + ":" + lock
	}
	return l.Path
}
