package dryrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // the driver of internal/edb, registered here too

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// ErrNoRealDatabase means the real engine data folder has no database yet, so
// there is nothing to copy.
var ErrNoRealDatabase = errors.New("dryrun: the real engine database does not exist")

// realView is what prepare reads from the real database: the chosen code
// folders and the saved scan (nil when no scan has finished). Both reads go
// through internal/edb's read-only open, as `flare-engine last` does.
type realView struct {
	Folders []string
	Out     *finding.Output
	Things  []things.Thing
}

func readReal(dataDir string) (realView, error) {
	db, err := edb.OpenReadOnly(filepath.Join(dataDir, "engine.db"))
	if errors.Is(err, edb.ErrNoDatabase) {
		return realView{}, ErrNoRealDatabase
	}
	if err != nil {
		return realView{}, err
	}
	defer db.Close()
	var v realView
	s, err := db.Settings()
	if err != nil {
		return v, err
	}
	v.Folders = s.Folders
	body, ok, err := db.LastOutput()
	if err != nil || !ok {
		return v, err
	}
	out, th, err := decodeOutput(body)
	if err != nil {
		return v, fmt.Errorf("the saved scan cannot be read: %w", err)
	}
	v.Out, v.Things = &out, th
	return v, nil
}

// decodeOutput decodes the JSON of a scan and its things.
func decodeOutput(body []byte) (finding.Output, []things.Thing, error) {
	var out finding.Output
	if err := json.Unmarshal(body, &out); err != nil {
		return out, nil, err
	}
	var th []things.Thing
	if len(out.Things) > 0 {
		if err := json.Unmarshal(out.Things, &th); err != nil {
			return out, nil, err
		}
	}
	return out, th, nil
}

// readOnlyDSN opens a file read-only through a proper file URI, so a path
// with a space or a question mark is not misread. It uses query_only and not
// mode=ro, as internal/edb does: a mode=ro connection leaves the -wal and
// -shm files of a WAL database behind when it closes, a query_only one
// deletes them.
func readOnlyDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	return u.String() + "?_pragma=busy_timeout(5000)&_pragma=query_only(1)"
}

// copySourceDSN is the read-only open for VACUUM INTO, which query_only
// refuses. mode=ro leaves new -wal and -shm files in the real data folder when
// it closes a database that had none, so then the database is opened
// immutable: with no WAL file all its data is in the main file, and an
// immutable open makes no file and takes no lock. With a WAL file (the app has
// the database open) mode=ro must be used to read the WAL; it creates nothing
// then, because the files exist.
func copySourceDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	if _, err := os.Stat(path + "-wal"); err != nil {
		return u.String() + "?immutable=1"
	}
	return u.String() + "?mode=ro&_pragma=busy_timeout(5000)"
}

// copyDatabase copies the real database into dst with VACUUM INTO, from a
// read-only connection. VACUUM INTO writes a new, consistent file and never
// writes the source, and it needs no lock that would stop the app.
func copyDatabase(ctx context.Context, sb sandbox, realDB, dst string) error {
	if err := sb.check(dst); err != nil {
		return err
	}
	if _, err := os.Stat(realDB); err != nil {
		return ErrNoRealDatabase
	}
	db, err := sql.Open("sqlite", copySourceDSN(realDB))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(dst, "'", "''")+"'")
	return err
}

// sandboxDatabase makes the run's database from the copy: it opens the copy
// with internal/edb once, so that a database of an older build gets every
// table, empties each table that holds scan state or settings, and writes the
// settings of the run. A table that TableClasses does not name stops the
// run, because it could hold old state.
func sandboxDatabase(ctx context.Context, sb sandbox, dbPath string, s edb.Settings) error {
	if err := sb.check(dbPath); err != nil {
		return err
	}
	e, err := edb.Open(dbPath)
	if err != nil {
		return err
	}
	if err := e.Close(); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	tables, err := tableNames(ctx, db)
	if err == nil {
		err = clearScanState(ctx, db, tables)
	}
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	e, err = edb.Open(dbPath)
	if err != nil {
		return err
	}
	if err := e.SaveSettings(s); err != nil {
		e.Close()
		return err
	}
	return e.Close()
}

func tableNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// ErrUnknownTable means the database has a table that TableClasses does not
// name.
var ErrUnknownTable = errors.New("dryrun: the engine database has a table that the dry run does not know")

func clearScanState(ctx context.Context, db *sql.DB, tables []string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range tables {
		switch TableClasses[t] {
		case ClassScan, ClassSettings:
			if _, err := tx.ExecContext(ctx, `DELETE FROM "`+t+`"`); err != nil {
				return err
			}
		case ClassFeed, ClassOwner:
		default:
			return fmt.Errorf("%w: %s", ErrUnknownTable, t)
		}
	}
	return tx.Commit()
}

// mentionsRun searches the real database, read-only, for the run folder (in
// each given spelling) in every column of every table that is not feed data,
// and returns one line for each place that has it. It reads the schema of the
// real database, so a table that a later build adds is searched too. A feed
// table is skipped: it holds records, not paths, and it is large.
func mentionsRun(ctx context.Context, realDB string, runDirs []string) ([]string, error) {
	if _, err := os.Stat(realDB); err != nil {
		return nil, ErrNoRealDatabase
	}
	db, err := sql.Open("sqlite", readOnlyDSN(realDB))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tables, err := tableNames(ctx, db)
	if err != nil {
		return nil, err
	}
	var hits []string
	for _, t := range tables {
		if TableClasses[t] == ClassFeed {
			continue
		}
		cols, err := columnNames(ctx, db, t)
		if err != nil {
			return nil, err
		}
		for _, c := range cols {
			for _, dir := range runDirs {
				var n int
				q := `SELECT count(*) FROM "` + t + `" WHERE instr(CAST("` + c + `" AS TEXT), ?) > 0`
				if err := db.QueryRowContext(ctx, q, dir).Scan(&n); err != nil {
					return nil, err
				}
				if n > 0 {
					hits = append(hits, fmt.Sprintf("the real database table %s, column %s, has %d row(s) with a path of the run folder", t, c, n))
					break
				}
			}
		}
	}
	return hits, nil
}

func columnNames(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		cols = append(cols, n)
	}
	return cols, rows.Err()
}

// Counts are the numbers of one scan that a run compares: the things by time
// word, the findings and the done things.
type Counts struct {
	Things   map[string]int `json:"things"`
	Findings int            `json:"findings"`
	Done     int            `json:"done"`
}

func countsOf(out finding.Output, th []things.Thing, done []things.Done) Counts {
	c := Counts{Things: map[string]int{}, Findings: len(out.Findings), Done: len(done)}
	for _, t := range th {
		c.Things[t.When]++
	}
	return c
}

// repoFindings counts the package findings under one repo folder. The same
// count of the real saved scan and of the baseline scan, for a repo and its
// copy, shows whether the copy reproduces the repo.
func repoFindings(out finding.Output, repo string) int {
	n := 0
	for _, f := range out.Findings {
		l := f.Component.Location
		if f.Component.Kind != inventory.KindPackage {
			continue
		}
		p := l.Group
		if p == "" {
			p = l.Repo
		}
		if p == "" {
			p = filepath.Dir(l.Path)
		}
		if inside(repo, p) {
			n++
		}
	}
	return n
}
