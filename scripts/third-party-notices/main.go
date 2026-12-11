// Command third-party-notices writes app/Resources/THIRD_PARTY_NOTICES.txt:
// the license files of the code of others that the app bundle ships. The
// bundle holds flare-engine, which links the Go standard library and the Go
// modules below, and the app, which links Sparkle. Their licenses (MIT, BSD,
// Apache 2.0, ISC) ask that the notice go with each copy of the binary.
// scripts/build-app.sh copies the file into the bundle, and
// scripts/notices_test.go fails when a module of the engine is not in it.
//
// Run it from the repo root after a change of go.mod or of the Sparkle
// version, and after one swift build, which checks out Sparkle. The modules
// come last, so that the test can compare the end of the file:
//
//	go run ./scripts/third-party-notices
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const out = "app/Resources/THIRD_PARTY_NOTICES.txt"

// licenseName matches the files at the root of a module that a license asks
// to keep: the license itself, the NOTICE file of Apache 2.0, and the extra
// license files of a module that holds the code of others, such as
// LICENSE-3RD-PARTY.md of modernc.org/libc and SQLITE-LICENSE.
var licenseName = regexp.MustCompile(`(?i)^((licen[sc]e|copying|notice|unlicense)([.-][a-z0-9.-]+)?|[a-z0-9]+-licen[sc]e)$`)

// notLicense names the files that licenseName matches but that license no
// code: the logo of modernc.org/memory and the docs of a module.
var notLicense = map[string]bool{"LICENSE-LOGO": true, "LICENSE.docs": true}

type component struct {
	name, version, dir string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "third-party-notices: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	outPath := flag.String("out", out, "the file to write")
	modulesOnly := flag.Bool("modules-only", false, "write only the Go modules; scripts/notices_test.go compares them with the committed file")
	flag.Parse()
	mods, err := engineModules()
	if err != nil {
		return err
	}
	if *modulesOnly {
		var b bytes.Buffer
		if err := writeSections(&b, mods); err != nil {
			return err
		}
		return os.WriteFile(*outPath, b.Bytes(), 0o644)
	}
	goroot, err := output("go", "env", "GOROOT")
	if err != nil {
		return err
	}
	sparkle, err := sparkleVersion()
	if err != nil {
		return err
	}
	all := append([]component{
		// No version: it is the go command of the Mac that builds, which
		// differs between Macs, and its license text does not change.
		{"Go standard library and runtime", "", goroot},
		{"Sparkle", sparkle, "app/.build/checkouts/Sparkle"},
	}, mods...)

	var b bytes.Buffer
	b.WriteString("Third-party notices for Flare\n\n")
	b.WriteString("Flare is under the MIT License (LICENSE). The app bundle also holds the\n")
	b.WriteString("code of others, under the licenses below. scripts/third-party-notices\n")
	b.WriteString("writes this file.\n")
	if err := writeSections(&b, all); err != nil {
		return err
	}
	return os.WriteFile(*outPath, b.Bytes(), 0o644)
}

// writeSections writes one section for each component: a heading with the
// name and the version, then each license file in full.
func writeSections(b *bytes.Buffer, all []component) error {
	for _, c := range all {
		files, err := licenseFiles(c.dir)
		if err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		fmt.Fprintf(b, "\n\n==== %s ====\n", strings.TrimSpace(c.name+" "+c.version))
		for _, f := range files {
			text, err := os.ReadFile(filepath.Join(c.dir, f))
			if err != nil {
				return err
			}
			fmt.Fprintf(b, "\n-- %s --\n\n%s\n", f, strings.TrimRight(string(text), "\n"))
		}
	}
	return nil
}

// engineModules lists the modules that flare-engine links, the only Go
// binary in the app bundle. The other commands do not ship.
func engineModules() ([]component, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=Module", "./cmd/flare-engine")
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	seen := map[string]component{}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var p struct {
			Module *struct {
				Path, Version, Dir string
				Main               bool
			}
		}
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		if p.Module == nil || p.Module.Main {
			continue
		}
		seen[p.Module.Path] = component{p.Module.Path, p.Module.Version, p.Module.Dir}
	}
	mods := make([]component, 0, len(seen))
	for _, c := range seen {
		mods = append(mods, c)
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].name < mods[j].name })
	return mods, nil
}

// sparkleVersion reads the pinned version from Package.resolved, so the file
// names the version that the build really uses.
func sparkleVersion() (string, error) {
	data, err := os.ReadFile("app/Package.resolved")
	if err != nil {
		return "", err
	}
	var r struct {
		Pins []struct {
			Identity string
			State    struct{ Version string }
		}
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", err
	}
	for _, p := range r.Pins {
		if p.Identity == "sparkle" {
			return p.State.Version, nil
		}
	}
	return "", errors.New("no Sparkle pin in app/Package.resolved")
}

// licenseFiles fails when a folder has no license file, so a new dependency
// with an unusual layout is looked at by a person and never shipped without
// its notice.
func licenseFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && licenseName.MatchString(e.Name()) && !notLicense[e.Name()] {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no license file in %s", dir)
	}
	sort.Strings(files)
	return files, nil
}

func output(name string, args ...string) (string, error) {
	data, err := exec.Command(name, args...).Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(data)), nil
}
