package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// buildStamp gives the stamp of the engine build that runs: the SHA-256 of
// its executable, or "" when the executable cannot be read. The scan caches
// and the stored things carry it, so a new build makes its matches and
// things again by itself (edb.UseCacheStamps). Tests replace it, so that
// the stamp does not depend on the test binary.
var buildStamp = executableStamp

// startExecutable is the executable of this process, opened when the
// package loads. An app update replaces the file under a long-lived process
// (flare-engine mcp); the open file still reads the old content, so the
// stamp stays the one of the code that runs. It is nil when the file cannot
// be opened.
var startExecutable = openExecutable()

func openExecutable() *os.File {
	path, err := os.Executable()
	if err != nil {
		return nil
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	return f
}

// executableStamp hashes the executable once per process, at the first scan,
// so that a command that does not scan pays nothing for it.
var executableStamp = sync.OnceValue(func() string {
	return hashFile(startExecutable)
})

// hashFile returns the SHA-256 of f in hex, or "" when f is nil or cannot be
// read. The caller takes "" as an unknown build.
func hashFile(f *os.File) string {
	if f == nil {
		return ""
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<62)); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// thingsStamp is the stamp of the rules that make the things: the slow
// cache version and the build stamp. It is "" when the build is unknown, and
// the things step then takes the stored things as made by other rules.
// Because of the colon, the "34" that an older database stores equals no
// stamp.
func thingsStamp() string {
	build := buildStamp()
	if build == "" {
		return ""
	}
	return strconv.Itoa(slowCacheVersion) + ":" + build
}
