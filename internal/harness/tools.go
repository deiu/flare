// Package harness is the test harness of the engine: adapters for the
// reference tools, the join of vulnerability IDs and the comparison of Flare
// with the tools (engine design 4.2 and 4.3).
package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/deiu/flare/internal/version"
)

// Target kinds.
const (
	TargetRepo  = "repo"
	TargetMac   = "mac"
	TargetImage = "image"
)

// ToolFinding is one vulnerability that a reference tool reports for one
// package. Ecosystem uses the feed's strings (npm, PyPI, Go, Homebrew,
// Debian:12, Alpine:v3.20). Location is empty when the tool gives none.
type ToolFinding struct {
	Tool      string
	Ecosystem string
	Package   string
	Version   string
	Location  string
	IDs       []string
	Severity  string
	Fixed     string
}

// Target says what a tool scans. Kind is repo, mac or image.
type Target struct {
	Kind     string
	Path     string
	ImageRef string
}

// Tool is one reference tool. Run returns no findings and no error for a
// target kind that the tool does not cover.
type Tool interface {
	Name() string
	Available() bool
	Run(ctx context.Context, target Target) ([]ToolFinding, error)
}

// Tools returns every reference tool of the harness.
func Tools() []Tool {
	return []Tool{NPMAudit{}, OSVScanner{}, Govulncheck{}, BrewVulns{}, DockerScout{}}
}

// skipDirs are the folders that the repo walk never enters (global
// constraints, file walk). They are the folders of inventory.Walk, so that a
// reference tool is compared on the same lock files as Flare: npm audit and
// govulncheck run only in the folders of the walk, and the osv-scanner
// findings in these folders are dropped (dropSkipped). "testdata" is there
// for the same reason (the owner's choice of 2026-11-06).
var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, "dist": true, "build": true, "testdata": true,
	"target": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true,
	".cache": true, "Pods": true, "DerivedData": true, ".terraform": true, ".gradle": true,
}

