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

// MarkPlace returns the place of a finding in a thing mark (R535, which the
// build widened to hold the package):
// kind|ecosystem|name, after FormulaIdentity so that a Homebrew runtime and
// its formula agree, then the <repo>:<lock file> part of the key for a code
// package, the Dockerfile path for a base image and the image name with no
// tag and no digest (ImageName; R567, as the controller narrowed it on Task
// 7) for an image package. An ignore hides only
// the flaws of the packages and files that it saw: a new package, lock file
// or Dockerfile with the same flaw is a new place where the flaw can do
// harm. The place never holds the version, an image digest or a versioned
// path (a Cellar path holds the version), so an ignore holds when the
// version changes. The ignore and the scan both call this, so the place
// that they compare is the same.
func MarkPlace(f Finding) string {
	c := FormulaIdentity(f.Component)
	parts := []string{f.Kind, c.Ecosystem, c.Name}
	switch {
	case c.Dep != nil && c.Dep.LockFile != "":
		parts = append(parts, locationOf(c))
	case c.Kind == inventory.KindBaseImage:
		parts = append(parts, c.Location.Path)
	case c.Kind == inventory.KindImagePackage:
		// R567 changes R535: the image name, so that an ignore of an entry
		// that spans images hides a flaw only in the images that it saw.
		// The controller narrowed it on Task 7: the name holds no tag and
		// no digest, so a new pull or a new tag of the image stays hidden,
		// as the owner asked for a version change (popover spec 4.2).
		parts = append(parts, ImageName(c.Location.ImageRef))
	}
	return strings.Join(parts, "|")
}

// ImageName returns an image reference without its tag and its digest, as
// written: node:22@sha256:… gives node, localhost:5000/app:1 gives
// localhost:5000/app. A colon before the last "/" is a registry port, not a
// tag.
func ImageName(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[:i]
	}
	return ref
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
