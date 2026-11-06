package finding

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// TestAnAppActionNamesTheAppAsThePersonKnowsIt checks that the title of an
// app's action names the app by its bundle name, as the thing does, and not
// by the mapping ID: "Update Cursor", not "Update cursor". The title is the
// contract here, because the app shows it as written.
func TestAnAppActionNamesTheAppAsThePersonKnowsIt(t *testing.T) {
	cursor := func(path string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "cursor", Version: "2.9",
			Location: inventory.Location{Path: path},
			App:      &inventory.AppInfo{},
		}
	}
	pending := cursor("/Applications/Cursor.app")
	pending.Version = "3.1"
	pending.App = &inventory.AppInfo{UpdatePending: true, RunningVersion: "2.9"}
	tests := []struct {
		name    string
		c       inventory.Component
		decided string // the version that decided the match
		fixed   []string
		want    string
	}{
		{"an update", cursor("/Applications/Cursor.app"), "2.9", []string{"3.0"}, "Update Cursor to 3.0"},
		{"a relaunch", pending, "2.9", []string{"3.0"}, "Relaunch Cursor"},
		{"no fix", cursor("/Applications/Cursor.app"), "2.9", nil, "No fix exists: remove Cursor or limit its use"},
		{"a bundle name with a space", func() inventory.Component {
			c := cursor("/Applications/Google Chrome.app")
			c.Name = "chrome"
			return c
		}(), "2.9", []string{"3.0"}, "Update Google Chrome to 3.0"},
		{"a path that is not a bundle keeps the product name", cursor(""), "2.9", []string{"3.0"}, "Update cursor to 3.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := match.Match{
				Component: tt.c,
				Record:    feed.Record{ID: "CVE-2026-0100", Kind: feed.KindVuln},
				Affected:  feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: tt.fixed}},
				Version:   tt.decided, Confidence: match.Certain,
			}
			if got := Build([]match.Match{m}, nil, now)[0].Action.Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
		})
	}
}
