package upload

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func TestCheckReportsWhatTheBucketHolds(t *testing.T) {
	good := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	const (
		mapping = "shards/mapping/snapshot-7.jsonl.zst"
		kev     = "shards/kev/snapshot-7.jsonl.zst"
		npm     = "shards/npm/snapshot-7.jsonl.zst"
		delta   = "shards/npm/delta-5-7.jsonl.zst"
	)
	// state is what a path holds in the bucket: absent, a SHA-256 value, or
	// none (an object with no metadata).
	const (
		absent = "absent"
		noMeta = "nometa"
	)
	cases := []struct {
		name  string
		state map[string]string
		want  CheckReport
	}{
		{"all there", map[string]string{mapping: good, kev: good, npm: good, delta: good},
			CheckReport{Seq: 7, Files: 4, Sample: mapping}},
		{"one missing", map[string]string{mapping: good, kev: good, npm: absent, delta: good},
			CheckReport{Seq: 7, Files: 4, Missing: []string{npm}, Sample: mapping}},
		{"no metadata is counted, not an error", map[string]string{mapping: noMeta, kev: good, npm: noMeta, delta: good},
			CheckReport{Seq: 7, Files: 4, NoMetadata: 2, Sample: mapping}},
		{"other bytes", map[string]string{mapping: good, kev: good, npm: other, delta: good},
			CheckReport{Seq: 7, Files: 4, WrongBytes: []string{npm}, Sample: mapping}},
		{"the sample is the mapping snapshot only when it is there", map[string]string{mapping: absent, kev: good, npm: good, delta: good},
			CheckReport{Seq: 7, Files: 4, Missing: []string{mapping}, Sample: kev}},
	}
	for _, c := range cases {
		f := newFakeS3(t)
		m := feed.Manifest{Version: 1, Seq: 7, Shards: map[string]feed.ShardInfo{
			"mapping": {Snapshot: feed.FileRef{Path: mapping, SHA256: good}},
			"kev":     {Snapshot: feed.FileRef{Path: kev, SHA256: good}},
			"npm": {Snapshot: feed.FileRef{Path: npm, SHA256: good},
				Deltas: []feed.DeltaRef{{Path: delta, SHA256: good}}},
		}}
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		env, err := feed.SignManifest(m, priv)
		if err != nil {
			t.Fatal(err)
		}
		f.Seed(manifestKey, env, http.Header{})
		for path, st := range c.state {
			hdr := http.Header{}
			if st != absent && st != noMeta {
				hdr.Set("X-Amz-Meta-Sha256", st)
			}
			if st != absent {
				f.Seed(path, []byte("x"), hdr)
			}
		}
		got, err := Check(context.Background(), newTestClient(f))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: report = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestCheckFailsWhenTheBucketHasNoManifest(t *testing.T) {
	if _, err := Check(context.Background(), newTestClient(newFakeS3(t))); err == nil {
		t.Fatal("Check of an empty bucket succeeded, want an error")
	}
}
