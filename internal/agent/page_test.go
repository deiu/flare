package agent

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// TestPagesWalkTheWholeListAndGoStaleAfterAScan checks the cursor: the pages
// of a list give every entry once, in order, and a cursor of an older scan
// is refused, because its offset would skip or repeat entries of the new
// list.
func TestPagesWalkTheWholeListAndGoStaleAfterAScan(t *testing.T) {
	o, out := savedScan(t, twoRepos())
	c := startServer(t, o)
	var all, walked []string
	for _, g := range out.Actions {
		all = append(all, g.FindingKeys[0])
	}
	args := map[string]any{"limit": 4}
	var last string
	for page := 0; ; page++ {
		if page > len(all) {
			t.Fatal("the pages do not end")
		}
		r := c.tool("flare_actions", args)
		var got []struct {
			TopFindings []brief `json:"top_findings"`
		}
		decode(t, r, "actions", &got)
		for _, e := range got {
			walked = append(walked, e.TopFindings[0].Key)
		}
		var next *string
		decode(t, r, "next_cursor", &next)
		if next == nil {
			break
		}
		last = *next
		args["cursor"] = last
	}
	if !slices.Equal(walked, all) {
		t.Errorf("the pages gave %v, want %v", walked, all)
	}

	saveOutput(t, o, outputOf(t, twoRepos(), testNow.Add(time.Hour)))
	if r := c.tool("flare_actions", map[string]any{"limit": 4, "cursor": last}); !r.isError || r.code() != codeStaleCursor {
		t.Errorf("a cursor of the older scan: error %v, code %q, want %q", r.isError, r.code(), codeStaleCursor)
	}
}

// TestPageOfReadsTheLimitAndTheCursor checks each branch of the page size
// and the cursor (ruling R444).
func TestPageOfReadsTheLimitAndTheCursor(t *testing.T) {
	scan := testNow
	tests := []struct {
		name       string
		args       toolArgs
		wantOffset int
		wantLimit  int
		wantCode   string
	}{
		{"no limit gives the default", toolArgs{}, 0, defaultLimit, ""},
		{"a limit in range is kept", toolArgs{Limit: 7}, 0, 7, ""},
		{"a limit above the cap is cut to the cap", toolArgs{Limit: 500}, 0, maxLimit, ""},
		{"a negative limit is refused", toolArgs{Limit: -1}, 0, 0, codeBadRequest},
		{"a cursor of this scan gives its offset", toolArgs{Cursor: cursor{Stamp: scanStamp(scan), Offset: 50}.encode()}, 50, defaultLimit, ""},
		{"a cursor of another scan is stale", toolArgs{Cursor: cursor{Stamp: scanStamp(scan.Add(-time.Hour)), Offset: 50}.encode()}, 0, 0, codeStaleCursor},
		{"a cursor that is not one is refused", toolArgs{Cursor: "page-2"}, 0, 0, codeBadRequest},
		{"a negative offset is refused", toolArgs{Cursor: cursor{Stamp: scanStamp(scan), Offset: -5}.encode()}, 0, 0, codeBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			offset, limit, err := pageOf(tt.args, scanStamp(scan))
			var te *toolError
			code := ""
			if err != nil {
				if !errors.As(err, &te) {
					t.Fatalf("error %v is not a tool error", err)
				}
				code = te.code
			}
			if code != tt.wantCode || offset != tt.wantOffset || limit != tt.wantLimit {
				t.Errorf("pageOf = %d, %d, code %q; want %d, %d, code %q", offset, limit, code, tt.wantOffset, tt.wantLimit, tt.wantCode)
			}
		})
	}
}
