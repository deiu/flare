package config

import (
	"errors"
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
	if cfg.ManifestValidFor != 48*time.Hour || cfg.NextKey != "" || cfg.MovedTo != "" {
		t.Errorf("feed fields = %v, %q, %q; want 48h and no key and no move", cfg.ManifestValidFor, cfg.NextKey, cfg.MovedTo)
	}
	wantEco := []string{"npm", "PyPI", "Go", "crates.io", "Maven", "RubyGems", "Packagist", "VSCode", "Debian", "Ubuntu", "Alpine"}
	if !reflect.DeepEqual(cfg.OSVEcosystems, wantEco) {
		t.Errorf("OSVEcosystems = %v", cfg.OSVEcosystems)
	}
	wantEOL := []string{"nodejs", "python", "go", "debian", "ubuntu", "alpine"}
	if !reflect.DeepEqual(cfg.EOLProducts, wantEOL) {
		t.Errorf("EOLProducts = %v", cfg.EOLProducts)
	}
	if cfg.NVD != (NVDConfig{Enabled: true, APIKeyEnv: "FLARE_NVD_API_KEY", MaxLookupsPerRun: 200}) {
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
		GitHubAPI:          "https://api.github.com",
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

func TestConfigChecksTheFeedFields(t *testing.T) {
	cases := []struct {
		name, body string
		ok         bool
	}{
		{"valid for zero", "manifest_valid_for: 0s\n", false},
		{"valid for negative", "manifest_valid_for: -1h\n", false},
		{"valid for one hour", "manifest_valid_for: 1h\n", true},
		{"moved to https", "moved_to: https://feed.example.test/flare/\n", true},
		{"moved to http with a port", "moved_to: http://127.0.0.1:8788/\n", true},
		{"moved to empty", "moved_to: \"\"\n", true},
		{"moved to a path", "moved_to: /var/feed\n", false},
		{"moved to a file URL", "moved_to: file:///var/feed\n", false},
		{"moved to a relative URL", "moved_to: feed.example.test/flare\n", false},
		{"moved to no host", "moved_to: https:///flare\n", false},
		{"moved to a user", "moved_to: https://user:pw@feed.example.test/\n", false},
		{"moved to a query", "moved_to: https://feed.example.test/?a=1\n", false},
		{"moved to an empty query", "moved_to: https://feed.example.test/?\n", false},
		{"moved to a fragment", "moved_to: https://feed.example.test/#x\n", false},
		{"moved to an empty fragment", "moved_to: https://feed.example.test/#\n", false},
	}
	for _, c := range cases {
		_, err := Load(writeYAML(t, c.body))
		switch {
		case c.ok && err != nil:
			t.Errorf("%s: %v, want it accepted", c.name, err)
		case !c.ok && !errors.Is(err, ErrFeedField):
			t.Errorf("%s: err = %v, want ErrFeedField", c.name, err)
		}
	}
}

func TestNextKeyPathExpandsTilde(t *testing.T) {
	cfg, err := Load(writeYAML(t, "next_key: ~/keys/next.pub\n"))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if cfg.NextKey != filepath.Join(home, "keys", "next.pub") {
		t.Errorf("NextKey = %q", cfg.NextKey)
	}
}

func TestAppsFilePathExpandsTilde(t *testing.T) {
	cfg, err := Load(writeYAML(t, "apps_file: ~/apps.yaml\n"))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if cfg.AppsFile != filepath.Join(home, "apps.yaml") {
		t.Errorf("AppsFile = %q", cfg.AppsFile)
	}
}

func TestLegacySignalsIsTrueUnlessTheFileSaysFalse(t *testing.T) {
	rows := []struct {
		name string
		body string
		want bool
	}{
		{"no key keeps the old shard", "", true},
		{"true", "legacy_signals: true\n", true},
		{"false ends the old shard", "legacy_signals: false\n", false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			cfg, err := Load(writeYAML(t, r.body))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.LegacySignals != r.want {
				t.Errorf("LegacySignals = %v, want %v", cfg.LegacySignals, r.want)
			}
		})
	}
}

func TestConfigChecksTheUploadBlock(t *testing.T) {
	const ok = "  enabled: true\n  account_id: abc123\n  bucket: flare-feed\n"
	cases := []struct {
		name    string
		block   string
		refused bool // false: the config must load
	}{
		{"a disabled block with empty values loads", "  enabled: false\n  bucket: \"\"\n  endpoint: ftp://x\n  delete_grace: 1h\n", false},
		{"a disabled block with an empty credentials file loads", "  enabled: false\n  credentials_file: \"\"\n", false},
		{"a bucket of 63 characters is allowed", "  enabled: true\n  account_id: a\n  bucket: " + strings.Repeat("a", 63) + "\n", false},
		{"an endpoint with a trailing slash is allowed", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test/\n", false},
		{"an account id of one DNS label is allowed", "  enabled: true\n  account_id: a1b2-c3\n  bucket: flare-feed\n", false},
		{"an endpoint with a user name is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://user:pw@s3.example.test\n", true},
		{"an endpoint with a query is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test?a=b\n", true},
		{"an endpoint with an empty query is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test?\n", true},
		{"an endpoint with an empty fragment is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test#\n", true},
		{"an endpoint with a fragment is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test/#x\n", true},
		{"an endpoint with a path is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test/prefix\n", true},
		{"a public URL with a user name is refused", ok + "  public_url: https://user:pw@feed.example.test/\n", true},
		{"a public URL with a query is refused", ok + "  public_url: https://feed.example.test/?a=b\n", true},
		{"a public URL with a fragment is refused", ok + "  public_url: https://feed.example.test/#x\n", true},
		{"an account id that moves the host is refused", "  enabled: true\n  account_id: abc@evil.example/x\n  bucket: flare-feed\n", true},
		{"an account id with a capital letter is refused", "  enabled: true\n  account_id: aBc\n  bucket: flare-feed\n", true},
		{"an account id with a dot is refused", "  enabled: true\n  account_id: a.b\n  bucket: flare-feed\n", true},
		{"an empty credentials file is refused", ok + "  credentials_file: \"\"\n", true},
		{"an enabled block with the account and the bucket loads", ok, false},
		{"loopback http is allowed (127.0.0.1)", "  enabled: true\n  bucket: flare-feed\n  endpoint: http://127.0.0.1:9000\n", false},
		{"loopback http is allowed (localhost)", "  enabled: true\n  bucket: flare-feed\n  endpoint: http://localhost:9000\n", false},
		{"loopback http is allowed (::1)", "  enabled: true\n  bucket: flare-feed\n  endpoint: http://[::1]:9000\n", false},
		{"an endpoint makes the account id optional", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://s3.example.test\n", false},
		{"a delete grace of 25 hours is allowed", ok + "  delete_grace: 25h\n", false},
		{"a public URL with https and a host is allowed", ok + "  public_url: https://feed.example.test/\n", false},
		{"a bucket of 3 characters is allowed", "  enabled: true\n  account_id: a\n  bucket: a1b\n", false},
		{"no bucket is refused", "  enabled: true\n  account_id: a\n", true},
		{"a bucket of 2 characters is refused", "  enabled: true\n  account_id: a\n  bucket: ab\n", true},
		{"a bucket of 64 characters is refused", "  enabled: true\n  account_id: a\n  bucket: " + strings.Repeat("a", 64) + "\n", true},
		{"a bucket with a capital letter is refused", "  enabled: true\n  account_id: a\n  bucket: Flare-feed\n", true},
		{"a bucket with an underscore is refused", "  enabled: true\n  account_id: a\n  bucket: flare_feed\n", true},
		{"a bucket that starts with a hyphen is refused", "  enabled: true\n  account_id: a\n  bucket: -flare\n", true},
		{"a bucket that ends with a hyphen is refused", "  enabled: true\n  account_id: a\n  bucket: flare-\n", true},
		{"no account id and no endpoint is refused", "  enabled: true\n  bucket: flare-feed\n", true},
		{"plain http to another host is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: http://s3.example.test\n", true},
		{"an endpoint that is not http or https is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: ftp://s3.example.test\n", true},
		{"an endpoint with no host is refused", "  enabled: true\n  bucket: flare-feed\n  endpoint: https://\n", true},
		{"a public URL with plain http is refused", ok + "  public_url: http://feed.example.test/\n", true},
		{"a public URL with no host is refused", ok + "  public_url: https://\n", true},
		{"a delete grace of 24 hours is refused", ok + "  delete_grace: 24h\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(writeYAML(t, "upload:\n"+c.block))
			if !c.refused {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrUploadField) {
				t.Fatalf("err = %v, want ErrUploadField", err)
			}
		})
	}
}

func TestUploadDefaultsAndTheCredentialsPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(writeYAML(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	wantFile := filepath.Join(home, "Library", "Application Support", "flare-pipeline", "r2.credentials")
	if cfg.Upload.Enabled || cfg.Upload.CredentialsFile != wantFile || cfg.Upload.DeleteGrace != 48*time.Hour {
		t.Errorf("Upload = %+v, want off, %q and 48h", cfg.Upload, wantFile)
	}
	cfg, err = Load(writeYAML(t, "upload:\n  credentials_file: ~/keys/r2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Upload.CredentialsFile != filepath.Join(home, "keys", "r2") {
		t.Errorf("CredentialsFile = %q, want ~ expanded", cfg.Upload.CredentialsFile)
	}
}

func TestUploadEndpointFallsBackToTheR2AddressOfTheAccount(t *testing.T) {
	cases := []struct {
		name string
		cfg  UploadConfig
		want string
	}{
		{"an own endpoint wins", UploadConfig{AccountID: "abc", Endpoint: "http://127.0.0.1:9000"}, "http://127.0.0.1:9000"},
		{"a trailing slash of the endpoint is dropped", UploadConfig{Endpoint: "https://s3.example.test/"}, "https://s3.example.test"},
		{"no endpoint uses the account", UploadConfig{AccountID: "abc"}, "https://abc.r2.cloudflarestorage.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.UploadEndpoint(); got != c.want {
				t.Errorf("UploadEndpoint() = %q, want %q", got, c.want)
			}
		})
	}
}

// The Docker config goes into the owner's running image, so a bad key in it
// would stop the hourly run there.
func TestDockerConfigLoads(t *testing.T) {
	cfg, err := Load("../../deploy/docker/pipeline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Upload.Enabled || !cfg.LegacySignals {
		t.Errorf("Upload.Enabled = %v, LegacySignals = %v; want false and true", cfg.Upload.Enabled, cfg.LegacySignals)
	}
}
