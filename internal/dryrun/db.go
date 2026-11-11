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
	"regexp"
	"slices"
	"sort"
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

// realView is what prepare reads from the database copy before its scan
// state is emptied: the chosen code folders and the saved scan (nil when no
// scan has finished). Reading the copy and not the real file means that the
// real database is opened once, by copyDatabase, and that the choices and
// the repos come from the same moment as the copy.
type realView struct {
	Folders []string
	Out     *finding.Output
	Things  []things.Thing
}

func readCopy(dbPath string) (realView, error) {
	db, err := edb.OpenReadOnly(dbPath)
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

// openReal opens the real database for reading only, in one of three ways
// that never write the real folder (R624, and R634 for the third):
//
//   - no -wal file: immutable=1. All data is in the main file, and an
//     immutable open makes no file and takes no lock. A mode=ro open would
//     leave new -wal and -shm files behind.
//   - a -wal and a -shm file: a process (the app) has the database open, so
//     mode=ro reads the WAL through the shared memory that exists already
//     and creates nothing.
//   - a -wal file and no -shm file: no process has the database open (it
//     crashed, or was copied), and a mode=ro open would create the -shm file
//     in the real folder. The main file and the WAL file are copied into
//     scratch, which is inside the run folder, and the copy is opened. The
//     returned function removes scratch.
func openReal(sb sandbox, realDB, scratch string) (*sql.DB, func(), error) {
	noop := func() {}
	if _, err := os.Stat(realDB); err != nil {
		return nil, noop, ErrNoRealDatabase
	}
	u := url.URL{Scheme: "file", Path: realDB}
	dsn := u.String() + "?immutable=1"
	cleanup := noop
	if _, err := os.Stat(realDB + "-wal"); err == nil {
		if _, err := os.Stat(realDB + "-shm"); err == nil {
			dsn = u.String() + "?mode=ro&_pragma=busy_timeout(5000)"
		} else {
			if err := sb.mkdirAll(scratch); err != nil {
				return nil, noop, err
			}
			cleanup = func() { _ = sb.removeAll(scratch) }
			for _, suffix := range []string{"", "-wal"} {
				b, err := os.ReadFile(realDB + suffix)
				if err != nil {
					cleanup()
					return nil, noop, err
				}
				if err := sb.writeFile(filepath.Join(scratch, "engine.db"+suffix), b, 0o600); err != nil {
					cleanup()
					return nil, noop, err
				}
			}
			dsn = "file:" + filepath.Join(scratch, "engine.db") + "?_pragma=busy_timeout(5000)"
		}
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		cleanup()
		return nil, noop, err
	}
	db.SetMaxOpenConns(1)
	return db, func() { db.Close(); cleanup() }, nil
}

// copyDatabase copies the real database into dst with VACUUM INTO, from a
// read-only connection. VACUUM INTO writes a new, consistent file and never
// writes the source, and it needs no lock that would stop the app.
func copyDatabase(ctx context.Context, sb sandbox, realDB, dst string) error {
	if err := sb.check(dst); err != nil {
		return err
	}
	db, closeDB, err := openReal(sb, realDB, filepath.Join(filepath.Dir(dst), ".real-scratch"))
	if err != nil {
		return err
	}
	defer closeDB()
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

// pathPair is a source repo and its copy.
type pathPair struct{ Src, Dst string }

// rewriteOwnerPaths changes, in the copy, each path of a copied source repo
// to the path of its copy in the owner's marks that hold one: the finding
// key of a key-scope mark (`kind|ecosystem|name|<repo>:<lock file>|...`), and
// the thing ID (`repo|<folder>`), the place and the finding keys of a thing
// mark. A path is replaced only where it starts a field of a key and ends at
// a path boundary, so a repo `/code/a` never changes `/code/ab`.
func rewriteOwnerPaths(ctx context.Context, dbPath string, pairs []pathPair) error {
	if len(pairs) == 0 {
		return nil
	}
	rw := newPathRewriter(pairs)
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type row struct{ a, b, c, d string }
	var marks []row
	rows, err := tx.QueryContext(ctx, `SELECT value, who FROM marks WHERE scope = ?`, edb.ScopeKey)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.a, &r.b); err != nil {
			rows.Close()
			return err
		}
		marks = append(marks, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, m := range marks {
		if n := rw.rewrite(m.a); n != m.a {
			if _, err := tx.ExecContext(ctx, `UPDATE marks SET value = ? WHERE scope = ? AND value = ? AND who = ?`, n, edb.ScopeKey, m.a, m.b); err != nil {
				return err
			}
		}
	}
	var tms []row
	rows, err = tx.QueryContext(ctx, `SELECT thing_id, flaw_id, place, keys FROM thing_marks`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.a, &r.b, &r.c, &r.d); err != nil {
			rows.Close()
			return err
		}
		tms = append(tms, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, m := range tms {
		id, place, keys := rw.rewrite(m.a), rw.rewrite(m.c), rw.rewriteKeys(m.d)
		if id == m.a && place == m.c && keys == m.d {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE thing_marks SET thing_id = ?, place = ?, keys = ? WHERE thing_id = ? AND flaw_id = ? AND place = ?`,
			id, place, keys, m.a, m.b, m.c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// pathRewriter replaces source repo paths in a string. The longest path wins
// where one repo sits inside another.
type pathRewriter struct {
	re *regexp.Regexp
	to map[string]string
}

func newPathRewriter(pairs []pathPair) *pathRewriter {
	sorted := slices.Clone(pairs)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i].Src) > len(sorted[j].Src) })
	to := map[string]string{}
	var alts []string
	for _, p := range sorted {
		to[p.Src] = p.Dst
		alts = append(alts, regexp.QuoteMeta(p.Src))
	}
	// The path starts a field ("|" or the start) and ends at "/", ":", "|"
	// or the end of the string; the quote of a JSON string ends it too.
	return &pathRewriter{re: regexp.MustCompile(`(^|\|)(` + strings.Join(alts, "|") + `)($|[/:|"])`), to: to}
}

func (r *pathRewriter) rewrite(s string) string {
	return r.re.ReplaceAllStringFunc(s, func(m string) string {
		sub := r.re.FindStringSubmatch(m)
		return sub[1] + r.to[sub[2]] + sub[3]
	})
}

// rewriteKeys rewrites the finding keys of the JSON array of a thing mark
// row. A value that is not a JSON array of strings is left as it is: such a
// row cannot be read by the engine either.
func (r *pathRewriter) rewriteKeys(s string) string {
	var keys []string
	if err := json.Unmarshal([]byte(s), &keys); err != nil {
		return s
	}
	for i := range keys {
		keys[i] = r.rewrite(keys[i])
	}
	b, err := json.Marshal(keys)
	if err != nil {
		return s
	}
	return string(b)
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

// mentionsRun searches the real database, read-only (openReal), for the run folder (in
// each given spelling) in every column of every table that is not feed data,
// and returns one line for each place that has it. It reads the schema of the
// real database, so a table that a later build adds is searched too. A feed
// table is skipped: it holds records, not paths, and it is large.
func mentionsRun(ctx context.Context, sb sandbox, realDB string, runDirs []string) ([]string, error) {
	db, closeDB, err := openReal(sb, realDB, filepath.Join(sb.dir, "tmp", "real-scratch"))
	if err != nil {
		return nil, err
	}
	defer closeDB()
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
