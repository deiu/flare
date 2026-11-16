package publish

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

// The notice comes after the manifest, so that a failure to write it can
// never keep a new manifest out (R420).
func TestPublishWritesTheNoticeAfterTheManifest(t *testing.T) {
	t.Cleanup(func() { afterManifest = nil })
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	noticeBefore := true
	afterManifest = func() error {
		_, err := os.Stat(filepath.Join(e.out, noticeName))
		noticeBefore = err == nil
		return nil
	}

	e.publish(s1, time.Hour, t0)

	if noticeBefore {
		t.Fatal("NOTICE.md was in the folder before the manifest")
	}
	got, err := os.ReadFile(filepath.Join(e.out, noticeName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, noticeText) {
		t.Fatal("NOTICE.md in the feed is not the notice of the build")
	}
}

func TestANoticeFailureDoesNotFailThePublish(t *testing.T) {
	e := newEnv(t)
	s1 := e.begin()
	e.put("a", "A-1", "one", s1)
	// A folder where the file must go makes the rename of NOTICE.md fail.
	if err := os.MkdirAll(filepath.Join(e.out, noticeName, "x"), 0o755); err != nil {
		t.Fatal(err)
	}

	m, err := Publish(e.st, e.out, s1, e.key, time.Hour, t0, false, Fields{})

	if !errors.Is(err, ErrNotice) || errors.Is(err, ErrChangelog) {
		t.Fatalf("err = %v, want ErrNotice alone", err)
	}
	if m.Seq != s1 {
		t.Fatalf("manifest seq = %d, want %d", m.Seq, s1)
	}
	e.checkDisk(m)
	if p, _ := e.st.PublishState("a"); p.LastPublishedSeq != s1 {
		t.Fatalf("publish state not saved: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(e.out, atomName)); err != nil {
		t.Fatalf("the changelog was not written: %v", err)
	}
}

// nvdNotice is the sentence that the NVD terms ask every user of the NVD
// API to show word for word, so its text is the contract here.
const nvdNotice = "This product uses the NVD API but is not endorsed or certified by the NVD."

// The app's About tab (its group "Data sources") is the short form of NOTICE.md. A source added to or
// taken from one list and not the other would show the person a list that
// the feed does not have, and a reworded NVD sentence breaks the NVD terms.
// The test is in Go, because `go test ./...` runs on every change and reads
// the Swift file as text with one pattern; the Swift side would need a path
// out of its package.
func TestTheNoticeAndTheAppNameTheSameSources(t *testing.T) {
	swift, err := os.ReadFile(filepath.Join("..", "..", "app", "Sources", "FlareKit", "Settings", "DataSources.swift"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(noticeText, []byte(nvdNotice)) || !bytes.Contains(swift, []byte(`"`+nvdNotice+`"`)) {
		t.Fatal("NOTICE.md or DataSources.swift does not have the NVD sentence word for word")
	}
	var app []string
	for _, m := range regexp.MustCompile(`(?m)^\s*name: "([^"]+)"`).FindAllSubmatch(swift, -1) {
		app = append(app, string(m[1]))
	}
	var notice []string
	for _, m := range regexp.MustCompile(`(?m)^### (.+)$`).FindAllSubmatch(noticeText, -1) {
		notice = append(notice, string(m[1]))
	}
	if len(notice) == 0 {
		t.Fatal("NOTICE.md names no source")
	}
	if !slices.Equal(app, notice) {
		t.Fatalf("the app lists %q,\nNOTICE.md lists %q;\nwant the same sources in the same order", app, notice)
	}
}
