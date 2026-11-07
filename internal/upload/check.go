package upload

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/publish"
)

// CheckReport is what Check found in the bucket.
type CheckReport struct {
	Seq        int64    // the seq of the manifest of the bucket
	Files      int      // the files that the manifest names
	Missing    []string // paths that a HEAD did not find, in path order
	WrongBytes []string // paths whose x-amz-meta-sha256 is not the manifest's SHA-256
	NoMetadata int      // found files with no x-amz-meta-sha256
	// Sample is a snapshot that the bucket holds, for the owner's curl line:
	// the snapshot of the mapping shard when it is there, else the first one
	// by shard name. It is "" when no snapshot was found.
	Sample string
}

// Check reads the manifest of the bucket through the S3 API and sends a HEAD
// for each snapshot and delta that it names. It reports what is missing and
// what holds other bytes than the manifest lists, so a file that someone
// deleted or replaced by hand shows up (the upload never lists the bucket).
// It sends requests only to the bucket, never to a public address.
func Check(ctx context.Context, c *Client) (CheckReport, error) {
	var rep CheckReport
	raw, ok, err := c.Get(ctx, manifestKey)
	if err != nil {
		return rep, err
	}
	if !ok {
		return rep, fmt.Errorf("upload: the bucket has no %s", manifestKey)
	}
	m, err := publish.ParseManifest(raw)
	if err != nil {
		return rep, fmt.Errorf("upload: read the manifest of the bucket: %w", err)
	}
	rep.Seq = m.Seq
	present := map[string]bool{}
	for _, f := range listedFiles(m) {
		rep.Files++
		o, found, err := c.Head(ctx, f.Path)
		if err != nil {
			return rep, err
		}
		switch {
		case !found:
			rep.Missing = append(rep.Missing, f.Path)
			continue
		case o.SHA256 == "":
			rep.NoMetadata++
		case !strings.EqualFold(o.SHA256, f.SHA256):
			rep.WrongBytes = append(rep.WrongBytes, f.Path)
			continue
		}
		present[f.Path] = true
	}
	rep.Sample = sampleSnapshot(m, present)
	return rep, nil
}

// sampleSnapshot picks the snapshot for the curl line among those in present.
func sampleSnapshot(m feed.Manifest, present map[string]bool) string {
	names := make([]string, 0, len(m.Shards))
	for n := range m.Shards {
		names = append(names, n)
	}
	sort.Strings(names)
	if _, ok := m.Shards[feed.ShardMapping]; ok {
		names = append([]string{feed.ShardMapping}, names...)
	}
	for _, n := range names {
		if p := m.Shards[n].Snapshot.Path; present[p] {
			return p
		}
	}
	return ""
}
