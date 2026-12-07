// Package mapping loads the curated product list that connects Mac apps,
// runtimes and browser extensions to the vendor, product and CPE strings
// used in CVE records.
package mapping

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/deiu/flare/internal/feed"
)

// Product kinds allowed in the mapping file.
const (
	kindMacApp     = "macapp"
	kindBrowserExt = "browser_extension"
	kindRuntime    = "runtime"
	// kindFormula is a Homebrew formula that packages an upstream project
	// whose CVE records the Homebrew advisories may not cover. Its records
	// are published as those of a Mac app (feed.EcoMacApp).
	kindFormula = "formula"
)

const exposedInternetContent = "internet_content"

type fileDoc struct {
	Products []fileProduct `yaml:"products"`
}

type fileProduct struct {
	ID            string              `yaml:"id"`
	Kind          string              `yaml:"kind"`
	Name          string              `yaml:"name"`
	BundleIDs     []string            `yaml:"bundle_ids"`
	Casks         []string            `yaml:"casks"`
	Formulas      []string            `yaml:"formulas"`
	ExtensionIDs  []string            `yaml:"extension_ids"`
	CVEProducts   []fileVendorProduct `yaml:"cve_products"`
	CPEs          []string            `yaml:"cpes"`
	VersionScheme string              `yaml:"version_scheme"`
	Exact         bool                `yaml:"exact"`
	Exposed       string              `yaml:"exposed"`
	SelfUpdates   bool                `yaml:"self_updates"`
	Engine        string              `yaml:"engine"`
	Releases      string              `yaml:"releases"`
	CNA           string              `yaml:"cna"`
}

type fileVendorProduct struct {
	Vendor  string `yaml:"vendor"`
	Product string `yaml:"product"`
}

type cpePrefix struct {
	prefix string // lower case
	index  int
}

// Mapping is a validated product list with lookup tables.
type Mapping struct {
	products []feed.Product
	hash     string
	byVP     map[string]int // first product index per vendor/product key
	cpes     []cpePrefix    // in file order
	dates    map[string]DateRule
}

// DateRule says where the pipeline finds the release dates of a product and
// which CNA is the maker's own. It stays out of feed.Product, so that the
// mapping shard that the engine reads does not change: only the CVE List
// converter uses it, to give a record a fixed version from the dates.
type DateRule struct {
	// GitHubRepo is the owner/repo whose published releases give the
	// versions and their dates.
	GitHubRepo string
	// CNA is the CVE List short name of the maker's CNA, or "" when the
	// rule for records with no version must not apply.
	CNA string
}

// releasesKey is the only release source the pipeline can read now; the
// prefix leaves room for other kinds without a change of the key.
var releasesKey = regexp.MustCompile(`^github:([A-Za-z0-9-]+/[A-Za-z0-9._-]+)$`)

// cnaKey is a CVE List short name as the records write it in
// assignerShortName, in lower case so that one spelling is kept.
var cnaKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// dateRule checks the releases and cna keys of one entry.
func dateRule(fp fileProduct) (DateRule, bool, error) {
	if fp.Releases == "" {
		if fp.CNA != "" {
			return DateRule{}, false, fmt.Errorf("%s: cna needs releases", fp.ID)
		}
		return DateRule{}, false, nil
	}
	m := releasesKey.FindStringSubmatch(fp.Releases)
	if m == nil {
		return DateRule{}, false, fmt.Errorf("%s: releases %q must have the form github:<owner>/<repo>", fp.ID, fp.Releases)
	}
	if fp.CNA != "" && !cnaKey.MatchString(fp.CNA) {
		return DateRule{}, false, fmt.Errorf("%s: cna %q must be a lower-case CVE List short name", fp.ID, fp.CNA)
	}
	return DateRule{GitHubRepo: m[1], CNA: fp.CNA}, true, nil
}

// Load reads and validates the mapping file at path.
func Load(path string) (*Mapping, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mapping: %w", err)
	}
	return Parse(raw, path)
}

