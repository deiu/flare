package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMappingCandidatesWithoutBaseline(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "pipeline.yaml")
	if err := os.WriteFile(cfg, []byte("cache_dir: "+filepath.Join(dir, "cache")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	if code := mappingCandidates(cfg, "chrome", &out, &errw); code != 1 {
		t.Fatalf("exit code %d", code)
	}
	if want := "no cached CVE baseline; run a full cvelist sync first\n"; errw.String() != want || out.Len() != 0 {
		t.Fatalf("stderr %q stdout %q", errw.String(), out.String())
	}
}

func TestMappingCandidatesNeedsQuery(t *testing.T) {
	var out, errw bytes.Buffer
	if code := mappingCandidates("x.yaml", "", &out, &errw); code != 2 {
		t.Fatalf("exit code %d", code)
	}
}
