// Package config loads the flare-pipeline configuration.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrFeedField marks a refused manifest_valid_for, next_key or moved_to.
var ErrFeedField = errors.New("invalid feed field")

// NVDConfig controls NVD lookups.
type NVDConfig struct {
	Enabled          bool   `yaml:"enabled"`
	APIKeyEnv        string `yaml:"api_key_env"`
	MaxLookupsPerRun int    `yaml:"max_lookups_per_run"`
}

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
}

// Config is the full pipeline configuration.
type Config struct {
	CacheDir        string        `yaml:"cache_dir"`
	OutDir          string        `yaml:"out_dir"`
	DBPath          string        `yaml:"db_path"`
	SigningKey      string        `yaml:"signing_key"`
	MappingFile     string        `yaml:"mapping_file"`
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
	for _, p := range []*string{&cfg.CacheDir, &cfg.OutDir, &cfg.DBPath, &cfg.SigningKey, &cfg.MappingFile, &cfg.NextKey} {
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
	return checkMovedTo(c.MovedTo)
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