// Parse validates the mapping file content raw. name identifies the content in
// error messages.
func Parse(raw []byte, name string) (*Mapping, error) {
	var doc fileDoc
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("mapping: parse %s: %w", name, err)
	}

	if len(doc.Products) == 0 {
		return nil, fmt.Errorf("mapping: %s has no products", name)
	}
	sum := sha256.Sum256(raw)
	m := &Mapping{hash: hex.EncodeToString(sum[:]), byVP: map[string]int{}, dates: map[string]DateRule{}}
	seen := map[string]bool{}
	for i, fp := range doc.Products {
		p := convert(fp)
		if err := validate(p); err != nil {
			return nil, fmt.Errorf("mapping: product %d: %w", i+1, err)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("mapping: duplicate id %q", p.ID)
		}
		seen[p.ID] = true
		rule, ok, err := dateRule(fp)
		if err != nil {
			return nil, fmt.Errorf("mapping: product %d: %w", i+1, err)
		}
		if ok {
			m.dates[p.ID] = rule
		}
		m.products = append(m.products, p)
		for _, vp := range p.CVEProducts {
			key := vpKey(vp.Vendor, vp.Product)
			if _, ok := m.byVP[key]; !ok {
				m.byVP[key] = i
			}
		}
		for _, c := range p.CPEs {
			m.cpes = append(m.cpes, cpePrefix{prefix: strings.ToLower(c), index: i})
		}
	}
	if err := checkSharedBundleIDs(m.products); err != nil {
		return nil, fmt.Errorf("mapping: %w", err)
	}
	return m, nil
}

// checkSharedBundleIDs allows two products to share a bundle ID (Firefox and
// Firefox ESR install the same app) only when all of them are exact: false.
// The engine cannot tell such products apart from the bundle ID alone, so a
// certain finding would be a false positive for one of them.
func checkSharedBundleIDs(products []feed.Product) error {
	byBundle := map[string][]feed.Product{}
	for _, p := range products {
		for _, b := range p.BundleIDs {
			byBundle[b] = append(byBundle[b], p)
		}
	}
	for _, p := range products {
		for _, b := range p.BundleIDs {
			sharers := byBundle[b]
			if len(sharers) < 2 {
				continue
			}
			for _, o := range sharers {
				if o.Exact {
					return fmt.Errorf("bundle ID %q is shared by several products, so %s must be exact: false", b, o.ID)
				}
			}
		}
	}
	return nil
}

func convert(fp fileProduct) feed.Product {
	p := feed.Product{
		ID:            fp.ID,
		Kind:          fp.Kind,
		Name:          fp.Name,
		BundleIDs:     fp.BundleIDs,
		Casks:         fp.Casks,
		Formulas:      fp.Formulas,
		ExtensionIDs:  fp.ExtensionIDs,
		CPEs:          fp.CPEs,
		VersionScheme: fp.VersionScheme,
		Exact:         fp.Exact,
		Exposed:       fp.Exposed,
		SelfUpdates:   fp.SelfUpdates,
		Engine:        fp.Engine,
	}
	for _, vp := range fp.CVEProducts {
		p.CVEProducts = append(p.CVEProducts, feed.VendorProduct{Vendor: vp.Vendor, Product: vp.Product})
	}
	return p
}

