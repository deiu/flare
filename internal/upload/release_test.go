package upload

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/deiu/flare/internal/fetch"
)

func TestReleaseRequestsCarryTheReleaseUserAgent(t *testing.T) {
	f := newFakeS3(t)
	c := NewClient(f.URL(), fakeBucket, Credentials{fakeAccessKeyID, fakeSecretAccessKey},
		fetch.New(fetch.Options{Retries: -1, UserAgent: "flare-release"}), func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC) })
	if _, err := PutRelease(context.Background(), c, releaseFiles()); err != nil {
		t.Fatal(err)
	}
	reqs := f.Requests()
	if len(reqs) == 0 {
		t.Fatal("no request reached the bucket")
	}
	for _, r := range reqs {
		if ua := r.Header.Get("User-Agent"); ua != "flare-release" {
			t.Errorf("%s %s carried User-Agent %q", r.Method, r.Key, ua)
		}
	}
}

func releaseFiles() []ReleaseFile {
	return []ReleaseFile{
		{Key: "Flare-0.2.0.dmg", Body: []byte("dmg bytes"), ContentType: "application/x-apple-diskimage", CacheControl: "public, max-age=31536000, immutable", Versioned: true},
		{Key: "notes/0.2.0.html", Body: []byte("<p>notes</p>"), ContentType: "text/html; charset=utf-8", CacheControl: "public, max-age=3600", Versioned: true, LengthOptional: true},
		{Key: "Flare.dmg", Body: []byte("dmg bytes"), ContentType: "application/x-apple-diskimage", CacheControl: "public, max-age=300"},
		{Key: "appcast.xml", Body: []byte("<rss/>"), ContentType: "application/xml", CacheControl: "public, max-age=300"},
	}
}

