package agent

import (
	"path/filepath"
	"strings"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// maxImagesNotChecked is the most entries of images_not_checked that an
// answer gives; the count says how many there are in all.
const maxImagesNotChecked = 10

// imagesNotCheckedNote says what the list means. It gives words only, and
// no command is built from a FROM reference ("Commands are never data").
const imagesNotCheckedNote = "Flare did not check the base images of these Dockerfiles, because they are not on this Mac: this update does not cover them. flare_not_checked with the reason image_not_pulled lists them."

// imageNotChecked is one base image of a Dockerfile in the folder of a repo
// update that the scan did not check.
type imageNotChecked struct {
	Dockerfile string `json:"dockerfile"`
	Image      string `json:"image"`
}

// imagesNotCheckedOf gives the fields of the base images that the saved scan
// did not check for the repo update with the ID (dry run 5, P6): a plan that
// names only the npm folder let the agent read a repo with an unchecked
// Dockerfile as clean. It reads the not checked list of the saved scan, so
// the engine output does not change. A Dockerfile belongs to the repo when it
// is in the repo's folder, which the ID names (repo|<folder>, R458), at any
// depth; the match is on a path boundary, so /repos/seed does not own
// /repos/seedling/Dockerfile. It gives nil for an ID that is not a repo and
// when no entry matches, so the fields are left out.
func imagesNotCheckedOf(out finding.Output, id string) map[string]any {
	folder, ok := strings.CutPrefix(id, "repo|")
	if !ok || folder == "" {
		return nil
	}
	var list []imageNotChecked
	for _, nc := range out.NotChecked {
		if nc.Reason != inventory.ReasonImageNotPulled || nc.Kind != inventory.KindBaseImage || !underFolder(folder, nc.Location) {
			continue
		}
		list = append(list, imageNotChecked{Dockerfile: nc.Location, Image: nc.Name})
	}
	if len(list) == 0 {
		return nil
	}
	return map[string]any{
		"images_not_checked":       list[:min(len(list), maxImagesNotChecked)],
		"images_not_checked_count": len(list),
		"images_not_checked_note":  imagesNotCheckedNote,
	}
}

// underFolder reports whether path is the folder or below it. Both must be
// absolute; a relative path never matches, because it names no place.
func underFolder(folder, path string) bool {
	if !filepath.IsAbs(folder) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// addImagesNotChecked adds the fields of imagesNotCheckedOf to an answer.
func addImagesNotChecked(m map[string]any, out finding.Output, id string) {
	for k, v := range imagesNotCheckedOf(out, id) {
		m[k] = v
	}
}