func validate(p feed.Product) error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("empty id")
	}
	switch p.Kind {
	case kindMacApp, kindBrowserExt, kindRuntime:
	case kindFormula:
		// A formula entry that names no formula could never be reached.
		if len(p.Formulas) == 0 {
			return fmt.Errorf("%s: a formula entry needs formulas", p.ID)
		}
	default:
		return fmt.Errorf("%s: unknown kind %q", p.ID, p.Kind)
	}
	if p.Kind != kindFormula && len(p.Formulas) > 0 {
		return fmt.Errorf("%s: formulas are only for kind formula", p.ID)
	}
	switch p.Engine {
	case "", feed.EngineChromium, feed.EngineGecko:
	default:
		return fmt.Errorf("%s: unknown engine %q", p.ID, p.Engine)
	}
	// A browser that ships a known engine is checked through the records of
	// that engine, so it needs no strings of its own.
	if len(p.CVEProducts) == 0 && len(p.CPEs) == 0 && p.Engine == "" {
		return fmt.Errorf("%s: needs cve_products, cpes or engine", p.ID)
	}
	for _, vp := range p.CVEProducts {
		if strings.TrimSpace(vp.Vendor) == "" || strings.TrimSpace(vp.Product) == "" {
			return fmt.Errorf("%s: cve_products entry needs vendor and product", p.ID)
		}
	}
	for _, c := range p.CPEs {
		if !validCPEPrefix(c) {
			return fmt.Errorf("%s: cpe prefix %q must have the form cpe:2.3:<a|o|h>:<vendor>:<product>:", p.ID, c)
		}
	}
	switch p.VersionScheme {
	case "semver", "dotted":
	default:
		return fmt.Errorf("%s: unknown version_scheme %q", p.ID, p.VersionScheme)
	}
	switch p.Exposed {
	case "", exposedInternetContent:
	default:
		return fmt.Errorf("%s: unknown exposed %q", p.ID, p.Exposed)
	}
	return nil
}

// validCPEPrefix accepts only cpe:2.3:<part>:<vendor>:<product>: with a, o or
// h as part and non-empty vendor and product, so a prefix cannot match every CPE.
func validCPEPrefix(c string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(c), "cpe:2.3:")
	if !ok {
		return false
	}
	rest, ok = strings.CutSuffix(rest, ":")
	if !ok {
		return false
	}
	f := strings.Split(rest, ":")
	if len(f) != 3 || f[1] == "" || f[2] == "" {
		return false
	}
	return f[0] == "a" || f[0] == "o" || f[0] == "h"
}

func vpKey(vendor, product string) string {
	return strings.ToLower(strings.TrimSpace(vendor)) + "\x00" + strings.ToLower(strings.TrimSpace(product))
}

// Products returns the products in file order.
func (m *Mapping) Products() []feed.Product {
	return append([]feed.Product(nil), m.products...)
}

// DateRule returns the date rule of the product, and false when the product
// has no releases key.
func (m *Mapping) DateRule(productID string) (DateRule, bool) {
	r, ok := m.dates[productID]
	return r, ok
}

// DateRules returns the date rule of every product that has one, by product ID.
func (m *Mapping) DateRules() map[string]DateRule {
	out := make(map[string]DateRule, len(m.dates))
	for id, r := range m.dates {
		out[id] = r
	}
	return out
}

// Hash returns the hex SHA-256 of the mapping file.
func (m *Mapping) Hash() string { return m.hash }

// Match returns the first product in file order that matches the vendor and
// product pair (case-insensitive, spaces trimmed) or any of the CPE strings
// (case-insensitive prefix match).
func (m *Mapping) Match(vendor, product string, cpes []string) (feed.Product, bool) {
	best := -1
	if i, ok := m.byVP[vpKey(vendor, product)]; ok {
		best = i
	}
	lowered := make([]string, len(cpes))
	for i, c := range cpes {
		lowered[i] = strings.ToLower(strings.TrimSpace(c))
	}
	for _, pre := range m.cpes {
		if best >= 0 && pre.index >= best {
			break
		}
		for _, c := range lowered {
			if strings.HasPrefix(c, pre.prefix) {
				best = pre.index
				break
			}
		}
	}
	if best < 0 {
		return feed.Product{}, false
	}
	return m.products[best], true
}

// Ecosystem maps a product kind to its Flare ecosystem, or "" if unknown.
func Ecosystem(kind string) string {
	switch kind {
	case kindMacApp, kindFormula:
		return feed.EcoMacApp
	case kindBrowserExt:
		return feed.EcoBrowserExt
	case kindRuntime:
		return feed.EcoRuntime
	}
	return ""
}
