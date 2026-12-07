// Package config loads the flare-pipeline configuration.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrFeedField marks a refused manifest_valid_for, next_key or moved_to.
var ErrFeedField = errors.New("invalid feed field")

// ErrUploadField marks a refused key of the upload block.
var ErrUploadField = errors.New("invalid upload field")

// accountLabel is one DNS label, because the account ID becomes part of the
// host of the R2 address.
var accountLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NVDConfig controls NVD lookups.
type NVDConfig struct {
	Enabled          bool   `yaml:"enabled"`
	APIKeyEnv        string `yaml:"api_key_env"`
	MaxLookupsPerRun int    `yaml:"max_lookups_per_run"`
}

// UploadConfig is the R2 upload (spec 5.13). It holds only the path of the
// credentials file, never a key (R389).
type UploadConfig struct {
	Enabled   bool   `yaml:"enabled"`
	AccountID string `yaml:"account_id"`
	Bucket    string `yaml:"bucket"`
	// Endpoint is empty for https://<account_id>.r2.cloudflarestorage.com.
	// The tests point it at a fake S3 server on a loopback address.
	Endpoint string `yaml:"endpoint"`
	// PublicURL is printed by "upload --check" and never requested, so the
	// upload sends requests only to the endpoint.
	PublicURL       string `yaml:"public_url"`
	CredentialsFile string `yaml:"credentials_file"`
	// DeleteGrace is how long a file stays in the bucket after the uploaded
	// manifest stops naming it (spec 5.10).
	DeleteGrace time.Duration `yaml:"delete_grace"`
}

// UploadEndpoint returns Endpoint without a trailing slash, or the R2 address
// of AccountID. The client builds <endpoint>/<bucket>/<key>, so a slash here
// would give a double slash in the signed path.
func (c UploadConfig) UploadEndpoint() string {
	if c.Endpoint != "" {
		return strings.TrimSuffix(c.Endpoint, "/")
	}
	return "https://" + c.AccountID + ".r2.cloudflarestorage.com"
}

// minDeleteGrace must cover the manifest cache time, the one day of
// stale-if-error and the longest engine sync (spec 5.10).
const minDeleteGrace = 25 * time.Hour

// bucketName is the S3 rule: 3 to 63 of a-z, 0-9 and "-", with a letter or
// digit at both ends.
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

// SourceURLs holds every outbound source the pipeline may contact.
type SourceURLs struct {
	OSV                string `yaml:"osv"`
	CVEListReleasesAPI string `yaml:"cve_list_releases_api"`
	KEV                string `yaml:"kev"`
	EPSS               string `yaml:"epss"`
	SOFAMacOS          string `yaml:"sofa_macos"`
	SOFASafari         string `yaml:"sofa_safari"`
	HomebrewGit        string `yaml:"homebrew_git"`
	NodeSecurityGit    string `yaml:"node_security_git"`
	NodeDistIndex      string `yaml:"node_dist_index"`
	EOL                string `yaml:"eol"`
	NVD                string `yaml:"nvd"`
	ChromeReleases     string `yaml:"chrome_releases"`
	// GitHubAPI is the base URL of the GitHub API for the release dates of
	// the products with a releases key in the mapping.
	GitHubAPI string `yaml:"github_api"`
}

// Config is the full pipeline configuration.
type Config struct {
	CacheDir        string        `yaml:"cache_dir"`
	OutDir          string        `yaml:"out_dir"`
	DBPath          string        `yaml:"db_path"`
	SigningKey      string        `yaml:"signing_key"`
	MappingFile     string        `yaml:"mapping_file"`
	AppsFile        string        `yaml:"apps_file"`
	OSVEcosystems   []string      `yaml:"osv_ecosystems"`
	EOLProducts     []string      `yaml:"eol_products"`
	Workers         int           `yaml:"workers"`
	HTTPConcurrency int           `yaml:"http_concurrency"`
	NVD             NVDConfig     `yaml:"nvd"`
	DeltaRetention  time.Duration `yaml:"delta_retention"`
	// ManifestValidFor is how long a manifest says the feed is valid: the
	// signed expires is the publish time plus this (ruling R315).
	ManifestValidFor time.Duration `yaml:"manifest_valid_for"`
	// NextKey is the path of a public key file that the manifest announces
	// as the next signing key. Empty means no announcement.
	NextKey string `yaml:"next_key"`
	// MovedTo is the base URL where the feed now lives. Empty means no move.
	MovedTo string `yaml:"moved_to"`
	// LegacySignals keeps the old signals shard next to the kev, epss and
	// severity shards, for apps of an older build that still ask for it
	// (spec 5.7, R383). False retires it.
	LegacySignals bool       `yaml:"legacy_signals"`
	Sources       SourceURLs `yaml:"sources"`
	// Upload copies the published feed to a bucket. It is off by default.
	Upload UploadConfig `yaml:"upload"`
}

