package engine

// This file works out the Go that builds a go.mod, so that the standard
// library of the module can be matched at that version and not at the go line
// (ruling R58, which refines R50). It reads files only and starts no process.

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// LocalGo is a go command that the person can type: the version of its GOROOT
// ("go1.25.0", or "" when it cannot be read) and its effective GOTOOLCHAIN
// setting.
type LocalGo struct {
	Version   string
	Toolchain string
}

// localGos finds the go commands that the person can type: the candidates of
// the usual install places, without the SDKs in ~/sdk/go* (downloaded by the
// ~/go/bin/go1.x wrappers) and the toolchains of the module cache, because
// nobody types those as `go`. Two paths with the same real path count once.
func localGos(home string) []LocalGo {
	sdk := filepath.Join(home, "sdk") + string(filepath.Separator)
	configDir, _ := os.UserConfigDir()
	seen := map[string]bool{}
	var out []LocalGo
	for _, c := range goCandidatesFunc(home, "") {
		real, err := filepath.EvalSymlinks(c)
		if err != nil || seen[real] || home != "" && strings.HasPrefix(real, sdk) {
			continue
		}
		seen[real] = true
		ver, _ := goVersionOf(real)
		out = append(out, LocalGo{Version: ver, Toolchain: toolchainSetting(os.Getenv, configDir, filepath.Dir(filepath.Dir(real)))})
	}
	return out
}

// toolchainSetting returns the GOTOOLCHAIN setting of the go command with the
// given GOROOT, in the order that the go command uses: the environment
// variable, the user's go env file (GOENV, else the go folder of the user
// config folder), the go.env file of the GOROOT, else "auto".
func toolchainSetting(getenv func(string) string, configDir, goroot string) string {
	if v := getenv("GOTOOLCHAIN"); v != "" {
		return v
	}
	userEnv := getenv("GOENV")
	if userEnv == "" && configDir != "" {
		userEnv = filepath.Join(configDir, "go", "env")
	}
	for _, p := range []string{userEnv, filepath.Join(goroot, "go.env")} {
		if p == "" {
			continue
		}
		if v := envFileValue(p, "GOTOOLCHAIN"); v != "" {
			return v
		}
	}
	return "auto"
}

// envFileValue returns the last value of key in a go env file ("KEY=value"
// lines, "#" comments), or "" when the file or the key is not there.
func envFileValue(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var val string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && k == key {
			val = v
		}
	}
	return val
}

// followsNewest says whether a GOTOOLCHAIN setting lets the go command pick a
// newer Go than its own, when go.mod asks for one.
func followsNewest(setting string) bool {
	return setting == "auto" || strings.HasSuffix(setting, "+auto")
}

// resolveStdlib gives the standard library of each go.mod the version of the Go
// that builds the module, and sets DepInfo.StdlibBuild. Flare cannot know which
// go command the person types, so it does this only when the answer is the
// same for every local Go: there is at least one, each lets the toolchain
// follow go.mod, and each builds the module with the same version (the higher
// of its own and what go.mod needs). Otherwise the component keeps the go line
// and the match stays not sure (ruling R50). The result is a copy; the
// components and their DepInfo, which the scan cache shares, are not changed.
func resolveStdlib(comps []inventory.Component, locals []LocalGo, readFile func(string) ([]byte, error)) []inventory.Component {
	out := make([]inventory.Component, len(comps))
	copy(out, comps)
	if len(locals) == 0 {
		return out
	}
	for i, c := range out {
		if c.Kind != inventory.KindPackage || c.Ecosystem != "Go" || c.Name != "stdlib" || filepath.Base(c.Location.Path) != "go.mod" {
			continue
		}
		b, err := readFile(c.Location.Path)
		if err != nil {
			continue
		}
		need, parsed := goModNeeds(b)
		if !parsed {
			continue
		}
		build, ok := "", true
		for _, l := range locals {
			v, vok := buildGo(l, need)
			if !vok || build != "" && v != build {
				ok = false
				break
			}
			build = v
		}
		if !ok || build == "" {
			continue
		}
		var d inventory.DepInfo
		if c.Dep != nil {
			d = *c.Dep
		}
		d.StdlibBuild = true
		out[i].Dep = &d
		out[i].Version = build
	}
	return out
}

// buildGo returns the version, as "1.25.0", with which l builds a module that
// needs the Go version need ("" when go.mod names none).
func buildGo(l LocalGo, need string) (string, bool) {
	if !followsNewest(l.Toolchain) || l.Version == "" {
		return "", false
	}
	own := strings.TrimPrefix(l.Version, "go")
	if _, err := version.Compare("Go:toolchain", own, own); err != nil {
		return "", false
	}
	if need == "" {
		return own, true
	}
	c, err := version.Compare("Go:toolchain", need, own)
	if err != nil {
		return "", false
	}
	if c > 0 {
		// A need without a patch number ("1.28") makes the go command download
		// a toolchain whose patch release Flare cannot know: not certain.
		if strings.Count(need, ".") < 2 {
			return "", false
		}
		return need, true
	}
	return own, true
}
