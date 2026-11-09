// Package appguide reads and checks the apps file (mapping/apps.yaml): the
// guidance of each Mac app that the pipeline publishes in the apps shard
// (spec 5.1 and 5.2). A file that breaks a rule is refused whole, so a bad
// file never reaches the feed.
package appguide

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/deiu/flare/internal/feed"
)

// ErrInvalid is wrapped by every refusal of Parse.
var ErrInvalid = errors.New("invalid apps file")

// The limits of spec 5.2.
const (
	maxDescriptionRunes = 140
	maxStepRunes        = 200
	maxSteps            = 6
)

// macAppKind is the kind of an app in mapping/products.yaml. It is a plain
// string there, so it is written out here instead of imported.
const macAppKind = "macapp"

var idPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// fileEntry holds the YAML names. feed.AppGuide has JSON tags only, and the
// YAML decoder would read its fields under other names.
type fileEntry struct {
	ID              string   `yaml:"id"`
	Name            string   `yaml:"name"`
	BundleIDs       []string `yaml:"bundle_ids"`
	Description     string   `yaml:"description"`
	Updates         string   `yaml:"updates"`
	UpdateSteps     []string `yaml:"update_steps"`
	RelaunchSteps   []string `yaml:"relaunch_steps"`
	Casks           []string `yaml:"casks"`
	ReleaseNotesURL string   `yaml:"release_notes_url"`
	HomepageURL     string   `yaml:"homepage_url"`
}

type fileDoc struct {
	Apps []fileEntry `yaml:"apps"`
}

// Guides is a checked apps file.
type Guides struct {
	entries []feed.AppGuide
	bundles map[string]bool
}

// Load reads and checks the apps file at path.
func Load(path string) (*Guides, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("appguide: read %s: %w", path, err)
	}
	return Parse(raw, path)
}

// Parse checks the content of an apps file. name identifies the content in
// error messages.
func Parse(raw []byte, name string) (*Guides, error) {
	var doc fileDoc
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: parse %s: %v", ErrInvalid, name, err)
	}
	// A second document would be ignored by the decoder, so it is refused: a
	// reader of the file must see all of what the pipeline publishes.
	var extra fileDoc
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %s holds more than one YAML document", ErrInvalid, name)
	}
	if len(doc.Apps) == 0 {
		return nil, fmt.Errorf("%w: %s has no apps", ErrInvalid, name)
	}
	g := &Guides{bundles: map[string]bool{}}
	ids := map[string]bool{}
	for i, fe := range doc.Apps {
		label := fe.ID
		if label == "" {
			label = fmt.Sprintf("entry %d", i+1)
		}
		if err := check(fe); err != nil {
			return nil, fmt.Errorf("%w: %s: %s: %v", ErrInvalid, name, label, err)
		}
		if ids[fe.ID] {
			return nil, fmt.Errorf("%w: %s: %s: the id is used twice", ErrInvalid, name, label)
		}
		ids[fe.ID] = true
		for _, b := range fe.BundleIDs {
			if g.bundles[b] {
				return nil, fmt.Errorf("%w: %s: %s: bundle ID %q is in another entry", ErrInvalid, name, label, b)
			}
			g.bundles[b] = true
		}
		g.entries = append(g.entries, feed.AppGuide(fe))
	}
	for _, id := range []string{feed.AppDefault, feed.AppDefaultRelaunch} {
		if !ids[id] {
			return nil, fmt.Errorf("%w: %s: the entry %q is missing", ErrInvalid, name, id)
		}
	}
	return g, nil
}

