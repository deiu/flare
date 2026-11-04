// Package appleos reads the macOS version and the Safari version from disk.
// Both come from property list files under a root folder (the real root is
// "/"), so the scan needs no command and no network. Safari is not in the
// product mapping; it is a fixed engine rule that it is exposed, because it
// opens internet content.
package appleos

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"howett.net/plist"

	"github.com/deiu/flare/internal/inventory"
)

// Ecosystem is the feed ecosystem of the macOS and Safari records.
const Ecosystem = "Flare:apple-os"

// KindOSInput is the Input kind of a system property list file.
const KindOSInput = "os"

// maxPlistSize keeps one huge file from using the memory budget of the engine.
const maxPlistSize = 8 << 20

// Result is what one scan of the system files found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each file that could not be read and the problem. One bad
	// file never stops the scan.
	Errors []string
	// Inputs are the files that were read.
	Inputs []inventory.Input
}

// Scan reads macOS and Safari under root. A missing file is not an error: a
// Mac without Safari simply has no Safari component.
//
// A Rapid Security Response adds ProductVersionExtra such as "(a)" to
// SystemVersion.plist. The version stays the plain ProductVersion, because the
// feed names releases by that number.
func Scan(root string) (Result, error) {
	var res Result
	read(&res, filepath.Join(root, "System", "Library", "CoreServices", "SystemVersion.plist"),
		"ProductVersion", "macOS", inventory.Exposure{})
	read(&res, filepath.Join(root, "Applications", "Safari.app", "Contents", "Info.plist"),
		"CFBundleShortVersionString", "Safari", inventory.Exposure{Exposed: true, Reason: "opens internet content"})
	return res, nil
}

func read(res *Result, path, key, name string, exp inventory.Exposure) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	if fi.Size() > maxPlistSize {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: file is larger than %d bytes", path, maxPlistSize))
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		res.Errors = append(res.Errors, path+": "+err.Error())
		return
	}
	var doc map[string]any
	if _, err := plist.Unmarshal(data, &doc); err != nil {
		res.Errors = append(res.Errors, path+": "+err.Error())
		return
	}
	version, _ := doc[key].(string)
	if version == "" {
		res.Errors = append(res.Errors, path+": no "+key)
		return
	}
	c := inventory.Component{
		Kind: inventory.KindOS, Ecosystem: Ecosystem, Name: name, Version: version,
		SourceID: name, Location: inventory.Location{Path: path}, Exposure: exp,
	}
	res.Components = append(res.Components, c)
	res.Inputs = append(res.Inputs, inventory.Input{
		Path: path, Kind: KindOSInput, Components: []inventory.Component{c},
		Fingerprint: strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10),
	})
}