func releasePutKeys(reqs []fakeRequest) []string {
	var keys []string
	for _, r := range reqs {
		if r.Method == http.MethodPut {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

func TestPutReleaseSendsTheFilesInOrder(t *testing.T) {
	f := newFakeS3(t)
	files := releaseFiles()
	st, err := PutRelease(context.Background(), newTestClient(f), files)
	if err != nil {
		t.Fatal(err)
	}
	got := releasePutKeys(f.Requests())
	if len(got) != len(files) {
		t.Fatalf("PUT keys = %v", got)
	}
	for i, file := range files {
		if got[i] != file.Key {
			t.Fatalf("PUT %d is %s, want %s (appcast.xml must be last)", i, got[i], file.Key)
		}
		o, ok := f.Object(file.Key)
		if !ok {
			t.Fatalf("%s is not stored", file.Key)
		}
		if o.Header.Get("Content-Type") != file.ContentType || o.Header.Get("Cache-Control") != file.CacheControl {
			t.Errorf("%s has headers %v", file.Key, o.Header)
		}
	}
	if st.Sent != 4 || st.Skipped != 0 {
		t.Errorf("stats = %+v", st)
	}
}

func TestPutReleaseResumesAfterAFailure(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	files := releaseFiles()
	// Requests 1 and 2 are the HEADs of the versioned files, 3 and 4 their
	// PUTs, and 5 is the PUT of Flare.dmg.
	f.FailRequest(5, http.StatusInternalServerError)
	if _, err := PutRelease(context.Background(), c, files); err == nil {
		t.Fatal("want an error when the PUT of Flare.dmg fails")
	}
	if _, ok := f.Object("appcast.xml"); ok {
		t.Fatal("appcast.xml went up after a failure before it")
	}
	before := len(f.Requests())
	st, err := PutRelease(context.Background(), c, files)
	if err != nil {
		t.Fatal(err)
	}
	if st.Skipped != 2 || st.Sent != 2 {
		t.Errorf("stats = %+v, want 2 skipped and 2 sent", st)
	}
	keys := releasePutKeys(f.Requests()[before:])
	if len(keys) != 2 || keys[0] != "Flare.dmg" || keys[1] != "appcast.xml" {
		t.Errorf("second run PUT %v, want Flare.dmg then appcast.xml", keys)
	}
}

func TestPutReleaseNeverReplacesAVersionedFile(t *testing.T) {
	f := newFakeS3(t)
	f.Seed("Flare-0.2.0.dmg", []byte("other bytes"), http.Header{"X-Amz-Meta-Sha256": {sumHex([]byte("other bytes"))}})
	_, err := PutRelease(context.Background(), newTestClient(f), releaseFiles())
	if !errors.Is(err, ErrVersionReused) {
		t.Fatalf("err = %v, want ErrVersionReused", err)
	}
	if n := f.Count(http.MethodPut); n != 0 {
		t.Errorf("%d PUTs before the refusal", n)
	}
}

func TestPutReleaseTrustsTheETagWhenTheBucketKeepsNoMetadata(t *testing.T) {
	f := newFakeS3(t)
	f.DropMeta = true
	c := newTestClient(f)
	files := releaseFiles()
	if _, err := PutRelease(context.Background(), c, files); err != nil {
		t.Fatal(err)
	}
	st, err := PutRelease(context.Background(), c, files)
	if err != nil {
		t.Fatal(err)
	}
	if st.Skipped != 2 {
		t.Errorf("stats = %+v, want the versioned files skipped by ETag", st)
	}
}

func TestCheckPublicNeedsEachFileWithItsLength(t *testing.T) {
	files := releaseFiles()
	lengths := map[string]int{}
	missing := ""
	noLength := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path[1:]
		if key == missing {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if key != noLength {
			w.Header().Set("Content-Length", strconv.Itoa(lengths[key]))
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	cases := []struct {
		name     string
		missing  string
		noLength string
		over     map[string]int
		wantErr  bool
	}{
		{"all present", "", "", nil, false},
		{"one missing", "notes/0.2.0.html", "", nil, true},
		{"a versioned file with another length", "", "", map[string]int{"Flare-0.2.0.dmg": 3}, true},
		{"Flare.dmg with the length of the last release", "", "", map[string]int{"Flare.dmg": 12345}, false},
		{"appcast.xml with the length of the last release", "", "", map[string]int{"appcast.xml": 1}, false},
		{"the notes page with no Content-Length", "", "notes/0.2.0.html", nil, false},
		{"the notes page with another length", "", "", map[string]int{"notes/0.2.0.html": 3}, true},
		{"the .dmg with no Content-Length", "", "Flare-0.2.0.dmg", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lengths = map[string]int{}
			for _, f := range files {
				lengths[f.Key] = len(f.Body)
			}
			for k, v := range c.over {
				lengths[k] = v
			}
			missing = c.missing
			noLength = c.noLength
			err := CheckPublic(context.Background(), fetch.New(fetch.Options{Retries: -1}), srv.URL+"/", files)
			if c.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.wantErr && !errors.Is(err, ErrPublicMismatch) {
				t.Errorf("err = %v, want ErrPublicMismatch", err)
			}
		})
	}
}

func TestPutReleaseNamesWhatItSentAndWhatItSkipped(t *testing.T) {
	f := newFakeS3(t)
	c := newTestClient(f)
	files := releaseFiles()
	if _, err := PutRelease(context.Background(), c, files[:1]); err != nil {
		t.Fatal(err)
	}
	st, err := PutRelease(context.Background(), c, files)
	if err != nil {
		t.Fatal(err)
	}
	want := []ReleaseResult{{"Flare-0.2.0.dmg", true}, {"notes/0.2.0.html", false}, {"Flare.dmg", false}, {"appcast.xml", false}}
	if len(st.Files) != len(want) {
		t.Fatalf("files = %+v", st.Files)
	}
	for i, w := range want {
		if st.Files[i] != w {
			t.Errorf("file %d = %+v, want %+v", i, st.Files[i], w)
		}
	}
}