// DefaultWorkers returns max(1, min(4, numCPU/2)).
func DefaultWorkers(numCPU int) int {
	return max(1, min(4, numCPU/2))
}

func defaults() Config {
	return Config{
		CacheDir:        "~/Library/Caches/flare-pipeline",
		OutDir:          "~/Library/Application Support/flare-pipeline/feed",
		DBPath:          "~/Library/Application Support/flare-pipeline/pipeline.db",
		SigningKey:      "~/Library/Application Support/flare-pipeline/feed.key",
		OSVEcosystems:   []string{"npm", "PyPI", "Go", "crates.io", "Maven", "RubyGems", "Packagist", "VSCode", "Debian", "Ubuntu", "Alpine"},
		EOLProducts:     []string{"nodejs", "python", "go", "debian", "ubuntu", "alpine"},
		HTTPConcurrency: 8,
		NVD:             NVDConfig{Enabled: true, APIKeyEnv: "FLARE_NVD_API_KEY", MaxLookupsPerRun: 200},
		DeltaRetention:  168 * time.Hour,
		// A config file without the key keeps the old shard, so an app of an
		// older build keeps its KEV data.
		LegacySignals: true,
		Upload: UploadConfig{
			CredentialsFile: "~/Library/Application Support/flare-pipeline/r2.credentials",
			DeleteGrace:     48 * time.Hour,
		},
		// An hourly pipeline may be off for a day and a night, so the
		// default leaves room before the feed counts as expired.
		ManifestValidFor: 48 * time.Hour,
		Sources: SourceURLs{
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
			// The blog feed gives 25 posts when no count is asked, and the
			// blog posts many channel updates a week, so a note on an
			// exploit could leave the feed before a missed run reads it.
			ChromeReleases: "https://chromereleases.googleblog.com/feeds/posts/default?max-results=100",
			GitHubAPI:      "https://api.github.com",
		},
	}
}

// Load reads the YAML file at path over the defaults and expands "~".
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	cfg := defaults()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	if cfg.Workers == 0 {
		cfg.Workers = DefaultWorkers(runtime.NumCPU())
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("find home folder: %w", err)
	}
	for _, p := range []*string{&cfg.CacheDir, &cfg.OutDir, &cfg.DBPath, &cfg.SigningKey, &cfg.MappingFile, &cfg.AppsFile, &cfg.NextKey, &cfg.Upload.CredentialsFile} {
		*p = expandHome(*p, home)
	}
	return cfg, nil
}

// validate rejects values out of range. Workers 0 means the default.
func (c Config) validate() error {
	switch {
	case c.DeltaRetention <= 0:
		return fmt.Errorf("delta_retention must be greater than 0, not %v", c.DeltaRetention)
	case c.HTTPConcurrency < 1 || c.HTTPConcurrency > 8:
		return fmt.Errorf("http_concurrency must be 1 to 8, not %d", c.HTTPConcurrency)
	case c.Workers < 0:
		return fmt.Errorf("workers must be 0 (the default) or more, not %d", c.Workers)
	case c.NVD.MaxLookupsPerRun < 0:
		return fmt.Errorf("nvd max_lookups_per_run must be 0 or more, not %d", c.NVD.MaxLookupsPerRun)
	case c.ManifestValidFor <= 0:
		return fmt.Errorf("%w: manifest_valid_for must be greater than 0, not %v", ErrFeedField, c.ManifestValidFor)
	}
	if err := checkMovedTo(c.MovedTo); err != nil {
		return err
	}
	return c.Upload.validate()
}

