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
//
// A runtime that Homebrew installed has the key of its formula (ruling R30):
// the Cellar folder holds one set of files that the formula scan and the
// runtime scan both report, so one flaw in it must be one key, and the
// existing merge in Build then joins the two findings.
func Key(c inventory.Component, kind, primaryID string) string {
	c = FormulaIdentity(c)
	return strings.Join([]string{kind, c.Ecosystem, c.Name, locationOf(c), c.Version, primaryID}, "|")
}

// KeyEcosystem returns the ecosystem part of a finding key, or "" for a key
// that does not have the form of Key.
func KeyEcosystem(key string) string {
	parts := strings.SplitN(key, "|", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[1]
}

// FormulaIdentity returns the formula that a Homebrew-managed runtime is: the
// ecosystem Homebrew, the Cellar folder name as the name and the version
// folder name, with its revision, as the version. A component that is not a
// Homebrew runtime, or whose path is not <...>/Cellar/<name>/<version>, is
// returned as it is. Package things uses it too, to name the formula of a
// Homebrew runtime in the brew upgrade command.
func FormulaIdentity(c inventory.Component) inventory.Component {
	if c.Runtime == nil || c.Runtime.Manager != "homebrew" {
		return c
	}
	versionDir := filepath.ToSlash(c.Location.Path)
	nameDir := filepath.ToSlash(filepath.Dir(versionDir))
	if filepath.Base(filepath.Dir(nameDir)) != "Cellar" {
		return c
	}
	c.Ecosystem = "Homebrew"
	c.Name = strings.ToLower(filepath.Base(nameDir))
	c.Version = filepath.Base(versionDir)
	return c
}

// EOLID is the id part of the key of an end-of-life finding, which has no
// vulnerability ID.
func EOLID(product, cycle string) string {
	return "eol:" + product + ":" + cycle
}

// LockPlace returns the place of a code package in a thing mark (R535): the
// location part of its key, which names the repository and the lock file,
// when the component comes from a lock file, and "" for every other kind. A
// new lock file is a new place where a flaw can do harm, so an ignore must
// not cover it; the ignore and the scan both call this, so the place they
// compare is the same.
func LockPlace(c inventory.Component) string {
	if c.Dep == nil || c.Dep.LockFile == "" {
		return ""
	}
	return locationOf(FormulaIdentity(c))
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
