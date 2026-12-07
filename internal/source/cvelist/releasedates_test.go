package cvelist

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

func TestBoundAfterIsTheFirstReleaseAboveEverythingBeforeTheCut(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2021, month, d, 9, 45, 0, 0, time.UTC) }
	cut := func(month time.Month, d int) time.Time { return time.Date(2021, month, d, 0, 0, 0, 0, time.UTC) }
	three := []Release{
		{Version: "1.32.0", Date: day(time.March, 1)},
		{Version: "1.30.0", Date: day(time.January, 1)},
		{Version: "1.31.0", Date: day(time.February, 1)},
	}
	cases := []struct {
		name   string
		rels   []Release
		cut    time.Time
		want   string
		wantOK bool
	}{
		{name: "a release on the day of the cut is the bound", rels: three, cut: cut(time.February, 1), want: "1.31.0", wantOK: true},
		{name: "a cut between releases gives the next release", rels: three, cut: cut(time.January, 15), want: "1.31.0", wantOK: true},
		{name: "a late patch of an older line does not lower the bound",
			rels: []Release{
				{Version: "1.30.0", Date: day(time.January, 1)},
				{Version: "1.31.0", Date: day(time.February, 1)},
				{Version: "1.30.3", Date: day(time.February, 10)},
				{Version: "1.32.0", Date: day(time.March, 1)},
			},
			cut: cut(time.February, 5), want: "1.32.0", wantOK: true},
		{name: "a cut after the last release gives no bound", rels: three, cut: cut(time.April, 1)},
		{name: "every release after the cut gives the lowest version", rels: three, cut: cut(time.January, 1), want: "1.30.0", wantOK: true},
		{name: "tags that are not plain versions are skipped",
			rels: []Release{
				{Version: "1.30.0", Date: day(time.January, 1)},
				{Version: "1.31.0-insider", Date: day(time.January, 20)},
				{Version: "next", Date: day(time.January, 21)},
				{Version: "v1.31.1", Date: day(time.January, 22)},
				{Version: "1.31.2", Date: day(time.February, 1)},
			},
			cut: cut(time.January, 15), want: "1.31.2", wantOK: true},
		// A tag that cannot be a bound still says what came out before the
		// cut: without it, the late patch 1.30.3 would make 1.31.0 look fixed.
		{name: "a v tag before the cut still raises the floor",
			rels: []Release{
				{Version: "1.30.0", Date: day(time.January, 1)},
				{Version: "v1.31.0", Date: day(time.February, 1)},
				{Version: "1.30.3", Date: day(time.February, 10)},
				{Version: "1.32.0", Date: day(time.March, 1)},
			},
			cut: cut(time.February, 5), want: "1.32.0", wantOK: true},
		{name: "an empty list gives no bound", cut: cut(time.January, 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := boundAfter(feed.EcoMacApp, c.rels, c.cut)
			if got != c.want || ok != c.wantOK {
				t.Fatalf("boundAfter = %q, %v; want %q, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}
