package engine

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// dockerRaw is what the docker area read for the use of each image (R556).
// answered says that Docker answered with every image and every container
// (all=1) in this scan: only then do the lists prove that no container uses
// an image. files and read are the result of the Dockerfile walk: the use
// that each Dockerfile and Compose file gave, and the chosen folders that it
// read in full (R573). skipped is the files with a Dockerfile or Compose
// name that the walk did not read, because their folder is skipped by name,
// and the excluded folders that it did not enter (docker.Result.Skipped): a
// chosen folder that holds one proves nothing.
// walked is the folders that the walk was given.
type dockerRaw struct {
	answered   bool
	images     []docker.Image
	containers []docker.Container
	files      []docker.FileUse
	read       []string
	skipped    []string
	walked     inventory.Folders
}

// readInFull says whether the walk read path in full: it lies in a chosen
// folder that the walk read in full, and no deeper chosen folder that holds
// it was left unread. The walk does not list a chosen folder inside another
// one as unread, so the folder above it can be in read while it is gone or
// cannot be read (Covers lets the deeper folder win).
func (r dockerRaw) readInFull(path string) bool {
	return underAny(path, r.read) && r.walked.Covers(path)
}

// applyDockerUse puts the use of its image on each image package component,
// and returns the image_not_pulled entries and the docker_files rows of this
// scan. chosen is the owner's chosen folders, resolved: the proof that
// nothing uses an image needs at least one of them, and each of them read in
// full by this scan (R574). With no chosen folder Flare read no Dockerfile,
// so no image is proven unused by files. A stored row gives use and never
// proof: the files of a folder that this scan did not read in full come from
// the stored rows, so a folder that is gone, cannot be read or holds a broken
// file keeps the use that an earlier scan saw (R573), but that folder may
// also hold a new file that no scan read, so it blocks the proof (this
// narrows R573 and R574). The use is set only when Docker answered, because
// without the containers no image is proven unused; a component with no use
// counts as used (R556). Each component gets its own copy of the use, as
// with the exposure.
func applyDockerUse(db *edb.DB, o Options, chosen inventory.Folders, raw dockerRaw, comps []inventory.Component) ([]inventory.Component, []inventory.NotChecked, []edb.DockerFileRow, error) {
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	at := now()
	roots := chosen.Chosen()

	stored, err := db.DockerFiles()
	if err != nil {
		return nil, nil, nil, err
	}
	complete := len(roots) > 0
	// kept holds the use of each stored file of a chosen folder that this
	// scan did not read in full: a stored file in a folder that it read in
	// full is gone, or this scan read it again.
	kept := map[string]docker.FileUse{}
	for _, r := range stored {
		// A folder row of an older build holds no use, and no longer
		// proves anything, so it is skipped.
		if !underAny(r.Path, roots) || r.Kind == edb.DockerFileKindFolder {
			continue
		}
		if raw.readInFull(r.Path) {
			continue
		}
		var f docker.FileUse
		if err := json.Unmarshal(r.JSON, &f); err != nil || f.Path != r.Path {
			// The use that the row held is lost, and it may have been the
			// one use of an image, so nothing counts as unused.
			complete = false
			continue
		}
		kept[r.Path] = f
	}
	for _, root := range roots {
		if !raw.readInFull(root) || slices.ContainsFunc(raw.skipped, func(p string) bool { return underAny(p, []string{root}) }) {
			complete = false
		}
	}

	// A file that this scan read in a folder that it did not read in full
	// keeps the refs of its stored row too (R573): the part that the scan
	// could not read, such as an image with a variable, may be the use.
	var rows []edb.DockerFileRow
	var files []docker.FileUse
	scanned := make(map[string]bool, len(raw.files))
	for _, f := range raw.files {
		if old, ok := kept[f.Path]; ok {
			f.Refs = mergeRefs(f.Refs, old.Refs)
			delete(kept, f.Path)
		}
		body, err := json.Marshal(f)
		if err != nil {
			return nil, nil, nil, err
		}
		rows = append(rows, edb.DockerFileRow{Path: f.Path, Kind: f.Kind, JSON: body, ReadAt: at})
		files = append(files, f)
		scanned[f.Path] = true
	}
	for _, path := range slices.Sorted(maps.Keys(kept)) {
		files = append(files, kept[path])
	}
	if !raw.answered {
		return comps, nil, rows, nil
	}

	uses, notPulled := docker.UseOf(docker.UseInput{
		Images: raw.images, Containers: raw.containers, Files: files, FilesComplete: complete, RepoPage: repoPage,
	})
	// Only a Dockerfile that this scan read names an image that is not
	// pulled: a stored row of a folder that it could not read may be stale,
	// and that folder is listed as not checked already.
	var nc []inventory.NotChecked
	for _, e := range notPulled {
		if scanned[e.Location] {
			nc = append(nc, e)
		}
	}

	// The image scan gives each component of an image the first sorted tag
	// and the fingerprint of the image (the registry digest, else the ID).
	// A component of a cached read keeps the tag of the scan that stored
	// it, so the fingerprint alone finds it when it names one image.
	byRef, byFP := map[string]string{}, map[string][]string{}
	for _, img := range raw.images {
		if len(img.Tags) == 0 {
			continue
		}
		fp := img.Digest
		if fp == "" {
			fp = img.ID
		}
		byRef[slices.Min(img.Tags)+"\x00"+fp] = img.ID
		byFP[fp] = append(byFP[fp], img.ID)
	}
	out := slices.Clone(comps)
	for i, c := range out {
		if c.Kind != inventory.KindImagePackage {
			continue
		}
		id, ok := byRef[c.Location.ImageRef+"\x00"+c.Location.ImageDigest]
		if !ok {
			if ids := byFP[c.Location.ImageDigest]; len(ids) == 1 {
				id, ok = ids[0], true
			}
		}
		if !ok {
			continue
		}
		if u, ok := uses[id]; ok {
			out[i].Docker = &u
		}
	}
	return out, nc, rows, nil
}

