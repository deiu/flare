// Command flare-release prepares and uploads a Flare release (R679 to R682).
// It is the only program that sends a request to the release bucket, and it
// sends nothing about the Mac: the release files, and HEAD requests to the
// public address of the downloads.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/deiu/flare/internal/release"
	"github.com/deiu/flare/internal/upload"
)

// Exit codes. A refusal is a release that must not go out as it is, which is
// not the same as a broken run, so the skill can tell them apart.
const (
	exitOK      = 0
	exitError   = 1
	exitRefused = 2
	exitUsage   = 64
)

// errBucketNewer is an appcast in the bucket that names a higher build than
// the release that is going up: an old checkout must never replace it (R680).
var errBucketNewer = errors.New("the appcast in the bucket names a newer build than this release")

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// endpointForTests and publicURLForTests let a test in this package point
// upload at a local stand-in. They are variables and not flags on purpose:
// a flag would let the shipped binary send the release files and signed
// requests to any host, which the convention inventory-stays-on-the-mac
// forbids (R683). Only _test.go files set them.
var (
	endpointForTests  string
	publicURLForTests string
)

// common holds the flags that the commands share. upload reads the record
// of build/release/<version>/, so it binds no --record.
type common struct {
	config, record, credentials string
}

func (c *common) bind(fs *flag.FlagSet, withRecord bool) {
	fs.StringVar(&c.config, "config", "release/config.json", "the release config")
	if withRecord {
		fs.StringVar(&c.record, "record", "release/releases.json", "the record of releases")
	}
	fs.StringVar(&c.credentials, "credentials", defaultCredentials(), "the key file of the release bucket")
}

func defaultCredentials() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "flare-release", "r2.credentials")
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: flare-release check|prepare|upload|site|sources [flags]")
		return exitUsage
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	var cmd func() int
	switch args[0] {
	case "check":
		c.bind(fs, true)
		cmd = func() int { return runCheck(c, stdout, stderr) }
	case "prepare":
		c.bind(fs, true)
		var p prepareArgs
		fs.StringVar(&p.version, "version", "", "the version, x.y.z")
		fs.StringVar(&p.app, "app", "", "the built Flare.app")
		fs.StringVar(&p.dmg, "dmg", "", "the stapled .dmg")
		fs.StringVar(&p.signature, "signature", "", "the EdDSA signature of the .dmg")
		fs.StringVar(&p.cert, "cert", "", "the leaf certificate, DER")
		fs.StringVar(&p.notes, "notes", "", "the notes file")
		cmd = func() int { return runPrepare(c, p, stdout, stderr) }
	case "upload":
		c.bind(fs, false)
		var version string
		fs.StringVar(&version, "version", "", "the version, x.y.z")
		cmd = func() int { return runUpload(c, version, stdout, stderr) }
	case "site":
		var version string
		fs.StringVar(&version, "version", "", "the version, x.y.z")
		cmd = func() int { return runSite(version, stdout, stderr) }
	case "sources":
		cmd = func() int { return runSources(stdout, stderr) }
	default:
		fmt.Fprintf(stderr, "flare-release: unknown command %q\n", args[0])
		return exitUsage
	}
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "flare-release: unexpected argument", fs.Arg(0))
		return exitUsage
	}
	return cmd()
}

// codeOf maps an error to an exit code: the refusals of the record and the
// bucket are 2, anything else 1.
func codeOf(err error) int {
	for _, r := range []error{release.ErrNotNewer, release.ErrTeam, release.ErrBothChanged,
		release.ErrVersionReused, upload.ErrVersionReused, errBucketNewer, release.ErrSignature} {
		if errors.Is(err, r) {
			return exitRefused
		}
	}
	return exitError
}

// runCheck is local only: it sends no request, so the owner can run it
// before anything else. It names every missing thing, not only the first.
func runCheck(c common, stdout, stderr io.Writer) int {
	var missing []string
	cfg, err := release.LoadConfig(c.config)
	if err != nil {
		missing = append(missing, fmt.Sprintf("config %s: %v", c.config, err))
	} else if cfg.EdPublicKey == "" {
		missing = append(missing, "config: ed_public_key is empty")
	}
	if _, err := upload.LoadCredentials(c.credentials); err != nil {
		missing = append(missing, fmt.Sprintf("key file %s: %v", c.credentials, err))
	}
	if _, err := release.LoadRecord(c.record); err != nil {
		missing = append(missing, fmt.Sprintf("record %s: %v", c.record, err))
	}
	for _, m := range missing {
		fmt.Fprintln(stderr, m)
	}
	if len(missing) > 0 {
		return exitError
	}
	fmt.Fprintln(stdout, "ok")
	return exitOK
}

// writeFile writes through a temp file and a rename, so a crash never leaves
// half a file where a later step looks for a mark.
func writeFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func runSite(version string, stdout, stderr io.Writer) int {
	if version == "" {
		fmt.Fprintln(stderr, "flare-release site: need --version")
		return exitUsage
	}
	const page = "site/index.html"
	b, err := os.ReadFile(page)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	out, err := release.SetSiteRelease(b, version)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if err := writeFile(page, out); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintln(stdout, "set", page, "to", version)
	return exitOK
}

func runSources(stdout, stderr io.Writer) int {
	md, err := os.ReadFile("internal/publish/NOTICE.md")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	out, err := release.NoticePage(md)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if err := writeFile("site/sources.html", out); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintln(stdout, "wrote site/sources.html")
	return exitOK
}
