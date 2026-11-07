package store

import (
	"testing"
	"time"
)

func TestSetUnlistedMarksAndClears(t *testing.T) {
	s := openTemp(t)
	for _, p := range []string{"a", "b", "c"} {
		if err := s.AddUploadedFile(UploadedFile{Path: p, SHA256: "h" + p, Size: 1, UploadedAt: time.UnixMilli(10)}); err != nil {
			t.Fatal(err)
		}
	}
	t1, t2, t3 := time.UnixMilli(1000), time.UnixMilli(2000), time.UnixMilli(3000)
	if err := s.SetUnlisted(map[string]bool{"a": true}, t1); err != nil {
		t.Fatal(err)
	}
	// "b" and "c" left the manifest at t1. A later call must keep that time.
	if err := s.SetUnlisted(map[string]bool{"a": true}, t2); err != nil {
		t.Fatal(err)
	}
	got, err := s.UploadedFiles()
	if err != nil {
		t.Fatal(err)
	}
	if !got["a"].UnlistedAt.IsZero() || !got["b"].UnlistedAt.Equal(t1) || !got["c"].UnlistedAt.Equal(t1) {
		t.Fatalf("unlisted = a:%v b:%v c:%v; want zero, %v, %v", got["a"].UnlistedAt, got["b"].UnlistedAt, got["c"].UnlistedAt, t1, t1)
	}
	// "b" comes back; "c" stays out.
	if err := s.SetUnlisted(map[string]bool{"a": true, "b": true}, t3); err != nil {
		t.Fatal(err)
	}
	got, _ = s.UploadedFiles()
	if !got["b"].UnlistedAt.IsZero() || !got["c"].UnlistedAt.Equal(t1) {
		t.Fatalf("after return: b:%v c:%v; want zero and %v", got["b"].UnlistedAt, got["c"].UnlistedAt, t1)
	}
}

func TestUploadedFilesAreKeptByPathAndDeleted(t *testing.T) {
	s := openTemp(t)
	f := UploadedFile{Path: "shards/npm/snapshot-1.jsonl.zst", SHA256: "aa", Size: 7, UploadedAt: time.UnixMilli(5)}
	if err := s.AddUploadedFile(f); err != nil {
		t.Fatal(err)
	}
	f.SHA256 = "bb"
	if err := s.AddUploadedFile(f); err != nil {
		t.Fatal(err)
	}
	got, err := s.UploadedFiles()
	if err != nil || len(got) != 1 || got[f.Path].SHA256 != "bb" || got[f.Path].Size != 7 || !got[f.Path].UploadedAt.Equal(time.UnixMilli(5)) {
		t.Fatalf("UploadedFiles = %+v, %v; want one row with the last write", got, err)
	}
	if err := s.DeleteUploadedFile(f.Path); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UploadedFiles(); len(got) != 0 {
		t.Fatalf("after delete: %+v", got)
	}
}

func TestUploadStateIsOneRowThatIsReplaced(t *testing.T) {
	s := openTemp(t)
	if _, ok, err := s.UploadState(); ok || err != nil {
		t.Fatalf("empty store: ok=%v err=%v; want no state", ok, err)
	}
	u := UploadState{ManifestSeq: 3, ManifestSHA256: "m3", AtomSHA256: "a3", UploadedAt: time.UnixMilli(30)}
	if err := s.SetUploadState(u); err != nil {
		t.Fatal(err)
	}
	u2 := UploadState{ManifestSeq: 4, ManifestSHA256: "m4", UploadedAt: time.UnixMilli(40)}
	if err := s.SetUploadState(u2); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.UploadState()
	if err != nil || !ok || !got.UploadedAt.Equal(u2.UploadedAt) || got.ManifestSeq != 4 || got.ManifestSHA256 != "m4" || got.AtomSHA256 != "" {
		t.Fatalf("UploadState = %+v, %v, %v; want %+v", got, ok, err, u2)
	}
}
