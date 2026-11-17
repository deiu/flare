package things

import "time"

// Done is a thing that a scan found done (things design, section 4): the last
// recorded scan had it, and this scan checked its place and did not find it.
// It carries what the app needs to say "1 of 4 done on this Mac". When is the
// time word the thing had when a scan last saw it.
//
// FindingCount is the number of findings that the thing had when a scan last
// saw it, so that an agent can compare a done update with the findings that
// left (dry run 4, P4). NotRecorded says that the scan that gave the list
// found the thing done but saves no state (a dry scan, rulings R39 and R70):
// DoneAt is then the time of that scan, and each such scan gives its own
// time, until a scan that saves records the row and its time stays (R723).
type Done struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Place        string    `json:"place"`
	Kind         string    `json:"kind"`
	When         string    `json:"when"`
	DoneAt       time.Time `json:"done_at"`
	FindingCount int       `json:"finding_count"`
	NotRecorded  bool      `json:"not_recorded,omitempty"`
}

// PlaceProgress counts the Today things of one place: those done since the
// day began, and those still left.
type PlaceProgress struct {
	Done int `json:"done"`
	Left int `json:"left"`
}

// Progress is the PlaceProgress of each place, by PlaceMac and PlaceCode.
type Progress map[string]PlaceProgress

// Count gives the progress of the Today things (things design, section 4).
// Both places are always in the result, so the app reads one shape whether a
// place has things or not. A thing put aside with "Tomorrow" is not left for
// today, so it does not count.
func Count(list []Thing, done []Done) Progress {
	p := Progress{PlaceMac: {}, PlaceCode: {}}
	for _, d := range done {
		if d.When == Today {
			c := p[d.Place]
			c.Done++
			p[d.Place] = c
		}
	}
	for _, t := range list {
		if t.When == Today && t.TomorrowUntil == nil {
			c := p[t.Place]
			c.Left++
			p[t.Place] = c
		}
	}
	return p
}
