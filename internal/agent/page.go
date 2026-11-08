package agent

// This file holds the pages of the long lists. An MCP client takes a tool
// result of a limited size, and the lists of a real Mac are far bigger: the
// agent dry run of 2026-11-08 read 1136 actions (1.3 MB) and 649 not checked
// inputs. So a list tool gives one page and a cursor for the next one.

import (
	"encoding/base64"
	"encoding/json"
	"time"
)

// defaultLimit is the page size when the agent gives none, and maxLimit the
// largest page it can ask for. With 25 entries every default answer stays
// under 100 KB on the largest Mac that the tests model; 100 is the cap so
// that a page never grows past what a client takes.
const (
	defaultLimit = 25
	maxLimit     = 100
)

// limitParam and cursorParam are the input parameters of every tool that
// pages.
var (
	limitParam = param{name: "limit", schema: map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit,
		"description": "How many entries to give, 25 when left out, at most 100."}}
	cursorParam = param{name: "cursor", schema: map[string]any{"type": "string",
		"description": "The next_cursor of the previous page. Leave it out for the first page."}}
)

// cursor is where the next page starts. It holds the stamp of the list that
// the page came from, because a changed list makes an offset skip or repeat
// entries without a word. The stamp of a list read from the saved scan is
// the time of the scan (scanStamp); the notified table changes without a
// scan, so flare_notifications stamps its own rows (ruling R466).
type cursor struct {
	Stamp  string `json:"stamp"`
	Offset int    `json:"offset"`
}

// scanStamp is the stamp of a list that comes from the saved scan of time
// scan: the list changes only when a new scan saves its output.
func scanStamp(scan time.Time) string {
	return scan.UTC().Format(time.RFC3339Nano)
}

// encode gives the cursor as an opaque string. The agent only passes it back.
func (c cursor) encode() string {
	body, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(body)
}

// pageOf returns the offset and the size of the page that the arguments ask
// for, in the list of the given stamp. A cursor of another stamp (another
// scan, or changed notified rows) is the stale_cursor error, so the agent
// starts again from the first page. A limit
// above maxLimit is cut to maxLimit and not refused (ruling R444): the agent
// still gets every entry, one page at a time.
func pageOf(a toolArgs, stamp string) (offset, limit int, err error) {
	limit = a.Limit
	switch {
	case limit < 0:
		return 0, 0, fail(codeBadRequest, "limit must be 1 or more")
	case limit == 0:
		limit = defaultLimit
	case limit > maxLimit:
		limit = maxLimit
	}
	if a.Cursor == "" {
		return 0, limit, nil
	}
	var c cursor
	body, derr := base64.RawURLEncoding.DecodeString(a.Cursor)
	if derr != nil || json.Unmarshal(body, &c) != nil || c.Offset < 0 {
		return 0, 0, fail(codeBadRequest, "the cursor cannot be read; give the next_cursor of the previous page, or no cursor")
	}
	if c.Stamp != stamp {
		return 0, 0, fail(codeStaleCursor, "the list changed since the cursor was given (a new scan or new notifications); call again without a cursor for the first page")
	}
	return c.Offset, limit, nil
}

// paged returns the entries of list from offset, at most limit of them, and
// the page fields of the result: the total and the cursor of the next page,
// null on the last page.
func paged[T any](list []T, offset, limit int, stamp string) ([]T, map[string]any) {
	start := min(offset, len(list))
	end := min(start+limit, len(list))
	fields := map[string]any{"total": len(list), "next_cursor": nil}
	if end < len(list) {
		fields["next_cursor"] = cursor{Stamp: stamp, Offset: end}.encode()
	}
	return list[start:end], fields
}
