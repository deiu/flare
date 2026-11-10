// Package feed defines the published feed format shared by the pipeline and the engine.
package feed

import "time"

// Record kinds.
const (
	KindVuln      = "vuln"
	KindMalicious = "malicious"
	KindOSRelease = "os_release"
)

// Severity levels.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
	SeverityLow      = "low"
	SeverityUnknown  = "unknown"
)

// Action types.
const (
	ActionRelaunch         = "relaunch"
	ActionUpdateApp        = "update_app"
	ActionUpdateOS         = "update_os"
	ActionBrewUpgrade      = "brew_upgrade"
	ActionBumpDependency   = "bump_dependency"
	ActionRebuildImage     = "rebuild_image"
	ActionRemoveOrMitigate = "remove_or_mitigate"
	ActionRemovePackage    = "remove_package"
)

// Entry operations.
const (
	OpPut = "put"
	OpDel = "del"
)

// Flare ecosystems.
const (
	EcoMacApp     = "Flare:macapp"
	EcoBrowserExt = "Flare:browser-extension"
	EcoRuntime    = "Flare:runtime"
	EcoAppleOS    = "Flare:apple-os"
)

// Record is a slim form of an OSV vulnerability record.
type Record struct {
	ID       string    `json:"id"`
	Aliases  []string  `json:"aliases,omitempty"`
	Modified time.Time `json:"modified"`
	Kind     string    `json:"kind"`
	// Compact marks the compact form of a malicious record (design 5.3,
	// R529): CompactRecord left out the fields that equal their derived
	// value, and ExpandRecord writes them back. The engine database stores
	// the compact form and expands each record that it reads, so no reader
	// of the engine sees the flag.
	Compact bool   `json:"compact,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Severity has omitzero for the compact form. Every full record of the
	// OSV and CVE List converters has a level, so their bytes do not change
	// (R529).
	Severity        Severity   `json:"severity,omitzero"`
	Affected        []Affected `json:"affected,omitempty"`
	ConfidenceHints []string   `json:"confidence_hints,omitempty"`
	Refs            []string   `json:"refs,omitempty"`
}

// Affected describes one affected package.
type Affected struct {
	Ecosystem string   `json:"ecosystem"`
	Package   string   `json:"package"`
	Ranges    []Range  `json:"ranges,omitempty"`
	Versions  []string `json:"versions,omitempty"`
	// Imports holds the vulnerable import paths and symbols of a Go record,
	// so the engine can check whether code calls the vulnerable function.
	Imports []GoImport `json:"imports,omitempty"`
	// Action has omitzero for the compact form, as Record.Severity has.
	Action Action `json:"action,omitzero"`
}

// GoImport is one vulnerable Go package. When Symbols is empty, any importer
// of the package is affected.
type GoImport struct {
	Path    string   `json:"path"`
	Symbols []string `json:"symbols,omitempty"`
}

// Range is a version range; Type is SEMVER or ECOSYSTEM. The pipeline does not
// publish GIT ranges.
type Range struct {
	Type   string  `json:"type"`
	Events []Event `json:"events,omitempty"`
}

// Event is one range event.
type Event struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

// Action is the remediation the user should take.
type Action struct {
	Type          string   `json:"type"`
	FixedVersions []string `json:"fixed_versions,omitempty"`
}

// Severity is a severity level with its origin.
type Severity struct {
	Level  string `json:"level"`
	Vector string `json:"vector,omitempty"`
	Source string `json:"source,omitempty"`
}

// Signal carries exploitation and severity data for one CVE.
type Signal struct {
	CVE string `json:"cve"`
	// Severity has omitzero so that a kev or epss entry carries no empty
	// severity. A legacy signals entry always has a level, so its bytes do
	// not change.
	Severity       Severity `json:"severity,omitzero"`
	KEV            *KEVInfo `json:"kev,omitempty"`
	AppleExploited bool     `json:"apple_exploited,omitempty"`
	// GoogleExploited is set when Google's Chrome Releases blog says an
	// exploit exists in the wild for the CVE.
	GoogleExploited bool    `json:"google_exploited,omitempty"`
	EPSS            float64 `json:"epss,omitempty"`
	Percentile      float64 `json:"percentile,omitempty"`
}

// KEVInfo is CISA Known Exploited Vulnerabilities data.
type KEVInfo struct {
	DateAdded      string `json:"date_added"`
	RequiredAction string `json:"required_action,omitempty"`
	Ransomware     bool   `json:"ransomware,omitempty"`
}

// EOLCycle is one end-of-life product cycle.
type EOLCycle struct {
	Product string   `json:"product"`
	Cycle   string   `json:"cycle"`
	EOL     bool     `json:"eol"`
	EOLDate string   `json:"eol_date,omitempty"`
	Latest  string   `json:"latest,omitempty"`
	Purls   []string `json:"purls,omitempty"`
}

// Product is one entry of the product mapping.
type Product struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	BundleIDs []string `json:"bundle_ids,omitempty"`
	Casks     []string `json:"casks,omitempty"`
	// Formulas are the Homebrew formula names that package the product (kind
	// formula). The engine maps an installed formula to the product only when
	// the Homebrew records have nothing for that formula.
	Formulas      []string        `json:"formulas,omitempty"`
	ExtensionIDs  []string        `json:"extension_ids,omitempty"`
	CVEProducts   []VendorProduct `json:"cve_products,omitempty"`
	CPEs          []string        `json:"cpes,omitempty"`
	VersionScheme string          `json:"version_scheme,omitempty"`
	Exact         bool            `json:"exact,omitempty"`
	Exposed       string          `json:"exposed,omitempty"`
	SelfUpdates   bool            `json:"self_updates,omitempty"`
	// Engine names the browser engine that the product ships (EngineChromium
	// or EngineGecko): its findings are matched, not sure, from the records of
	// the Chrome or Firefox product.
	Engine string `json:"engine,omitempty"`
}

// Browser engines that a product can ship.
const (
	EngineChromium = "chromium"
	EngineGecko    = "gecko"
)

// VendorProduct is a CVE vendor and product pair.
type VendorProduct struct {
	Vendor  string `json:"vendor"`
	Product string `json:"product"`
}

// Entry is one line of a shard file. A put sets exactly one of Vuln, Signal,
// EOL, Product or App. A del sets none.
type Entry struct {
	Op      string    `json:"op"`
	ID      string    `json:"id"`
	Vuln    *Record   `json:"vuln,omitempty"`
	Signal  *Signal   `json:"signal,omitempty"`
	EOL     *EOLCycle `json:"eol,omitempty"`
	Product *Product  `json:"product,omitempty"`
	App     *AppGuide `json:"app,omitempty"`
}