// validate checks the block only when it is on, so a config that has no
// upload (or a half written one that is off) loads as before (R389). No
// error holds the value of endpoint or public_url, because a URL may carry a
// password.
func (u UploadConfig) validate() error {
	if !u.Enabled {
		return nil
	}
	switch {
	case !bucketName.MatchString(u.Bucket):
		return fmt.Errorf("%w: bucket must be 3 to 63 characters of a-z, 0-9 and -, starting and ending with a letter or digit, not %q", ErrUploadField, u.Bucket)
	case u.AccountID == "" && u.Endpoint == "":
		return fmt.Errorf("%w: account_id must be set unless endpoint is set", ErrUploadField)
	// UploadEndpoint puts the account ID into the host, so a value such as
	// "abc@evil.example/x" would send the signed requests to another host.
	case u.Endpoint == "" && !accountLabel.MatchString(u.AccountID):
		return fmt.Errorf("%w: account_id must be one DNS label of a-z, 0-9 and -", ErrUploadField)
	case u.CredentialsFile == "":
		return fmt.Errorf("%w: credentials_file must be set", ErrUploadField)
	case u.DeleteGrace < minDeleteGrace:
		return fmt.Errorf("%w: delete_grace must be at least %v, not %v", ErrUploadField, minDeleteGrace, u.DeleteGrace)
	}
	if u.Endpoint != "" {
		if err := checkEndpoint(u.Endpoint); err != nil {
			return err
		}
	}
	if u.PublicURL != "" {
		pu, err := url.Parse(u.PublicURL)
		switch {
		case err != nil || pu.Scheme != "https" || pu.Hostname() == "":
			return fmt.Errorf("%w: public_url must be https:// with a host", ErrUploadField)
		case hasExtras(pu, u.PublicURL):
			return fmt.Errorf("%w: public_url must not hold a user name, a query or a fragment", ErrUploadField)
		}
	}
	return nil
}

// hasExtras reports a user name (a password there would be a key in the
// config file, and url.String prints it), a query or a fragment, as
// checkMovedTo refuses them.
func hasExtras(u *url.URL, raw string) bool {
	return u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#")
}

// checkEndpoint allows https, and plain http only to a loopback host: the
// signed requests carry the bucket's data, and the fake S3 server of the
// tests needs http (R389). The client builds <endpoint>/<bucket>/<key>, so
// the endpoint has no path of its own.
func checkEndpoint(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("%w: endpoint must be an https:// address with a host", ErrUploadField)
	}
	switch {
	case hasExtras(u, s):
		return fmt.Errorf("%w: endpoint must not hold a user name, a query or a fragment", ErrUploadField)
	case u.Path != "" && u.Path != "/":
		return fmt.Errorf("%w: endpoint must not hold a path", ErrUploadField)
	case u.Scheme == "https":
		return nil
	case u.Scheme != "http":
		return fmt.Errorf("%w: endpoint must start with https://", ErrUploadField)
	}
	switch u.Hostname() {
	case "127.0.0.1", "::1", "localhost":
		return nil
	}
	return fmt.Errorf("%w: endpoint may use http:// only for 127.0.0.1, ::1 or localhost", ErrUploadField)
}

// checkMovedTo accepts an empty value or an absolute http or https URL with
// a host and no user, query or fragment. The engine refuses any other
// target, so the pipeline refuses to sign one.
func checkMovedTo(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	switch {
	case err != nil:
		return fmt.Errorf("%w: moved_to is not a URL: %v", ErrFeedField, err)
	case u.Scheme != "http" && u.Scheme != "https":
		return fmt.Errorf("%w: moved_to must start with http:// or https://", ErrFeedField)
	case u.Host == "" || u.Hostname() == "":
		return fmt.Errorf("%w: moved_to has no host", ErrFeedField)
	case u.User != nil:
		return fmt.Errorf("%w: moved_to must not hold a user name", ErrFeedField)
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#"):
		return fmt.Errorf("%w: moved_to must not hold a query or a fragment", ErrFeedField)
	}
	return nil
}

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}
