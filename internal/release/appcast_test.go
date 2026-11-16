package release

import (
	"bytes"
	"encoding/xml"
	"flag"
	"os"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func testConfig() Config {
	return Config{FeedURL: "https://downloads.example/appcast.xml", PublicURL: "https://downloads.example/",
		Bucket: "b", AccountID: "a", TeamID: team, MinimumSystemVersion: "15.0"}
}

// The appcast is the contract with Sparkle, so its bytes are golden.
func TestTheAppcastIsWhatSparkleReads(t *testing.T) {
	r1 := rel("0.1.0", 10, "certA", "keyA")
	r1.Length = 1234
	r1.MinimumSystemVersion = "15.0"
	r2 := rel("0.2.0", 20, "certA", "keyA")
	r2.Length = 5678
	r2.MinimumSystemVersion = "15.0"
	r2.Notes = []string{"First note", "Second note"}
	got, err := Appcast(testConfig(), []Release{r1, r2})
	if err != nil {
		t.Fatal(err)
	}
	const golden = "testdata/appcast.xml"
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the appcast differs from %s:\n%s", golden, got)
	}

	var doc struct {
		Items []struct {
			Title string `xml:"title"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 2 || doc.Items[0].Title != "Flare 0.2.0" {
		t.Fatalf("items = %+v", doc.Items)
	}
}
