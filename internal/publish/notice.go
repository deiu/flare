package publish

import (
	_ "embed"
	"errors"
	"io"
)

// noticeName is the file of the source licenses in the feed folder (R420).
const noticeName = "NOTICE.md"

// noticeText is the notice that the sources of the feed require: each
// source, its license, its credit line and the license of each shard. It is
// in the binary, so that the feed carries the notice of the build that made
// it and no file outside the repo can change it. The app's About tab (its group "Data sources") shows
// the same list in short form; a test in notice_test.go keeps the names of
// both lists the same.
//
//go:embed NOTICE.md
var noticeText []byte

// ErrNotice wraps a failure to write NOTICE.md. The publish is complete when
// Publish returns it, as with ErrChangelog: the notice is for people, the
// next run writes it again, and it must never stop a feed (R420).
var ErrNotice = errors.New("publish: NOTICE.md not written")

// writeNotice writes NOTICE.md to outDir. Like changes.atom, it is not in the
// signed manifest: the engine never reads it, and a reader who wants to know
// the licenses needs no key. There is no syncDir after the rename, as for
// changes.atom: the next run writes the same bytes again.
func writeNotice(outDir string) error {
	_, err := writeFile(outDir, noticeName, func(w io.Writer) (bool, error) {
		_, err := w.Write(noticeText)
		return true, err
	})
	return err
}
