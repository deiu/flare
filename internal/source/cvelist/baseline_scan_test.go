package cvelist

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/mapping"
)

// TestBaselinePlatformScan converts every record of a cached CVE baseline
// with the repository mapping and writes one line per record that matches a
// mapped product: the CVE ID, the number of affected entries the platform
// filter skipped, and the kept product IDs. Run it twice (before and after a
// change to the filter) and compare the two files to measure the change.
//
//	FLARE_BASELINE=~/Library/Caches/flare-pipeline/cvelist/baseline.zip \
//	FLARE_SCAN_OUT=/tmp/scan.tsv go test -run TestBaselinePlatformScan ./internal/source/cvelist
func TestBaselinePlatformScan(t *testing.T) {
	baseline, out := os.Getenv("FLARE_BASELINE"), os.Getenv("FLARE_SCAN_OUT")
	if baseline == "" || out == "" {
		t.Skip("set FLARE_BASELINE and FLARE_SCAN_OUT to scan a cached CVE baseline")
	}
	m, err := mapping.Load(filepath.Join("..", "..", "..", "mapping", "products.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(baseline)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	var records, kept, skipped int
	for _, zf := range zr.File {
		if !isRecordEntry(zf) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		res, err := Convert(b, m, nil)
		if err != nil {
			continue
		}
		var ids []string
		for _, r := range res.Records {
			for _, a := range r.Affected {
				ids = append(ids, a.Package)
			}
		}
		if len(ids) == 0 && res.PlatformSkipped == 0 {
			continue
		}
		slices.Sort(ids)
		records++
		if len(ids) > 0 {
			kept++
		}
		skipped += res.PlatformSkipped
		fmt.Fprintf(w, "%s\t%d\t%s\n", res.CVE, res.PlatformSkipped, strings.Join(ids, ","))
	}
	t.Logf("matched records %d, with a kept product %d, skipped entries %d (%s)", records, kept, skipped, filepath.Base(baseline))
}
