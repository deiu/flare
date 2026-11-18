package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/release"
	"github.com/deiu/flare/internal/upload"
)

// userAgent names this program in its requests. The pipeline's name would
// mislabel them.
const userAgent = "flare-release"

func runUpload(c common, version string, stdout, stderr io.Writer) int {
	if version == "" {
		fmt.Fprintln(stderr, "flare-release upload: need --version")
		return exitUsage
	}
	if err := doUpload(c, version, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "flare-release upload:", err)
		return codeOf(err)
	}
	return exitOK
}

func doUpload(c common, version string, stdout, stderr io.Writer) error {
	cfg, err := release.LoadConfig(c.config)
	if err != nil {
		return err
	}
	creds, err := upload.LoadCredentials(c.credentials)
	if err != nil {
		return err
	}
	dir := filepath.Join("build", "release", version)
	// The record of the folder, not the committed one: step 10 of the
	// release copies it into release/ only after the upload (R679).
	record, err := release.LoadRecord(filepath.Join(dir, "releases.json"))
	if err != nil {
		return err
	}
	var entry *release.Release
	for i := range record {
		if record[i].Version == version {
			entry = &record[i]
		}
	}
	if entry == nil {
		return fmt.Errorf("%s has no release %s: run prepare first", filepath.Join(dir, "releases.json"), version)
	}
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
	dmg, err := read("Flare-" + version + ".dmg")
	if err != nil {
		return err
	}
	notes, err := read("notes.html")
	if err != nil {
		return err
	}
	appcast, err := read("appcast.xml")
	if err != nil {
		return err
	}
	if int64(len(dmg)) != entry.Length {
		return fmt.Errorf("the .dmg is not the file that the record names: another length")
	}
	if err := release.VerifyEd(entry.EdPublicKey, entry.EdSignature, dmg); err != nil {
		return err
	}

	endpoint, base := endpointOf(cfg), publicBaseOf(cfg)
	fc := fetch.New(fetch.Options{Concurrency: 2, Retries: 3, UserAgent: userAgent})
	client := upload.NewClient(endpoint, cfg.Bucket, creds, fc, time.Now)
	ctx := context.Background()

	// An appcast in the bucket with a higher build means that this checkout is
	// older than a release that is already out (R680).
	if b, found, err := client.Get(ctx, "appcast.xml"); err != nil {
		return err
	} else if found {
		top, err := newestBuild(b)
		if err != nil {
			return fmt.Errorf("read the appcast in the bucket: %w", err)
		}
		if top > entry.Build {
			return fmt.Errorf("%w: build %d against build %d", errBucketNewer, top, entry.Build)
		}
	}

	const (
		immutable = "public, max-age=31536000, immutable"
		hour      = "public, max-age=3600"
		fiveMin   = "public, max-age=300"
		dmgType   = "application/x-apple-diskimage"
	)
	files := []upload.ReleaseFile{
		{Key: "Flare-" + version + ".dmg", Body: dmg, ContentType: dmgType, CacheControl: immutable, Versioned: true},
		{Key: "notes/" + version + ".html", Body: notes, ContentType: "text/html; charset=utf-8", CacheControl: hour, Versioned: true, LengthOptional: true},
		{Key: "Flare.dmg", Body: dmg, ContentType: dmgType, CacheControl: fiveMin},
		{Key: "appcast.xml", Body: appcast, ContentType: "application/xml", CacheControl: fiveMin},
	}
	st, err := upload.PutRelease(ctx, client, files)
	for _, f := range st.Files {
		word := "sent"
		if f.Skipped {
			word = "skipped"
		}
		fmt.Fprintf(stdout, "%s %s\n", f.Key, word)
	}
	if err != nil {
		reportPartial(stderr, files, st)
		return err
	}
	if err := upload.CheckPublic(ctx, fc, base, files); err != nil {
		fmt.Fprintln(stderr, "Every file is in the bucket, but a public address does not answer as it should.")
		return err
	}
	fmt.Fprintf(stdout, "checked %d public addresses\n", len(files))
	return nil
}

// endpointOf is the S3 endpoint of the release account: the only host that
// the files and the signed requests go to (R683).
func endpointOf(cfg release.Config) string {
	if endpointForTests != "" {
		return endpointForTests
	}
	return "https://" + cfg.AccountID + ".r2.cloudflarestorage.com"
}

// publicBaseOf is the address that the HEAD checks go to, with a trailing
// slash.
func publicBaseOf(cfg release.Config) string {
	base := cfg.PublicURL
	if publicURLForTests != "" {
		base = publicURLForTests
	}
	return strings.TrimRight(base, "/") + "/"
}

// reportPartial says what this run did after a failure. The files go up in
// order, so the first ones were handled in this run and the rest were not
// reached; a file that an earlier run sent is in the bucket either way.
// appcast.xml is last, so while it is not there no app sees a release.
func reportPartial(w io.Writer, files []upload.ReleaseFile, st upload.ReleaseStats) {
	var in, out []string
	for i, f := range files {
		if i < len(st.Files) {
			in = append(in, f.Key)
		} else {
			out = append(out, f.Key)
		}
	}
	fmt.Fprintf(w, "Handled in this run (sent or already there): %s\n", listOrNone(in))
	fmt.Fprintf(w, "Not reached in this run: %s\n", listOrNone(out))
	fmt.Fprintln(w, "Run the upload again: files with the same bytes are skipped.")
}

func listOrNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

// newestBuild is the highest sparkle:version of an appcast.
func newestBuild(appcast []byte) (int, error) {
	var feed struct {
		Items []struct {
			Build string `xml:"version"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(appcast, &feed); err != nil {
		return 0, err
	}
	top := 0
	for _, it := range feed.Items {
		n, err := strconv.Atoi(strings.TrimSpace(it.Build))
		if err != nil {
			return 0, errors.New("an item has a version that is not a number")
		}
		top = max(top, n)
	}
	return top, nil
}
