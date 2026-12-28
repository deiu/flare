// Package agent gives the user's local agent (Claude Code, Cursor, Codex,
// Grok Build) access to Flare's findings over an MCP server on stdio (engine
// design 12). Access is off by default; a person turns it on in a terminal.
// This file holds the settings store and the typed confirmation that guards
// every command that acts for the owner.
package agent

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/lock"
)

// ErrNoTerminal means a command that acts for the owner ran with no terminal
// on stdin. Engine design 12.6: a person must type the confirmation, so that
// an honest agent with a shell does not run the command by accident.
var ErrNoTerminal = errors.New("agent: this command needs a person at a terminal")

// ErrNotConfirmed means the person did not type yes.
var ErrNotConfirmed = errors.New("agent: not confirmed")

// Warning is what `flare-engine agent enable` shows before it asks (engine
// design 12.2): the agent's AI provider receives the findings and the
// names in them. Paragraphs 1 to 3 say the same as AgentModel.warning in
// app/Sources/FlareKit/Settings/AgentModel.swift; paragraph 4 names the way
// off in a terminal. When one changes, change the other (R782).
const Warning = `An agent on this Mac, such as Claude Code, Cursor, Codex or Grok Build, can
then read Flare's results. They hold the names of your apps, packages and
repos.

The agent sends what it reads to its AI provider, so these names leave this
Mac.

The agent can also start a scan and hide a finding. It cannot change your
settings or folders.

Turn it off at any time with: flare-engine agent disable
`

// Confirm asks a person to type yes. With no terminal it returns
// ErrNoTerminal before it prints anything; any answer other than the word
// yes returns ErrNotConfirmed, so a stray y or Enter never turns a setting
// on.
func Confirm(in io.Reader, out io.Writer, isTerminal bool, prompt string) error {
	if !isTerminal {
		return ErrNoTerminal
	}
	fmt.Fprint(out, prompt)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimSpace(line) != "yes" {
		return ErrNotConfirmed
	}
	return nil
}

// IsTerminal reports whether f is a terminal. It asks the terminal driver
// for its settings, which only a terminal has; a pipe or a file, as an
// agent's shell gives, fails the call.
func IsTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TIOCGETA)
	return err == nil
}

// LoadSettings returns the stored settings. It reads without engine.lock, so
// a running scan never blocks it. A data folder with no database has the
// defaults: agent access off and no folders.
func LoadSettings(o engine.Options) (edb.Settings, error) {
	var s edb.Settings
	err := readDB(o, func(db *edb.DB) error {
		var err error
		s, err = db.Settings()
		return err
	})
	if errors.Is(err, edb.ErrNoDatabase) {
		return edb.Settings{}, nil
	}
	return s, err
}

// SetAccess turns agent access on or off. The caller has confirmed with a
// person before it turns access on (engine design 12.3).
func SetAccess(o engine.Options, on bool, now time.Time) error {
	return writeSettings(o, func(s *edb.Settings) error {
		s.AgentAccess = on
		s.AgentAccessSince = time.Time{}
		if on {
			s.AgentAccessSince = now
		}
		return nil
	})
}

// SetScanWorktrees turns the scan of linked Git worktrees on or off (ruling
// R659). Off is the default. The caller has confirmed with a person, because
// the setting decides what the owner's and the agent's scans read.
func SetScanWorktrees(o engine.Options, on bool) error {
	return writeSettings(o, func(s *edb.Settings) error {
		s.ScanWorktrees = on
		return nil
	})
}

// SetFolders stores the code folders that a scan given none reads. Each is
// stored as an absolute path, because the MCP server starts in whatever
// folder the agent runs in.
//
// Only a folder that is not stored yet must exist and be a folder (ruling
// R254). The app sends the whole list on every change, so a stored folder on
// an unplugged volume, or a project folder that was deleted, would otherwise
// block every later add and every remove. The scan reports such a folder on
// its own.
func SetFolders(o engine.Options, folders []string) error {
	abs := make([]string, 0, len(folders))
	for _, f := range folders {
		a, err := filepath.Abs(f)
		if err != nil {
			return err
		}
		abs = append(abs, a)
	}
	return writeSettings(o, func(s *edb.Settings) error {
		// The check reads the stored list under engine.lock, so it judges
		// against the list that this write replaces.
		for _, a := range abs {
			if slices.Contains(s.Folders, a) {
				continue
			}
			info, err := os.Stat(a)
			if err != nil {
				return fmt.Errorf("%w: folder %s: %w", engine.ErrBadOptions, a, err)
			}
			if !info.IsDir() {
				return fmt.Errorf("%w: %s is not a folder", engine.ErrBadOptions, a)
			}
		}
		s.Folders = abs
		return nil
	})
}

// SetExcludedFolders stores the folders inside the code folders that no scan
// reads (ruling R843), each as an absolute path, in the order given. Only a
// folder that is not stored yet must exist and be a folder, as for the code
// folders (ruling R254): a stored excluded folder that is gone stays until
// the person removes it, and it blocks no later change.
func SetExcludedFolders(o engine.Options, folders []string) error {
	abs := make([]string, 0, len(folders))
	for _, f := range folders {
		a, err := filepath.Abs(f)
		if err != nil {
			return err
		}
		if !slices.Contains(abs, a) {
			abs = append(abs, a)
		}
	}
	return writeSettings(o, func(s *edb.Settings) error {
		for _, a := range abs {
			if slices.Contains(s.ExcludedFolders, a) {
				continue
			}
			info, err := os.Stat(a)
			if err != nil {
				return fmt.Errorf("%w: folder %s: %w", engine.ErrBadOptions, a, err)
			}
			if !info.IsDir() {
				return fmt.Errorf("%w: %s is not a folder", engine.ErrBadOptions, a)
			}
		}
		s.ExcludedFolders = abs
		return nil
	})
}

// writeSettings changes the stored settings under engine.lock, because only
// one engine process may write the database.
func writeSettings(o engine.Options, change func(*edb.Settings) error) error {
	return withLock(o, func(db *edb.DB) error {
		s, err := db.Settings()
		if err != nil {
			return err
		}
		if err := change(&s); err != nil {
			return err
		}
		return db.SaveSettings(s)
	})
}

// withLock runs fn with engine.lock held and the engine database open.
func withLock(o engine.Options, fn func(db *edb.DB) error) error {
	if o.DataDir == "" {
		return fmt.Errorf("%w: the data folder must be set", engine.ErrBadOptions)
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return err
	}
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		return err
	}
	defer release()
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}

// readDB opens the engine database read-only and without engine.lock. The
// MCP server reads this way: it lives for a whole agent session, and holding
// the lock would stop the owner's scans and marks; SQLite in WAL mode lets a
// reader work beside the one writer. Read-only, it creates no folder or file
// and changes nothing, whatever the agent asks. A missing database is
// edb.ErrNoDatabase.
func readDB(o engine.Options, fn func(db *edb.DB) error) error {
	if o.DataDir == "" {
		return fmt.Errorf("%w: the data folder must be set", engine.ErrBadOptions)
	}
	db, err := edb.OpenReadOnly(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}
