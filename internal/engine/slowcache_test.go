package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/inventory/docker"
)

// slowCacheRecord is the file testdata/slowcache.json: the slow cache
// version and the hash of the stored image inputs that it was raised for.
type slowCacheRecord struct {
	Version   int    `json:"version"`
	ImageHash string `json:"image_hash"`
}

// TestTheStoredImageInputsChangeOnlyWithTheSlowCacheVersion catches a
// forgotten raise of slowCacheVersion (ruling R840). A new build does not
// read an image again, so a change of what the image scan stores keeps the
// old rows on every Mac until the version is raised. The test scans fixed
// images and hashes the inputs rows exactly as edb stores them, so a change
// of the dpkg or apk reading, of the kernel, headers and signed source rules,
// of any entry of feed.LeftOutSource or of the JSON form of a Component or a
// NotChecked changes the hash. An image kind that the test images do not
// hold is not covered. The Go call results are not
// covered: the engine tests fake the check, and the only real run needs the
// go command of the Mac.
func TestTheStoredImageInputsChangeOnlyWithTheSlowCacheVersion(t *testing.T) {
	// The images cover a Debian dpkg list, an Alpine apk list, a distroless
	// status.d list, a Debian image with no release, the kernel, headers and
	// signed sources, and every source that the feed leaves out. The
	// fixtures are this package's own copies, so an edit of the docker
	// package's test images cannot fail this guard. The IDs, tags and
	// digests are fixed, because they are part of the stored rows.
	const fixtures = "testdata/slowcache"
	images := []struct{ id, tag, dir string }{
		{"sha256:01", "debian:12", "debian12"},
		{"sha256:02", "alpine:3.20", "alpine320"},
		{"sha256:03", "kernel-tools:13", "debian13kerneltools"},
		{"sha256:04", "alpine-kernel:3.20", "alpine320kernel"},
		{"sha256:05", "alpine-kernels:3.20", "alpine320kernels"},
		{"sha256:06", "signed-kernel:13", "debian13signedkernel"},
		{"sha256:07", "signed-shim:13", "debian13signedshim"},
		{"sha256:08", "kernel-headers:13", "debian13kernelheaders"},
		{"sha256:09", "kernel-image:13", "debian13kernelimage"},
		{"sha256:10", "left-out:13", "debian13leftout"},
		{"sha256:11", "debian:sid", "debiansid"},
		{"sha256:12", "distroless:12", "distroless12"},
	}
	api := &fakeDocker{fs: map[string]string{}}
	for _, img := range images {
		api.images = append(api.images, docker.Image{ID: img.id, Digest: "sha256:digest-of-" + img.dir, Tags: []string{img.tag}})
		api.fs[img.id] = filepath.Join(fixtures, img.dir)
	}
	res, err := docker.ScanImages(context.Background(), api, nil, docker.Budget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != len(images) || len(res.Errors) != 0 {
		t.Fatalf("the scan gave %d inputs and errors %q, want %d inputs and no error", len(res.Inputs), res.Errors, len(images))
	}

	// The rows are read back from a real database, so the hash covers the
	// JSON that edb writes and not a copy of its form that could drift.
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := edb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = db.SaveInputs(res.Inputs, nil)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	rows, err := raw.Query(`SELECT path, fingerprint, json FROM inputs WHERE kind = ? ORDER BY path`, docker.KindImage)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	h := sha256.New()
	n := 0
	for rows.Next() {
		var p, fp, body string
		if err := rows.Scan(&p, &fp, &body); err != nil {
			t.Fatal(err)
		}
		// A zero byte cannot be in the text, so it keeps the fields apart.
		h.Write([]byte(p + "\x00" + fp + "\x00" + body + "\x00"))
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n != len(images) {
		t.Fatalf("the database holds %d image inputs, want %d", n, len(images))
	}
	got := slowCacheRecord{Version: slowCacheVersion, ImageHash: hex.EncodeToString(h.Sum(nil))}

	body, err := os.ReadFile(filepath.Join("testdata", "slowcache.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec slowCacheRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		t.Fatal(err)
	}
	pair, _ := json.Marshal(got)
	raised, _ := json.Marshal(slowCacheRecord{Version: slowCacheVersion + 1, ImageHash: got.ImageHash})
	switch {
	case rec.Version != got.Version:
		// A raise with no new record must fail too: else the file keeps an
		// old version, and every later change of the hash would pass.
		t.Errorf("slowCacheVersion is %d, but testdata/slowcache.json records version %d. Write this pair to the file: %s", got.Version, rec.Version, pair)
	case rec.ImageHash != got.ImageHash:
		// The raised pair comes first, because a raise is the safe way out.
		// The same version is only for a change of the test images or of
		// this test, where no row that a Mac stores changed.
		t.Errorf("the stored form of the image inputs changed, but slowCacheVersion did not (ruling R840). "+
			"Raise slowCacheVersion to %d and write this pair to testdata/slowcache.json: %s. "+
			"Only when you changed the test images or this test, keep the version and write: %s", slowCacheVersion+1, raised, pair)
	}
}
