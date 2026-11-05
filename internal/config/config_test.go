package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDefaultWorkers(t *testing.T) {
	cases := map[int]int{1: 1, 2: 1, 8: 4, 16: 4, 6: 3}
	for cpu, want := range cases {
		if got := DefaultWorkers(cpu); got != want {
			t.Errorf("DefaultWorkers(%d) = %d, want %d", cpu, got, want)
		}
	}
}

func writeYAML(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pipeline.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(writeYAML(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	support := filepath.Join(home, "Library", "Application Support", "flare-pipeline")
	if cfg.CacheDir != filepath.Join(home, "Library", "Caches", "flare-pipeline") {
		t.Errorf("CacheDir = %q", cfg.CacheDir)
	}
	if cfg.OutDir != filepath.Join(support, "feed") {
		t.Errorf("OutDir = %q", cfg.OutDir)
	}
	if cfg.DBPath != filepath.Join(support, "pipeline.db") {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.SigningKey != filepath.Join(support, "feed.key") {
		t.Errorf("SigningKey = %q", cfg.SigningKey)
	}
	if cfg.HTTPConcurrency != 8 {
		t.Errorf("HTTPConcurrency = %d", cfg.HTTPConcurrency)
	}
	if cfg.Workers != DefaultWorkers(runtime.NumCPU()) {
		t.Errorf("Workers = %d", cfg.Workers)
	}
	if cfg.DeltaRetention != 168*time.Hour {
		t.Errorf("DeltaRetention = %v", cfg.DeltaRetention)
	}
	wantEco := []string{"npm", "PyPI", "Go", "crates.io", "Maven", "RubyGems", "Packagist", "VSCode", "Debian", "Ubuntu", "Alpine"}
	if !reflect.DeepEqual(cfg.OSVEcosystems, wantEco) {
		t.Errorf("OSVEcosystems = %v", cfg.OSVEcosystems)
	}
	wantEOL := []string{"nodejs", "python", "go", "debian", "ubuntu", "alpine"}
	if !reflect.DeepEqual(cfg.EOLProducts, wantEOL) {
		t.Errorf("EOLProducts = %v", cfg.EOLProducts)
	}
	if cfg.NVD != (NVDConfig{Enabled: false, APIKeyEnv: "FLARE_NVD_API_KEY", MaxLookupsPerRun: 200}) {
		t.Errorf("NVD = %+v", cfg.NVD)
	}
	wantSrc := SourceURLs{
		OSV:                "https://storage.googleapis.com/osv-vulnerabilities",
		CVEListReleasesAPI: "https://api.github.com/repos/CVEProject/cvelistV5/releases",
		KEV:                "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json",
		EPSS:               "https://epss.empiricalsecurity.com/epss_scores-current.csv.gz",
		SOFAMacOS:          "https://sofafeed.macadmins.io/v2/macos_data_feed.json",
		SOFASafari:         "https://sofafeed.macadmins.io/v2/safari_data_feed.json",
		HomebrewGit:        "https://github.com/Homebrew/advisory-database.git",
		NodeSecurityGit:    "https://github.com/nodejs/security-wg.git",
		NodeDistIndex:      "https://nodejs.org/dist/index.json",
		EOL:                "https://endoflife.date/api/v1/products",
		NVD:                "https://services.nvd.nist.gov/rest/json/cves/2.0",
		ChromeReleases:     "https://chromereleases.googleblog.com/feeds/posts/default?max-results=100",
	}
	if cfg.Sources != wantSrc {
		t.Errorf("Sources = %+v", cfg.Sources)
	}
}

func TestLoadWorkersZeroMeansDefault(t *testing.T) {
	cfg, err := Load(writeYAML(t, "workers: 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workers != DefaultWorkers(runtime.NumCPU()) {
		t.Errorf("Workers = %d", cfg.Workers)
	}
}

func TestLoadOverridesAndTilde(t *testing.T) {
	cfg, err := Load(writeYAML(t, "out_dir: ~/x/feed\nworkers: 3\nnvd:\n  enabled: true\nsources:\n  kev: http://example.test/kev\n"))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if cfg.OutDir != filepath.Join(home, "x", "feed") {
		t.Errorf("OutDir = %q", cfg.OutDir)
	}
	if cfg.Workers != 3 || !cfg.NVD.Enabled || cfg.NVD.MaxLookupsPerRun != 200 {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Sources.KEV != "http://example.test/kev" || cfg.Sources.EPSS == "" {
		t.Errorf("Sources = %+v", cfg.Sources)
	}
}

func TestExampleFileMatchesDefaults(t *testing.T) {
	got, err := Load("../../pipeline.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := Load(writeYAML(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("example differs from defaults:\n got %+v\nwant %+v", got, want)
	}
}

func TestLoadRejectsOutOfRange(t *testing.T) {
	cases := map[string]string{
		"delta_retention: 0s\n":             "delta_retention",
		"delta_retention: -1h\n":            "delta_retention",
		"http_concurrency: 0\n":             "http_concurrency",
		"http_concurrency: 9\n":             "http_concurrency",
		"workers: -1\n":                     "workers",
		"nvd:\n  max_lookups_per_run: -1\n": "max_lookups_per_run",
	}
	for body, want := range cases {
		_, err := Load(writeYAML(t, body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want one naming %s", body, err, want)
		}
	}
}

func TestLoadAcceptsBounds(t *testing.T) {
	for _, body := range []string{"http_concurrency: 1\n", "http_concurrency: 8\n", "workers: 0\n", "nvd:\n  max_lookups_per_run: 0\n", "delta_retention: 1h\n"} {
		if _, err := Load(writeYAML(t, body)); err != nil {
			t.Errorf("%q: %v", body, err)
		}
	}
}
