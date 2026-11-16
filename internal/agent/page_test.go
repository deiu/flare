package agent

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/finding"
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

	// A cursor of flare_actions without filters, sent with a filter or to
	// another tool, is refused: its offset counts the entries of another
	// list (ruling R467). After a new scan it is stale.
	for _, tt := range []struct {
		name, tool string
		args       map[string]any
		wantCode   string
	}{
		{"with a tier", "flare_actions", map[string]any{"tier": "list"}, codeBadRequest},
		{"to another tool", "flare_marked", map[string]any{}, codeBadRequest},
		{"with another limit", "flare_actions", map[string]any{"limit": 2}, ""},
	} {
		tt.args["cursor"] = last
		r := c.tool(tt.tool, tt.args)
		code := ""
		if r.isError {
			code = r.code()
		}
		if code != tt.wantCode {
			t.Errorf("the cursor %s: error code %q, want %q", tt.name, code, tt.wantCode)
		}
	}
	saveOutput(t, o, outputOf(t, twoRepos(), testNow.Add(time.Hour)))
	if r := c.tool("flare_actions", map[string]any{"limit": 4, "cursor": last}); !r.isError || r.code() != codeStaleCursor {
		t.Errorf("a cursor of the older scan: error %v, code %q, want %q", r.isError, r.code(), codeStaleCursor)
	}
}

// TestPageOfReadsTheLimitAndTheCursor checks each branch of the page size
// and the cursor (rulings R444 and R467).
func TestPageOfReadsTheLimitAndTheCursor(t *testing.T) {
	stamp := scanStamp(finding.Output{Generated: testNow})
	const tool = "flare_actions"
	// cur is the cursor that a page of tool with the filters gave.
	cur := func(tool string, filters toolArgs, stamp string, offset int) string {
		return cursor{Tool: tool, Args: argsStamp(filters), Stamp: stamp, Offset: offset}.encode()
	}
	list := toolArgs{Tier: "list"}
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
		{"a cursor of this list gives its offset", toolArgs{Tier: "list", Cursor: cur(tool, list, stamp, 50)}, 50, defaultLimit, ""},
		{"a cursor with another limit gives its offset", toolArgs{Tier: "list", Limit: 7, Cursor: cur(tool, list, stamp, 50)}, 50, 7, ""},
		{"a cursor of another scan is stale", toolArgs{Tier: "list", Cursor: cur(tool, list, scanStamp(finding.Output{Generated: testNow.Add(-time.Hour)}), 50)}, 0, 0, codeStaleCursor},
		{"a cursor of other filters is refused", toolArgs{Tier: "top", Cursor: cur(tool, list, stamp, 50)}, 0, 0, codeBadRequest},
		{"a cursor of another tool is refused", toolArgs{Tier: "list", Cursor: cur("flare_marked", list, stamp, 50)}, 0, 0, codeBadRequest},
		{"a cursor that is not one is refused", toolArgs{Cursor: "page-2"}, 0, 0, codeBadRequest},
		{"a negative offset is refused", toolArgs{Cursor: cur(tool, toolArgs{}, stamp, -5)}, 0, 0, codeBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.args.tool = tool
			p, err := pageOf(tt.args, stamp)
			var te *toolError
			code := ""
			if err != nil {
				if !errors.As(err, &te) {
					t.Fatalf("error %v is not a tool error", err)
				}
				code = te.code
			}
			if code != tt.wantCode || p.offset != tt.wantOffset || p.limit != tt.wantLimit {
				t.Errorf("pageOf = %d, %d, code %q; want %d, %d, code %q", p.offset, p.limit, code, tt.wantOffset, tt.wantLimit, tt.wantCode)
			}
		})
	}
}

// TestACursorOfTheSavedScanIsStaleAfterACheck checks that a check, which
// changes the saved output by one area and keeps `generated`, still turns an
// open cursor stale: its offset counts the entries of the older list.
func TestACursorOfTheSavedScanIsStaleAfterACheck(t *testing.T) {
	o, out := savedScan(t, twoRepos())
	c := startServer(t, o)
	r := c.tool("flare_updates", map[string]any{"limit": 1})
	var next *string
	decode(t, r, "next_cursor", &next)
	if next == nil {
		t.Fatal("the first page has no next cursor")
	}
	out.AreaScans = map[string]time.Time{"docker": testNow.Add(time.Minute)}
	saveOutput(t, o, out)
	if r := c.tool("flare_updates", map[string]any{"limit": 1, "cursor": *next}); !r.isError || r.code() != codeStaleCursor {
		t.Errorf("a cursor from before the check: error %v, code %q, want %q", r.isError, r.code(), codeStaleCursor)
	}
}