func check(e fileEntry) error {
	if !idPattern.MatchString(e.ID) {
		return fmt.Errorf("the id must match %s", idPattern)
	}
	if strings.TrimSpace(e.Name) == "" {
		return errors.New("the name is empty")
	}
	if err := checkSteps("update_steps", e.UpdateSteps); err != nil {
		return err
	}
	if e.RelaunchSteps != nil {
		if err := checkSteps("relaunch_steps", e.RelaunchSteps); err != nil {
			return err
		}
	}
	for _, s := range slices.Concat([]string{e.Name, e.Description}, e.BundleIDs, e.Casks) {
		if hasControl(s) {
			return errors.New("a text holds a control or invisible formatting character")
		}
	}
	// R518: guidance text is read by people and agents, so it never holds
	// what looks like a shell command.
	if looksLikeCommand(e.Description) {
		return errors.New("the description holds a backtick or $(")
	}
	if e.ID == feed.AppDefault || e.ID == feed.AppDefaultRelaunch {
		// R504: a default gives no description, link or cask to an app it
		// does not know.
		if len(e.BundleIDs) > 0 || e.Description != "" || e.Updates != "" || len(e.RelaunchSteps) > 0 ||
			len(e.Casks) > 0 || e.ReleaseNotesURL != "" || e.HomepageURL != "" {
			return errors.New("a default entry holds only id, name and update_steps")
		}
		return nil
	}
	if len(e.BundleIDs) == 0 {
		return errors.New("bundle_ids is empty")
	}
	for _, b := range e.BundleIDs {
		if b == "" {
			return errors.New("a bundle ID is empty")
		}
	}
	if strings.TrimSpace(e.Description) == "" {
		return errors.New("the description is empty")
	}
	if utf8.RuneCountInString(e.Description) > maxDescriptionRunes {
		return fmt.Errorf("the description is longer than %d characters", maxDescriptionRunes)
	}
	switch e.Updates {
	case feed.UpdatesSelf, feed.UpdatesAppStore, feed.UpdatesHomebrewOnly, feed.UpdatesVendorDownload, feed.UpdatesMacOS:
	default:
		return fmt.Errorf("updates %q is not one of the five values", e.Updates)
	}
	for _, c := range e.Casks {
		if !feed.ValidCaskToken(c) {
			return fmt.Errorf("cask %q is not a valid token", c)
		}
	}
	for field, u := range map[string]string{"release_notes_url": e.ReleaseNotesURL, "homepage_url": e.HomepageURL} {
		if u != "" && !httpsLink(u) {
			return fmt.Errorf("%s must be an https link with a host", field)
		}
	}
	return nil
}

func checkSteps(field string, steps []string) error {
	if len(steps) < 1 || len(steps) > maxSteps {
		return fmt.Errorf("%s needs 1 to %d steps", field, maxSteps)
	}
	for _, s := range steps {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("a step of %s is empty", field)
		}
		if looksLikeCommand(s) {
			return fmt.Errorf("a step of %s holds a backtick or $(", field)
		}
		if utf8.RuneCountInString(s) > maxStepRunes {
			return fmt.Errorf("a step of %s is longer than %d characters", field, maxStepRunes)
		}
		if hasControl(s) {
			return fmt.Errorf("a step of %s holds a control or invisible formatting character", field)
		}
		// {name} is the only placeholder (spec 5.1).
		if rest := strings.ReplaceAll(s, feed.AppNamePlaceholder, ""); strings.ContainsAny(rest, "{}") {
			return fmt.Errorf("a step of %s holds a brace other than %s", field, feed.AppNamePlaceholder)
		}
	}
	return nil
}

// hasControl reports a control character, a format character (bidi
// overrides, zero-width characters) or a line or paragraph separator.
func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) >= 0
}

func looksLikeCommand(s string) bool {
	return strings.Contains(s, "`") || strings.Contains(s, "$(")
}

func httpsLink(s string) bool {
	if hasControl(s) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// Entries returns the entries in file order, as a copy.
func (g *Guides) Entries() []feed.AppGuide {
	out := make([]feed.AppGuide, len(g.entries))
	for i, e := range g.entries {
		e.BundleIDs = slices.Clone(e.BundleIDs)
		e.UpdateSteps = slices.Clone(e.UpdateSteps)
		e.RelaunchSteps = slices.Clone(e.RelaunchSteps)
		e.Casks = slices.Clone(e.Casks)
		out[i] = e
	}
	return out
}

// Uncovered returns the sorted IDs of the macapp products none of whose
// bundle IDs an entry names (R503). Other kinds never need an entry.
func Uncovered(g *Guides, products []feed.Product) []string {
	var out []string
	for _, p := range products {
		if p.Kind != macAppKind {
			continue
		}
		covered := false
		for _, b := range p.BundleIDs {
			if g != nil && g.bundles[b] {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, p.ID)
		}
	}
	slices.Sort(out)
	return out
}