// imageFlawsShown gives the sights of this scan: one row for each flaw on
// each image tag that an image package finding with a tier other than hidden
// shows, at at, the time of the saving scan that writes it (R688). It is not
// the finding's FirstSeen: storeFindings sets that from findings.first_seen,
// which every scan writes, a dry scan too, also while the finding is hidden.
// So it can be older than the first time that the person saw the flaw, and
// rule 2 would then wait on a flaw that the person never saw. A
// stored row keeps its earlier time (SaveImageFlawsShown). A hidden finding
// makes no thing (things.Build), so the person never saw it and a pull after
// it says nothing about it: the sights are the findings of the Docker
// entries (R687).
func imageFlawsShown(fs []finding.Finding, at time.Time) []edb.ImageFlawRow {
	seen := map[finding.ImageFlaw]bool{}
	var rows []edb.ImageFlawRow
	for _, f := range fs {
		if f.Component.Kind != inventory.KindImagePackage || f.Tier == finding.Hidden {
			continue
		}
		k := finding.ImageFlaw{Ref: f.Component.Location.ImageRef, Flaw: f.VulnID}
		if seen[k] {
			continue
		}
		seen[k] = true
		rows = append(rows, edb.ImageFlawRow{Ref: k.Ref, Flaw: k.Flaw, FirstShown: at})
	}
	slices.SortFunc(rows, func(a, b edb.ImageFlawRow) int {
		if c := strings.Compare(a.Ref, b.Ref); c != 0 {
			return c
		}
		return strings.Compare(a.Flaw, b.Flaw)
	})
	return rows
}

// imageFeedWhole says whether the feed data of this scan can give every
// finding of the image packages in comps, by the rules that keep the stored
// findings (coverage and findingCoverage: R36, R36b, R525). Only then may a
// scan drop the sights that it did not show: a dropped sight comes back with
// the time of a later saving scan, never an earlier one, so a flaw that a
// stale or missing shard kept out of this scan would lose its clock. A gap of
// a shard that no image reads, such as a code ecosystem that the feed does
// not collect, does not stop the drop, so the rows of an image that left do
// not stay for good on such a Mac.
func imageFeedWhole(o Options, comps []inventory.Component, stale map[string]string, missing []string) bool {
	cov := findingCoverage(coverage(o, inventory.Folders{}, nil, dockerCoverage{images: true}, stale, missing), stale, missing)
	if cov == nil {
		return false
	}
	for _, c := range comps {
		if c.Kind == inventory.KindImagePackage && !cov(finding.Key(c, finding.KindVuln, ""), AreaDocker, "") {
			return false
		}
	}
	return true
}

// mergeRefs returns refs with each ref of old that it lacks added.
func mergeRefs(refs, old []docker.RefUse) []docker.RefUse {
	out := slices.Clone(refs)
	for _, r := range old {
		if !slices.ContainsFunc(out, func(n docker.RefUse) bool { return reflect.DeepEqual(n, r) }) {
			out = append(out, r)
		}
	}
	return out
}

// repoPage is the GitHub page of a repo folder, "" when it has none: the
// page that the source label of a built image must name (R561).
func repoPage(repo string) string {
	return strings.TrimSuffix(things.DependabotURL(repo), "/security/dependabot")
}
