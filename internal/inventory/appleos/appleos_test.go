package appleos

import (
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func byName(comps []inventory.Component) map[string]inventory.Component {
	out := map[string]inventory.Component{}
	for _, c := range comps {
		out[c.Name] = c
	}
	return out
}

func TestScanReadsMacOSAndSafariVersions(t *testing.T) {
	res, err := Scan("testdata/mac")
	if err != nil {
		t.Fatal(err)
	}
	got := byName(res.Components)
	m := got["macOS"]
	if m.Version != "15.5" || m.Kind != inventory.KindOS || m.Ecosystem != "Flare:apple-os" {
		t.Errorf("wrong macOS component: %+v", m)
	}
	s := got["Safari"]
	if s.Version != "18.5" || s.Kind != inventory.KindOS || s.Ecosystem != "Flare:apple-os" {
		t.Errorf("wrong Safari component: %+v", s)
	}
	if !s.Exposure.Exposed || s.Exposure.Reason != "opens internet content" {
		t.Errorf("Safari must be exposed: %+v", s.Exposure)
	}
	if m.Exposure.Exposed {
		t.Error("macOS itself has no fixed exposure")
	}
	if len(res.Inputs) != 2 || res.Inputs[0].Fingerprint == "" {
		t.Errorf("inputs: %+v", res.Inputs)
	}
}

func TestScanKeepsThePlainVersionOnARapidSecurityResponse(t *testing.T) {
	res, err := Scan("testdata/rsr")
	if err != nil {
		t.Fatal(err)
	}
	if got := byName(res.Components)["macOS"].Version; got != "15.5" {
		t.Errorf("want 15.5, got %q", got)
	}
}

func TestScanWithoutSafariGivesOnlyMacOS(t *testing.T) {
	res, err := Scan("testdata/nosafari")
	if err != nil || len(res.Errors) != 0 || len(res.Components) != 1 || res.Components[0].Name != "macOS" {
		t.Errorf("got %+v, %v", res, err)
	}
}

func TestScanReportsAMalformedPlistAndKeepsTheOtherComponent(t *testing.T) {
	res, err := Scan("testdata/broken")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 1 || len(res.Components) != 1 || res.Components[0].Name != "macOS" {
		t.Errorf("got %+v", res)
	}
}

func TestScanOfAnEmptyRootIsEmpty(t *testing.T) {
	res, err := Scan(t.TempDir())
	if err != nil || len(res.Components)+len(res.Errors) != 0 {
		t.Errorf("got %+v, %v", res, err)
	}
}
