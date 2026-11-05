package engine

// This file gives the app the daily summary of ruling R69 and records it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
)

// ErrNoScan means no scan has saved an output yet, or no engine database
// exists: there is nothing to summarize. It is not a failure of the engine,
// so the app can tell the person to scan first.
var ErrNoScan = errors.New("engine: no saved scan")

// Summary returns the daily summary of the last saved scan at now. With
// record true and a due summary, it saves the rows of its new items on
// channel summary and then LastSummary, in that order: a failure between the
// two shows the items again, and does not lose them. With record true and a
// summary that is not due it writes nothing, and without record it never
// writes. It holds engine.lock for the whole read, compute and write, as
// mark does, because a scan writes the same notified rows and alert state.
func Summary(o Options, record bool, now time.Time) (finding.Summary, error) {
	var s finding.Summary
	// withDB would make an empty database; a summary of nothing is an error.
	if o.DataDir == "" {
		return s, fmt.Errorf("%w: the data folder must be set", ErrBadOptions)
	}
	if _, err := os.Stat(filepath.Join(o.DataDir, "engine.db")); errors.Is(err, os.ErrNotExist) {
		return s, fmt.Errorf("%w: %w", ErrNoScan, edb.ErrNoDatabase)
	}
	err := withDB(o, func(db *edb.DB) error {
		body, ok, err := db.LastOutput()
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoScan
		}
		var out finding.Output
		if err := json.Unmarshal(body, &out); err != nil {
			return fmt.Errorf("engine: the saved scan cannot be read: %w", err)
		}
		// The saved JSON has no facts; FactsOf gives the ones Build gave.
		for i := range out.Findings {
			out.Findings[i].Facts = finding.FactsOf(out.Findings[i])
		}
		// The saved findings are the active ones of their scan. A mark made
		// since then must count too, or the summary would show the finding
		// that the person just marked as news. The marks compare facts, so
		// they are applied after FactsOf.
		active, _, err := applyMarks(db, out.Findings)
		if err != nil {
			return err
		}
		// A thing put aside with "Tomorrow" stays out of the summary until
		// its mark ends (things design, section 5), so its findings are not
		// shown, not counted as open and get no summary row: the first
		// summary after the mark still has them. The mark is judged by the
		// rule that the scans use, against the saved findings, so the
		// summary and the scan that saved them agree.
		tomorrows, err := db.Tomorrows()
		if err != nil {
			return err
		}
		held, _ := decideTomorrows(tomorrows, active, now)
		active = withoutHeld(active, held)
		sent, err := sentRows(db)
		if err != nil {
			return err
		}
		st, err := db.AlertState()
		if err != nil {
			return err
		}
		var rows map[string]finding.Sent
		s, rows = finding.BuildSummary(active, sent, st.LastSummary, now)
		if !record || !s.Due {
			return nil
		}
		save := make([]edb.NotifiedRow, 0, len(rows))
		for key, r := range rows {
			facts, err := json.Marshal(r.Facts)
			if err != nil {
				return err
			}
			save = append(save, edb.NotifiedRow{Key: key, VulnID: r.VulnID, Tier: r.Tier, Facts: facts, Date: now, Channel: r.Channel})
		}
		if len(save) > 0 {
			if err := db.SaveNotified(save); err != nil {
				return err
			}
		}
		st.LastSummary = now
		return db.SaveAlertState(st)
	})
	return s, err
}
