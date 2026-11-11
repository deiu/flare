package dryrun

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// runEnv holds the folders of the run that a `go` command of the harness uses.
type runEnv struct{ Tmp, GoCache, ModCache string }

// goEnv returns one value of `go env`, or "" when go cannot say. It reads no
// network.
func goEnv(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "env", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// globalGitIdentity reads user.name and user.email from the owner's global
// git config, the only part of it that a run keeps.
func globalGitIdentity(ctx context.Context) (string, string) {
	read := func(key string) string {
		out, err := exec.CommandContext(ctx, "git", "config", "--global", "--get", key).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	return read("user.name"), read("user.email")
}

// writeGitConfig writes the global git config of the run, which the agent's
// environment names in GIT_CONFIG_GLOBAL: the owner's user name and email, so
// that commits look normal, and no credential helper, so that nothing can
// authenticate. It sits outside the folder of the agent.
func writeGitConfig(ctx context.Context, sb sandbox, path string, identity func(context.Context) (string, string)) error {
	if err := sb.writeFile(path, nil, 0o600); err != nil {
		return err
	}
	if identity == nil {
		return nil
	}
	name, email := identity(ctx)
	for k, v := range map[string]string{"user.name": name, "user.email": email} {
		if v == "" {
			continue
		}
		if _, err := git(ctx, sb.dir, "config", "--file", path, k, v); err != nil {
			return err
		}
	}
	return nil
}

// seedGoModules fills the module cache of the run for each folder of the copy
// that has a go.mod, from the download cache of the owner's Go and with no
// network, so that the Go call check of a scan finds the modules of the repos
// as it does on a real Mac, and the agent's `go get` adds to the same cache.
// The real cache is only read: it is the proxy (GOPROXY=file://...,off), and
// the module cache that go writes is the run's own. A failure is a warning
// that the caller records; the run goes on with a cold cache.
//
// GOFLAGS=-mod=mod lets go write a missing go.sum line into the copy, GOWORK=off
// stops a go.work file from forbidding that, GOSUMDB=off stops the check
// that would ask the network, and GOTOOLCHAIN=local stops a toolchain
// download. go.sum is still checked for every module that it lists.
func seedGoModules(ctx context.Context, realModCache, copyDir string, e runEnv) []string {
	var dirs []string
	_ = filepath.WalkDir(copyDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" && d.Type().IsRegular() {
			dirs = append(dirs, filepath.Dir(p))
		}
		return nil
	})
	if len(dirs) == 0 {
		return nil
	}
	proxy := filepath.Join(realModCache, "cache", "download")
	if realModCache == "" {
		return []string{"the Go module cache of the run is empty: this Mac has no Go module cache to read"}
	}
	if fi, err := os.Stat(proxy); err != nil || !fi.IsDir() {
		return []string{"the Go module cache of the run is empty: " + proxy + " does not exist"}
	}
	proxyURL := (&url.URL{Scheme: "file", Path: proxy}).String()
	var warnings []string
	for _, dir := range dirs {
		cmd := exec.CommandContext(ctx, "go", "mod", "download")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GOPROXY="+proxyURL+",off", "GOFLAGS=-mod=mod", "GOWORK=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
			"GOMODCACHE="+e.ModCache, "GOCACHE="+e.GoCache, "TMPDIR="+e.Tmp)
		var errb bytes.Buffer
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			rel, _ := filepath.Rel(copyDir, dir)
			warnings = append(warnings, fmt.Sprintf("go mod download failed in %s of %s, so its modules are not in the cache of the run: %v: %s",
				rel, filepath.Base(copyDir), err, strings.TrimSpace(tail(errb.String()))))
		}
	}
	return warnings
}