// foldersWith returns the folders under root that hold a file with this name.
// WalkDir does not follow symbolic links, which is what the walk rules ask.
func foldersWith(root, name string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == name && d.Type().IsRegular() {
			out = append(out, filepath.Dir(path))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// runTool runs a command and returns its output. Scanners exit non-zero when
// they find something, so a non-zero exit with output on stdout is not an
// error; the parser decides whether the output is usable.
func runTool(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && stdout.Len() > 0 {
			return stdout.Bytes(), nil
		}
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func available(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// severityLabel maps the severity words of the tools to the feed's levels.
// A word it does not know gives "", which the comparison reads as "the tool
// gave no severity".
func severityLabel(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return "critical"
	case "high":
		return "high"
	case "medium", "moderate":
		return "medium"
	case "low":
		return "low"
	}
	return ""
}

// scoreLabel maps a CVSS score to a level, with the CVSS v3 bands.
func scoreLabel(score string) string {
	f, err := strconv.ParseFloat(strings.TrimSpace(score), 64)
	switch {
	case err != nil || f <= 0:
		return ""
	case f >= 9:
		return "critical"
	case f >= 7:
		return "high"
	case f >= 4:
		return "medium"
	}
	return "low"
}

// ---- npm audit ----

// NPMAudit runs `npm audit --json` in each folder that has a package-lock.json.
type NPMAudit struct{}

func (NPMAudit) Name() string    { return "npm-audit" }
func (NPMAudit) Available() bool { return available("npm") }

func (NPMAudit) Run(ctx context.Context, t Target) ([]ToolFinding, error) {
	if t.Kind != TargetRepo {
		return nil, nil
	}
	folders, err := foldersWith(t.Path, "package-lock.json")
	if err != nil {
		return nil, err
	}
	var all []ToolFinding
	var warnings []error
	for _, dir := range folders {
		out, err := runTool(ctx, dir, "npm", "audit", "--json")
		if err != nil {
			return nil, err
		}
		lockPath := filepath.Join(dir, "package-lock.json")
		lock, err := os.ReadFile(lockPath)
		if err != nil {
			return nil, err
		}
		fnd, err := parseNPMAudit(out, lock)
		if err != nil && !errors.Is(err, ErrUnresolvedVersion) {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if err != nil {
			warnings = append(warnings, fmt.Errorf("%s: %w", dir, err))
		}
		for i := range fnd {
			fnd[i].Location = lockPath
		}
		all = append(all, fnd...)
	}
	// The findings are valid even with a warning; the caller checks
	// errors.Is(err, ErrUnresolvedVersion) and keeps them.
	return all, errors.Join(warnings...)
}

type npmAuditReport struct {
	Vulnerabilities map[string]struct {
		Name  string            `json:"name"`
		Via   []json.RawMessage `json:"via"`
		Nodes []string          `json:"nodes"`
	} `json:"vulnerabilities"`
	Error *struct {
		Code    string `json:"code"`
		Summary string `json:"summary"`
	} `json:"error"`
}

type npmAdvisory struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Severity string `json:"severity"`
	Range    string `json:"range"`
}

type npmLock struct {
	Packages map[string]struct {
		Version string `json:"version"`
	} `json:"packages"`
}

var npmUpperBound = regexp.MustCompile(`(?:^|\s)<(\d[^\s]*)`)

// parseNPMAudit reads the v2 report of `npm audit --json`. The report gives
// a vulnerable version range and not the installed version, so the installed
// version comes from the package-lock.json of the same folder: the report
// names the node (for example node_modules/a/node_modules/lodash), and the
// lock file has the version of that node. One finding is made for each
// advisory on each node. A "via" entry that is a plain string only points to
// another package that has its own entry, so it is skipped.
func parseNPMAudit(data, lockData []byte) ([]ToolFinding, error) {
	var rep npmAuditReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("npm audit output: %w", err)
	}
	if rep.Error != nil {
		return nil, fmt.Errorf("npm audit failed: %s %s", rep.Error.Code, rep.Error.Summary)
	}
	var lock npmLock
	if err := json.Unmarshal(lockData, &lock); err != nil {
		return nil, fmt.Errorf("package-lock.json: %w", err)
	}
	var out []ToolFinding
	skipped := 0
	for key, v := range rep.Vulnerabilities {
		nodes := v.Nodes
		if len(nodes) == 0 {
			nodes = []string{"node_modules/" + key}
		}
		for _, raw := range v.Via {
			var adv npmAdvisory
			if json.Unmarshal(raw, &adv) != nil || adv.URL == "" {
				continue
			}
			id := adv.URL[strings.LastIndex(adv.URL, "/")+1:]
			name := adv.Name
			if name == "" {
				name = v.Name
			}
			fixed := ""
			// A range with "||" has several upper bounds, and the first one
			// is not the fix for every installed version, so no fix is named.
			if m := npmUpperBound.FindStringSubmatch(adv.Range); m != nil && !strings.Contains(adv.Range, "||") {
				fixed = m[1]
			}
			for _, node := range nodes {
				entry, ok := lock.Packages[node]
				if !ok || entry.Version == "" {
					skipped++
					continue
				}
				// "nodes" lists the vulnerable nodes of the name for all its
				// advisories together, so each advisory goes only to the
				// nodes inside its own range.
				if in, known := inNPMRange(entry.Version, adv.Range); known && !in {
					continue
				}
				out = append(out, ToolFinding{
					Tool: "npm-audit", Ecosystem: "npm", Package: name,
					Version: entry.Version,
					IDs:     []string{id}, Severity: severityLabel(adv.Severity), Fixed: fixed,
				})
			}
		}
	}
	sortFindings(out)
	if skipped > 0 {
		return out, fmt.Errorf("%w: %d finding(s) skipped", ErrUnresolvedVersion, skipped)
	}
	return out, nil
}

// inNPMRange says whether version is inside an npm audit range such as
// "<4.17.21" or ">=3.0.0 <3.5.0 || <2.0.0": sets of comparators joined by
// "||", each set a list of comparators that must all hold. known is false
// when the range or the version cannot be read; the caller then keeps the
// pair, because a lost pair would hide a finding that Flare missed.
func inNPMRange(v, rng string) (in, known bool) {
	if strings.TrimSpace(rng) == "" {
		return false, false
	}
	for _, set := range strings.Split(rng, "||") {
		all := true
		fields := strings.Fields(set)
		if len(fields) == 0 {
			return false, false
		}
		for _, c := range fields {
			if c == "*" {
				continue
			}
			op, bound := "=", c
			for _, o := range []string{"<=", ">=", "<", ">", "="} {
				if rest, ok := strings.CutPrefix(c, o); ok {
					op, bound = o, rest
					break
				}
			}
			cmp, err := version.Compare("npm", v, bound)
			if err != nil {
				return false, false
			}
			if !npmOpHolds(op, cmp) {
				all = false
			}
		}
		if all {
			return true, true
		}
	}
	return false, true
}

// npmOpHolds says whether a comparison result cmp (version against bound)
// meets the operator op.
func npmOpHolds(op string, cmp int) bool {
	switch op {
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	case ">=":
		return cmp >= 0
	}
	return cmp == 0
}

// ErrUnresolvedVersion is returned together with the findings that could be
// resolved, when the report names a node that package-lock.json does not have.
// Such a finding has no installed version to compare, so it is left out and
// the caller can see that the tool output was not fully used.
var ErrUnresolvedVersion = errors.New("npm audit node not found in package-lock.json")

// ---- osv-scanner ----

// OSVScanner scans a repo folder or an image.
type OSVScanner struct{}

func (OSVScanner) Name() string    { return "osv-scanner" }
func (OSVScanner) Available() bool { return available("osv-scanner") }

func (OSVScanner) Run(ctx context.Context, t Target) ([]ToolFinding, error) {
	switch t.Kind {
	case TargetRepo:
		out, err := runTool(ctx, "", "osv-scanner", "scan", "source", "-r", "--no-ignore", "--format", "json", t.Path)
		if err != nil {
			return nil, err
		}
		fnd, err := parseOSVScanner(out)
		return dropSkipped(t.Path, fnd), err
	case TargetImage:
		out, err := runTool(ctx, "", "osv-scanner", "scan", "image", "--format", "json", t.ImageRef)
		if err != nil {
			return nil, err
		}
		fnd, err := parseOSVScanner(out)
		for i := range fnd {
			fnd[i].Location = t.ImageRef
		}
		return fnd, err
	}
	return nil, nil
}

type osvScannerReport struct {
	Results []struct {
		Source   struct{ Path string } `json:"source"`
		Packages []struct {
			Package struct {
				Name      string `json:"name"`
				Version   string `json:"version"`
				Ecosystem string `json:"ecosystem"`
			} `json:"package"`
			Groups []struct {
				IDs         []string `json:"ids"`
				Aliases     []string `json:"aliases"`
				MaxSeverity string   `json:"max_severity"`
			} `json:"groups"`
		} `json:"packages"`
	} `json:"results"`
}

// parseOSVScanner reads `osv-scanner --format json`. One finding is made for
// each group of the scanner: a group is one vulnerability, and its IDs and
// aliases are the names that the databases give it. The scanner does not
// state a fixed version at this level, so Fixed stays empty.
func parseOSVScanner(data []byte) ([]ToolFinding, error) {
	var rep osvScannerReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("osv-scanner output: %w", err)
	}
	var out []ToolFinding
	for _, r := range rep.Results {
		for _, p := range r.Packages {
			for _, g := range p.Groups {
				out = append(out, ToolFinding{
					Tool: "osv-scanner", Ecosystem: p.Package.Ecosystem, Package: p.Package.Name,
					Version: p.Package.Version, Location: r.Source.Path,
					IDs: unionIDs(g.IDs, g.Aliases), Severity: scoreLabel(g.MaxSeverity),
				})
			}
		}
	}
	sortFindings(out)
	return out, nil
}

func unionIDs(lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, id := range l {
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// ---- govulncheck ----

// Govulncheck runs `govulncheck -json ./...` in each folder that has a go.mod.
// The harness does not install it; the builder runs
// `go install golang.org/x/vuln/cmd/govulncheck@v1.9.0` when it is missing.
type Govulncheck struct{}

func (Govulncheck) Name() string    { return "govulncheck" }
func (Govulncheck) Available() bool { return available("govulncheck") }

func (Govulncheck) Run(ctx context.Context, t Target) ([]ToolFinding, error) {
	if t.Kind != TargetRepo {
		return nil, nil
	}
	folders, err := foldersWith(t.Path, "go.mod")
	if err != nil {
		return nil, err
	}
	var all []ToolFinding
	for _, dir := range folders {
		out, err := runTool(ctx, dir, "govulncheck", "-json", "./...")
		if err != nil {
			return nil, err
		}
		fnd, err := parseGovulncheck(out)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		for i := range fnd {
			fnd[i].Location = filepath.Join(dir, "go.mod")
		}
		all = append(all, fnd...)
	}
	return all, nil
}

// parseGovulncheck reads the message stream of `govulncheck -json`: a
// sequence of JSON objects, each with one of the keys config, osv, finding or
// progress. A finding names a vulnerability (OSV ID) and a trace whose first
// frame is the vulnerable module with its version. The same module and
// vulnerability appear again at package and call level; they are one finding
// here, because Flare matches modules.
func parseGovulncheck(data []byte) ([]ToolFinding, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	aliases := map[string][]string{}
	type found struct{ osv, module, version, fixed string }
	var finds []found
	seen := map[found]bool{}
	for {
		var msg struct {
			OSV *struct {
				ID      string   `json:"id"`
				Aliases []string `json:"aliases"`
			} `json:"osv"`
			Finding *struct {
				OSV          string `json:"osv"`
				FixedVersion string `json:"fixed_version"`
				Trace        []struct {
					Module  string `json:"module"`
					Version string `json:"version"`
				} `json:"trace"`
			} `json:"finding"`
		}
		err := dec.Decode(&msg)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("govulncheck output: %w", err)
		}
		switch {
		case msg.OSV != nil:
			aliases[msg.OSV.ID] = msg.OSV.Aliases
		case msg.Finding != nil && len(msg.Finding.Trace) > 0:
			f := found{msg.Finding.OSV, msg.Finding.Trace[0].Module, msg.Finding.Trace[0].Version, msg.Finding.FixedVersion}
			if !seen[f] {
				seen[f] = true
				finds = append(finds, f)
			}
		}
	}
	out := make([]ToolFinding, 0, len(finds))
	for _, f := range finds {
		out = append(out, ToolFinding{
			Tool: "govulncheck", Ecosystem: "Go", Package: f.module, Version: f.version,
			IDs: unionIDs([]string{f.osv}, aliases[f.osv]), Fixed: f.fixed,
		})
	}
	sortFindings(out)
	return out, nil
}

// ---- brew vulns ----

// BrewVulns runs `brew vulns --json` for the installed formulae.
type BrewVulns struct{}

func (BrewVulns) Name() string    { return "brew-vulns" }
func (BrewVulns) Available() bool { return available("brew") }

func (BrewVulns) Run(ctx context.Context, t Target) ([]ToolFinding, error) {
	if t.Kind != TargetMac {
		return nil, nil
	}
	out, err := runTool(ctx, "", "brew", "vulns", "--json")
	if err != nil {
		return nil, err
	}
	return parseBrewVulns(out)
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// parseBrewVulns reads `brew vulns --json`. A fixed version that is a commit
// hash is not a release, so the first fixed version that is not a hash is
// used.
func parseBrewVulns(data []byte) ([]ToolFinding, error) {
	var rep struct {
		Findings []struct {
			Formula         string `json:"formula"`
			Version         string `json:"version"`
			Vulnerabilities []struct {
				ID            string   `json:"id"`
				Severity      string   `json:"severity"`
				Aliases       []string `json:"aliases"`
				FixedVersions []string `json:"fixed_versions"`
			} `json:"vulnerabilities"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("brew vulns output: %w", err)
	}
	var out []ToolFinding
	for _, f := range rep.Findings {
		for _, v := range f.Vulnerabilities {
			fixed := ""
			for _, fv := range v.FixedVersions {
				if !commitSHA.MatchString(fv) {
					fixed = fv
					break
				}
			}
			out = append(out, ToolFinding{
				Tool: "brew-vulns", Ecosystem: "Homebrew", Package: f.Formula, Version: f.Version,
				IDs: unionIDs([]string{v.ID}, v.Aliases), Severity: severityLabel(v.Severity), Fixed: fixed,
			})
		}
	}
	sortFindings(out)
	return out, nil
}

// ---- Docker Scout ----

// DockerScout runs `docker scout cves --format sarif <ref>`. It can need a
// Docker login and a running Docker daemon.
type DockerScout struct{}

func (DockerScout) Name() string    { return "docker-scout" }
func (DockerScout) Available() bool { return available("docker") }

func (DockerScout) Run(ctx context.Context, t Target) ([]ToolFinding, error) {
	if t.Kind != TargetImage {
		return nil, nil
	}
	out, err := runTool(ctx, "", "docker", "scout", "cves", "--format", "sarif", t.ImageRef)
	if err != nil {
		return nil, err
	}
	fnd, err := parseDockerScout(out)
	for i := range fnd {
		fnd[i].Location = t.ImageRef
	}
	return fnd, err
}

// parseDockerScout reads the SARIF file of Docker Scout. Each rule is a CVE
// and carries the fixed version and the severity in its properties. Each
// result names the package as a purl, in its location or else in the rule's
// "purls" property. Packages of an ecosystem that Flare does not cover
// (for example Maven) are skipped.
func parseDockerScout(data []byte) ([]ToolFinding, error) {
	var rep struct {
		Runs []struct {
			Tool struct {
				Driver struct {
					Rules []struct {
						ID         string `json:"id"`
						Properties struct {
							FixedVersion string   `json:"fixed_version"`
							Purls        []string `json:"purls"`
							Score        string   `json:"security-severity"`
							Severity     string   `json:"cvssV3_severity"`
						} `json:"properties"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID    string `json:"ruleId"`
				Locations []struct {
					Physical struct {
						Artifact struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("docker scout output: %w", err)
	}
	var out []ToolFinding
	seen := map[string]bool{}
	for _, run := range rep.Runs {
		rules := map[string]int{}
		for i, r := range run.Tool.Driver.Rules {
			rules[r.ID] = i
		}
		for _, res := range run.Results {
			var rule = struct {
				fixed, sev, score string
				purls             []string
			}{}
			if i, ok := rules[res.RuleID]; ok {
				p := run.Tool.Driver.Rules[i].Properties
				rule.fixed, rule.sev, rule.score, rule.purls = p.FixedVersion, p.Severity, p.Score, p.Purls
			}
			var purl string
			for _, l := range res.Locations {
				if strings.HasPrefix(l.Physical.Artifact.URI, "pkg:") {
					purl = l.Physical.Artifact.URI
					break
				}
			}
			if purl == "" && len(rule.purls) > 0 {
				purl = rule.purls[0]
			}
			eco, name, version, ok := parsePurl(purl)
			if !ok || seen[eco+"|"+name+"|"+version+"|"+res.RuleID] {
				continue
			}
			seen[eco+"|"+name+"|"+version+"|"+res.RuleID] = true
			sev := severityLabel(rule.sev)
			if sev == "" {
				sev = scoreLabel(rule.score)
			}
			fixed := rule.fixed
			if strings.EqualFold(fixed, "not fixed") {
				fixed = ""
			}
			out = append(out, ToolFinding{
				Tool: "docker-scout", Ecosystem: eco, Package: name, Version: version,
				IDs: []string{res.RuleID}, Severity: sev, Fixed: fixed,
			})
		}
	}
	sortFindings(out)
	return out, nil
}

// parsePurl splits a package URL into the feed's ecosystem, the package name
// and the version. ok is false for a purl of an ecosystem Flare does not cover.
func parsePurl(purl string) (eco, name, version string, ok bool) {
	rest, found := strings.CutPrefix(purl, "pkg:")
	if !found {
		return "", "", "", false
	}
	rest, query, _ := strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	typ, path, found := strings.Cut(rest, "/")
	if !found {
		return "", "", "", false
	}
	if i := strings.LastIndex(path, "@"); i >= 0 {
		version = path[i+1:]
		path = path[:i]
	}
	unescape := func(s string) string {
		if u, err := url.PathUnescape(s); err == nil {
			return u
		}
		return s
	}
	version = unescape(version)
	path = unescape(path)
	q, _ := url.ParseQuery(query)
	distroVersion := q.Get("os_version")
	if distroVersion == "" {
		distroVersion = q.Get("distro")
	}
	last := path[strings.LastIndex(path, "/")+1:]
	switch typ {
	case "npm":
		return "npm", path, version, true
	case "pypi":
		return "PyPI", path, version, true
	case "golang":
		return "Go", path, version, true
	case "deb":
		if !strings.HasPrefix(path, "debian/") {
			return "", "", "", false
		}
		eco = "Debian"
		if distroVersion != "" {
			eco += ":" + distroVersion
		}
		return eco, last, version, true
	case "apk":
		if !strings.HasPrefix(path, "alpine/") {
			return "", "", "", false
		}
		eco = "Alpine"
		if parts := strings.Split(distroVersion, "."); len(parts) >= 2 {
			eco += ":v" + parts[0] + "." + parts[1]
		}
		return eco, last, version, true
	}
	return "", "", "", false
}

func sortFindings(fs []ToolFinding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.Ecosystem != b.Ecosystem {
			return a.Ecosystem < b.Ecosystem
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return strings.Join(a.IDs, ",") < strings.Join(b.IDs, ",")
	})
}

// dropSkipped leaves out the findings of lock files under a folder that the
// repo walk skips (skipDirs). osv-scanner reads the whole repo, so without
// this a lock file that Flare never reads, such as a test input under
// testdata, would show as a finding that Flare missed. A location outside
// root is kept, because its folders are not part of the walk.
func dropSkipped(root string, fs []ToolFinding) []ToolFinding {
	var out []ToolFinding
	for _, f := range fs {
		rel, err := filepath.Rel(root, filepath.Dir(f.Location))
		skipped := false
		if err == nil && !strings.HasPrefix(rel, "..") {
			for _, part := range strings.Split(rel, string(filepath.Separator)) {
				skipped = skipped || skipDirs[part]
			}
		}
		if !skipped {
			out = append(out, f)
		}
	}
	return out
}
