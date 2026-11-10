package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// dockerRaw is what the docker area read for the use of each image (R556).
// answered says that Docker answered with every image and every container
// (all=1) in this scan: only then do the lists prove that no container uses
// an image. files and read are the result of the Dockerfile walk: the use
// that each Dockerfile and Compose file gave, and the chosen folders that it
// read in full (R573).
type dockerRaw struct {
	answered   bool
	images     []docker.Image
	containers []docker.Container
	files      []docker.FileUse
	read       []string
}

// applyDockerUse puts the use of its image on each image package component,
// and returns the image_not_pulled entries and the docker_files rows of this
// scan. chosen is the owner's chosen folders, resolved: the proof that
// nothing uses an image needs each of them read in full now or in an earlier
// scan (R574). The files of a folder that this scan did not read in full
// come from the stored rows, so a folder that is gone, cannot be read or
// holds a broken file keeps the use that an earlier scan saw (R573). The use
// is set only when Docker answered, because without the containers no image
// is proven unused; a component with no use counts as used (R556). Each
// component gets its own copy of the use, as with the exposure.
func applyDockerUse(db *edb.DB, o Options, chosen inventory.Folders, raw dockerRaw, comps []inventory.Component) ([]inventory.Component, []inventory.NotChecked, []edb.DockerFileRow, error) {
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	at := now()
	readInFull := func(p string) bool { return underAny(p, raw.read) }
	roots := chosen.Chosen()

	var rows []edb.DockerFileRow
	scanned := make(map[string]bool, len(raw.files))
	for _, f := range raw.files {
		body, err := json.Marshal(f)
		if err != nil {
			return nil, nil, nil, err
		}
		rows = append(rows, edb.DockerFileRow{Path: f.Path, Kind: f.Kind, JSON: body, ReadAt: at})
		scanned[f.Path] = true
	}
	for _, p := range raw.read {
		rows = append(rows, edb.DockerFileRow{Path: p, Kind: edb.DockerFileKindFolder, JSON: json.RawMessage(`{}`), ReadAt: at})
	}

	stored, err := db.DockerFiles()
	if err != nil {
		return nil, nil, nil, err
	}
	files := slices.Clone(raw.files)
	complete := true
	folderRow := map[string]bool{}
	for _, r := range stored {
		if !underAny(r.Path, roots) {
			continue
		}
		if r.Kind == edb.DockerFileKindFolder {
			folderRow[r.Path] = true
			continue
		}
		// A file that this scan read gives its use of now, and a stored file
		// in a folder that this scan read in full is gone.
		if scanned[r.Path] || readInFull(r.Path) {
			continue
		}
		var f docker.FileUse
		if err := json.Unmarshal(r.JSON, &f); err != nil || f.Path != r.Path {
			// The use that the row held is lost, and it may have been the
			// one use of an image, so nothing counts as unused.
			complete = false
			continue
		}
		files = append(files, f)
	}
	for _, root := range roots {
		if !readInFull(root) && !folderRow[root] {
			complete = false
		}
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

// repoPage is the GitHub page of a repo folder, "" when it has none: the
// page that the source label of a built image must name (R561).
func repoPage(repo string) string {
	return strings.TrimSuffix(things.DependabotURL(repo), "/security/dependabot")
}
