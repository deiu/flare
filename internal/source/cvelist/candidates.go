package cvelist

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

type vendorProduct struct{ vendor, product string }

// Candidates scans the cached baseline zip and writes vendor, product and the
// number of CVE records for each CNA vendor and product pair whose vendor or
// product contains query (case-insensitive). Lines are tab separated and
// sorted by count, highest first.
func Candidates(baselinePath, query string, w io.Writer) error {
	zr, err := zip.OpenReader(baselinePath)
	if err != nil {
		return fmt.Errorf("open baseline: %w", err)
	}
	defer zr.Close()
	query = strings.ToLower(query)
	counts := map[vendorProduct]int{}
	for _, f := range zr.File {
		base := path.Base(f.Name)
		if f.FileInfo().IsDir() || !strings.HasSuffix(base, ".json") || !strings.HasPrefix(base, "CVE-") {
			continue
		}
		pairs, err := readPairs(f)
		if err != nil {
			return err
		}
		seen := map[vendorProduct]bool{}
		for _, p := range pairs {
			if seen[p] {
				continue
			}
			seen[p] = true
			if strings.Contains(strings.ToLower(p.vendor), query) || strings.Contains(strings.ToLower(p.product), query) {
				counts[p]++
			}
		}
	}
	keys := make([]vendorProduct, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b vendorProduct) int {
		if c := counts[b] - counts[a]; c != 0 {
			return c
		}
		if c := strings.Compare(a.vendor, b.vendor); c != 0 {
			return c
		}
		return strings.Compare(a.product, b.product)
	})
	for _, k := range keys {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%d\n", k.vendor, k.product, counts[k]); err != nil {
			return err
		}
	}
	return nil
}

// readPairs returns the CNA vendor and product pairs of one record. A record
// that is not valid JSON gives no pairs; a damaged archive entry is an error.
func readPairs(f *zip.File) ([]vendorProduct, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("zip entry %s: %w", f.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("zip entry %s: %w", f.Name, err)
	}
	var rec struct {
		Containers struct {
			CNA struct {
				Affected []struct {
					Vendor  string `json:"vendor"`
					Product string `json:"product"`
				} `json:"affected"`
			} `json:"cna"`
		} `json:"containers"`
	}
	if json.Unmarshal(b, &rec) != nil {
		return nil, nil
	}
	var out []vendorProduct
	for _, a := range rec.Containers.CNA.Affected {
		out = append(out, vendorProduct{a.Vendor, a.Product})
	}
	return out, nil
}
