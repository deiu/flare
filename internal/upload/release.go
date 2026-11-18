package upload

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/deiu/flare/internal/fetch"
)

var (
	// ErrVersionReused means a versioned file of the release is already in
	// the bucket with other bytes. A published version never changes, so the
	// upload stops before any PUT (R680).
	ErrVersionReused = errors.New("upload: a versioned release file in the bucket has other bytes")
	// ErrPublicMismatch means a public address of the release does not answer
	// as the upload said it would (R680).
	ErrPublicMismatch = errors.New("upload: a public release address does not answer as expected")
)

// ReleaseFile is one file of a release. Versioned files (the .dmg and the
// notes of one version) never change after they go up; the others are
// replaced by each release.
type ReleaseFile struct {
	Key          string
	Body         []byte
	ContentType  string
	CacheControl string
	Versioned    bool
	// LengthOptional says that a public answer with no Content-Length is
	// fine for this file (a header that is there must still match). The
	// notes page is HTML, and Cloudflare may stream HTML with no length, which
	// would fail a good upload (final review M8).
	LengthOptional bool
}

// ReleaseStats counts what PutRelease did.
type ReleaseStats struct {
	Sent, Skipped int
	Bytes         int64
	// Files lists each file that was handled, in order, so that a caller can
	// say what is in the bucket after a failure.
	Files []ReleaseResult
}

// ReleaseResult says whether one file was sent or skipped (the bucket
// already held the same bytes).
type ReleaseResult struct {
	Key     string
	Skipped bool
}

// PutRelease sends the files of a release in the order given, which the
// caller sets so that appcast.xml is last: an app that reads the appcast must
// find every file that it names (spec 6, step 8). A HEAD for each versioned
// file comes first, before any PUT, so a version that exists with other bytes
// stops the upload with nothing changed, and one with the same bytes is
// skipped, which is what makes a rerun after a failure safe (R680). It stops
// at the first error.
func PutRelease(ctx context.Context, c *Client, files []ReleaseFile) (ReleaseStats, error) {
	var st ReleaseStats
	skip := make([]bool, len(files))
	for i, f := range files {
		if !f.Versioned {
			continue
		}
		o, found, err := c.Head(ctx, f.Key)
		if err != nil {
			return st, err
		}
		if !found {
			continue
		}
		if !sameBytes(o, f.Body, sumHex(f.Body)) {
			return st, fmt.Errorf("%w: %s", ErrVersionReused, f.Key)
		}
		skip[i] = true
	}
	for i, f := range files {
		if skip[i] {
			st.Skipped++
			st.Files = append(st.Files, ReleaseResult{f.Key, true})
			continue
		}
		hdr := http.Header{}
		hdr.Set("Content-Type", f.ContentType)
		hdr.Set("Cache-Control", f.CacheControl)
		if err := c.Put(ctx, f.Key, f.Body, sumHex(f.Body), hdr); err != nil {
			return st, err
		}
		st.Sent++
		st.Files = append(st.Files, ReleaseResult{f.Key, false})
		st.Bytes += int64(len(f.Body))
	}
	return st, nil
}

// CheckPublic sends a HEAD to each public address (base + key) after the
// upload. A versioned file must answer 200 with the length that was sent. The
// other files need 200 only: the edge may serve the copy of the last release
// for up to 5 minutes, so a length check would fail a good upload (R680).
func CheckPublic(ctx context.Context, f *fetch.Client, base string, files []ReleaseFile) error {
	for _, file := range files {
		resp, err := f.Send(ctx, http.MethodHead, base+file.Key, nil, nil)
		var se *fetch.StatusError
		if errors.As(err, &se) {
			return fmt.Errorf("%w: %s answered %d", ErrPublicMismatch, file.Key, se.Code)
		}
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.Status != http.StatusOK {
			return fmt.Errorf("%w: %s answered %d", ErrPublicMismatch, file.Key, resp.Status)
		}
		if !file.Versioned {
			continue
		}
		raw := strings.TrimSpace(resp.Header.Get("Content-Length"))
		if raw == "" && file.LengthOptional {
			continue
		}
		n, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil || n != int64(len(file.Body)) {
			return fmt.Errorf("%w: %s has another length than the file that was sent", ErrPublicMismatch, file.Key)
		}
	}
	return nil
}
