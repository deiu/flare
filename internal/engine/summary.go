package engine

// This file gives the app the daily summary of ruling R69, as ruling R789
// changes it, records it and words its one notification.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
		// they are applied after FactsOf. The thing marks match by their
		// stored thing ID only (R537): the scan that saved the findings did
		// the follow.
		active, _, _, err := applyMarks(db, out.Findings, false)
		if err != nil {
			return err
		}
		active = updateFindings(active)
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
		s.OpenUrgent = openUrgentCards(out.Things, active)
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

// openUrgentCards counts the cards of the Urgent tab that hold an active
// Urgent finding (tier notify, or EngineDue, as the things read it), with or
// without a fix (ruling R789). active is the list after the marks and the
// "Tomorrow" holds, so a card that the person put aside does not count. The
// cards come from the things of the saved scan (cardsByKey); a key of no
// thing is a card of its own, as in the banner of a scan. Things that cannot
// be read do not fail the summary: each key is then a card of its own,
// because a count that is too high is better than no summary. The summary
// output has no errors field, so the error is not shown. The engine writes
// the things itself, so only a damaged saved scan gives this case.
func openUrgentCards(raw json.RawMessage, active []finding.Finding) int {
	cardOf, err := cardsByKey(raw)
	if err != nil {
		cardOf = nil
	}
	cards := map[string]bool{}
	for _, f := range active {
		if f.Tier != finding.Notify && !finding.EngineDue(f) {
			continue
		}
		card, ok := cardOf[f.Key]
		if !ok {
			// The prefix keeps a finding key apart from every thing ID, so a
			// finding with no thing never joins a card by chance.
			card = "key:" + f.Key
		}
		cards[card] = true
	}
	return len(cards)
}

// SummaryBanner words the one notification of a daily summary (rulings R185
// and R789). It returns nil when the summary is not due. The engine words
// it, as it words the banner of a scan, because the app shows what the
// engine says (app stages design, section 2). A weekly summary has no new
// item, so it gives the open count. A summary with new items counts them as
// "high" items when none is Urgent (NewUrgent), names the most urgent one,
// and with one item also gives its action, as the banner of one alert does.
// It then says how many Urgent cards are still open, and leaves that out
// when none is.
func SummaryBanner(s finding.Summary) *finding.Banner {
	if !s.Due {
		return nil
	}
	if len(s.New) == 0 {
		title := fmt.Sprintf("Weekly reminder: %d problems are still open", s.Open)
		if s.Open == 1 {
			title = "Weekly reminder: 1 problem is still open"
		}
		body := ""
		if s.Top != "" {
			body = "The most urgent: " + s.Top + "."
		}
		return &finding.Banner{Title: title, Body: body, Count: s.Open}
	}
	// The command writes New next to the banner, so the sort works on a
	// copy and the app reads New in the engine's order.
	ordered := append([]finding.Notification(nil), s.New...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ri, rj := finding.SummaryRank(ordered[i]), finding.SummaryRank(ordered[j])
		if ri != rj {
			return ri < rj
		}
		return ordered[i].VulnID < ordered[j].VulnID
	})
	// "high" is true only when every item is of the High tab; an Urgent item
	// with no fix, or one that the first scan saw, is not.
	kind := "high "
	if s.NewUrgent > 0 {
		kind = ""
	}
	open := ""
	switch {
	case s.OpenUrgent == 1:
		open = "1 urgent item is still open."
	case s.OpenUrgent > 1:
		open = fmt.Sprintf("%d urgent items are still open.", s.OpenUrgent)
	}
	top := ordered[0]
	if len(ordered) == 1 {
		body := top.Title + "\n" + top.Action
		if open != "" {
			body += "\n" + open
		}
		return &finding.Banner{Title: "1 new " + kind + "item", Body: body, Count: 1}
	}
	body := fmt.Sprintf("%s, and %d more.", top.Title, len(ordered)-1)
	if open != "" {
		body += " " + open
	}
	return &finding.Banner{Title: fmt.Sprintf("%d new %sitems", len(ordered), kind), Body: body, Count: len(ordered)}
}
