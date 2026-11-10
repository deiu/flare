package engine

// This file gives the app the daily summary of ruling R69, records it and
// words its one notification.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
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
		// they are applied after FactsOf. The thing marks match by their
		// stored thing ID only (R537): the scan that saved the findings did
		// the follow.
		active, _, _, err := applyMarks(db, out.Findings, false)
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

// SummaryBanner words the one notification of a daily summary (ruling R185).
// It returns nil when the summary is not due. The engine words it, as it
// words the banner of a scan, because the app shows what the engine says
// (app stages design, section 2). A weekly summary has no new item, so it
// gives the open count. A summary with new items names the most urgent one;
// with one item the body also gives its action, as the banner of one alert
// does.
func SummaryBanner(s finding.Summary) *finding.Banner {
	if !s.Due {
		return nil
	}
	if len(s.New) == 0 {
		title := fmt.Sprintf("Weekly reminder: %d problems are still open.", s.Open)
		if s.Open == 1 {
			title = "Weekly reminder: 1 problem is still open."
		}
		return &finding.Banner{Title: title, Body: "Open Flare to see what to do.", Count: s.Open}
	}
	// The command writes New next to the banner, so the sort works on a
	// copy and the app reads New in the engine's order.
	ordered := append([]finding.Notification(nil), s.New...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ri, rj := summaryRank(ordered[i]), summaryRank(ordered[j])
		if ri != rj {
			return ri < rj
		}
		return ordered[i].VulnID < ordered[j].VulnID
	})
	top := ordered[0]
	if len(ordered) == 1 {
		return &finding.Banner{Title: "Daily summary: 1 new problem", Body: top.Title + "\n" + top.Action, Count: 1}
	}
	return &finding.Banner{
		Title: fmt.Sprintf("Daily summary: %d new problems", len(ordered)),
		Body:  fmt.Sprintf("%s, and %d more.", top.Title, len(ordered)-1),
		Count: len(ordered),
	}
}

// summaryRank orders the items of a summary by threat: a malicious package,
// then a flaw that attackers use, then a critical flaw, then the rest. A
// reminder comes after every other item, because news must come before what
// the person was told already. It mirrors alertRank in
// internal/finding/banner.go, which orders the alerts of a scan. The order is
// a copy and not a call, because the two differ on purpose (ruling R185). A
// summary has no "Flare cannot see" item, so it ranks a critical flaw in its
// place. And a reminder is last here, while alertRank puts it before an alert
// with no threat flag: the plain items of a summary are new critical flaws or
// the engine group of a host browser, and a reminder only repeats what the
// person was told. Any other change to one order must go to the other.
func summaryRank(n finding.Notification) int {
	switch {
	case n.Reminder:
		return 4
	case n.Malicious:
		return 0
	case n.Exploited:
		return 1
	case n.Severity == feed.SeverityCritical:
		return 2
	}
	return 3
}
