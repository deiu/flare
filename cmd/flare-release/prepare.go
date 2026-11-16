package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"

	"github.com/deiu/flare/internal/release"
)

type prepareArgs struct {
	version, app, dmg, signature, cert, notes string
}

// now is the date of a new entry. A test replaces it.
var now = time.Now

// appInfo is what the release tool reads from the built app. FlareCommit is
// the commit that the build script wrote into the bundle (R677).
type appInfo struct {
	Version string `plist:"CFBundleShortVersionString"`
	Build   string `plist:"CFBundleVersion"`
	Commit  string `plist:"FlareCommit"`
	EdKey   string `plist:"SUPublicEDKey"`
}

func runPrepare(c common, a prepareArgs, stdout, stderr io.Writer) int {
	// A slice, so that the flag named in the message is always the first
	// one that is missing, in the order of the usage.
	for _, f := range []struct{ name, value string }{{"--version", a.version}, {"--app", a.app},
		{"--dmg", a.dmg}, {"--signature", a.signature}, {"--cert", a.cert}, {"--notes", a.notes}} {
		if f.value == "" {
			fmt.Fprintln(stderr, "flare-release prepare: need", f.name)
			return exitUsage
		}
	}
	dir, err := prepare(c, a)
	if err != nil {
		fmt.Fprintln(stderr, "flare-release prepare:", err)
		return codeOf(err)
	}
	fmt.Fprintln(stdout, "prepared", dir)
	return exitOK
}

// prepare checks everything first and writes nothing until the last check
// has passed, so a refusal leaves no folder. The appcast is written last: it
// is the mark that a release is prepared, and a build script that finds it
// never builds the version again (R682). It never writes release/ (R679).
func prepare(c common, a prepareArgs) (string, error) {
	cfg, err := release.LoadConfig(c.config)
	if err != nil {
		return "", err
	}
	if cfg.EdPublicKey == "" {
		return "", fmt.Errorf("%s has no ed_public_key", c.config)
	}
	info, err := readApp(a.app)
	if err != nil {
		return "", err
	}
	if info.Version != a.version {
		return "", fmt.Errorf("the app is version %q, not %q", info.Version, a.version)
	}
	build, err := strconv.Atoi(info.Build)
	if err != nil || build <= 0 {
		return "", fmt.Errorf("the app build %q is not a number", info.Build)
	}
	if info.Commit == "" || strings.HasSuffix(info.Commit, "-dirty") {
		return "", fmt.Errorf("the app was built from the commit %q, which is not a clean commit", info.Commit)
	}
	// A different key in the app would make every installed app refuse the
	// update, so it is a refusal and not only an error.
	if info.EdKey != cfg.EdPublicKey {
		return "", fmt.Errorf("%w: the app holds another public key than %s", release.ErrSignature, c.config)
	}
	dmg, err := os.ReadFile(a.dmg)
	if err != nil {
		return "", err
	}
	if err := release.VerifyEd(cfg.EdPublicKey, a.signature, dmg); err != nil {
		return "", err
	}
	der, err := os.ReadFile(a.cert)
	if err != nil {
		return "", err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", fmt.Errorf("read the certificate: %w", err)
	}
	team := ""
	if len(cert.Subject.OrganizationalUnit) > 0 {
		team = cert.Subject.OrganizationalUnit[0]
	}
	notes, err := release.ReadNotes(a.notes)
	if err != nil {
		return "", err
	}
	record, err := release.LoadRecord(c.record)
	if err != nil {
		return "", err
	}
	certSum := sha256.Sum256(cert.Raw)
	dmgSum := sha256.Sum256(dmg)
	next := release.Release{
		Version: a.version, Build: build, Commit: info.Commit, Date: now().UTC(),
		Length: int64(len(dmg)), SHA256: hex.EncodeToString(dmgSum[:]),
		EdSignature: a.signature, EdPublicKey: cfg.EdPublicKey,
		CertSHA256: hex.EncodeToString(certSum[:]), CertName: cert.Subject.CommonName, TeamID: team,
		MinimumSystemVersion: cfg.MinimumSystemVersion, Notes: notes,
	}
	updated, _, err := release.Add(record, next, cfg.TeamID)
	if err != nil {
		return "", err
	}
	// Add keeps an entry that is already in the record it was given. This
	// record is the committed one, which gets the entry only at step 10 of the
	// release, so a rerun before step 10 adds the entry again with a new date;
	// the bytes, the signature and the notes file are the same.
	entry := updated[len(updated)-1]
	appcast, err := release.Appcast(cfg, updated)
	if err != nil {
		return "", err
	}
	dir := filepath.Join("build", "release", a.version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := release.WriteRecord(filepath.Join(dir, "releases.json"), updated); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(dir, "notes.html"), release.NotesPage(entry.Version, entry.Notes)); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(dir, "appcast.xml"), appcast); err != nil {
		return "", err
	}
	return dir, nil
}

func readApp(app string) (appInfo, error) {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return appInfo{}, err
	}
	var info appInfo
	if _, err := plist.Unmarshal(b, &info); err != nil {
		return appInfo{}, fmt.Errorf("read the app's Info.plist: %w", err)
	}
	return info, nil
}
