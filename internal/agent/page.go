package agent

// This file holds the pages of the long lists. An MCP client takes a tool
// result of a limited size, and the lists of a real Mac are far bigger: the
// agent dry run of 2026-11-08 read 1136 actions (1.3 MB) and 649 not checked
// inputs. So a list tool gives one page and a cursor for the next one.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/finding"
)

// defaultLimit is the page size when the agent gives none, and maxLimit the
// largest page it can ask for. A page over answerBudget bytes is cut to
// fewer entries (the handler in mcp.go does it), so the cap only bounds the
// work of one call.
const (
	defaultLimit = 25
	maxLimit     = 100
)

// answerBudget is the most bytes that the JSON text of the answer of a read
// tool may hold, with its errors, complete and privacy_note (ruling R479).
// Claude Code saves a text result of more than 50,000 characters to a file,
// and Flare sends the same bytes as text and as structured content, so 24,000
// keeps the two together under that line and the text far under 25,000 tokens.
const answerBudget = 24000

// planLimit is the number of folders that a page of flare_repo_plan gives
// when the agent gives none, and planMaxLimit the most it can ask for
// (ruling R468). A plan folder holds a step for each kind with every package
// of the folder, so one folder is far bigger than one entry of another
// list: in the test of a big Mac, a folder of 50 packages is about 5 KB and
// a folder of 300 packages about 30 KB. The budget cuts a page of folders
// that is too big (ruling R479), and one folder alone is sent whole.
const (
	planLimit    = 5
	planMaxLimit = 20
)

// limitParam and cursorParam are the input parameters of every tool that
// pages. planLimitParam is the limit of flare_repo_plan, which counts
// folders.
var (
	limitParam = param{name: "limit", schema: map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit,
		"description": "How many entries to give, 25 when left out, at most 100. A page can hold fewer: page_note says why, and next_cursor gives the rest."}}
	planLimitParam = param{name: "limit", schema: map[string]any{"type": "integer", "minimum": 1, "maximum": planMaxLimit,
		"description": "How many project folders to give, 5 when left out, at most 20. A page can hold fewer: page_note says why, and next_cursor gives the rest."}}
	cursorParam = param{name: "cursor", schema: map[string]any{"type": "string",
		"description": "The next_cursor of the previous page of this tool, sent with the same filters. Leave it out for the first page."}}
)

// cursor is where the next page starts. It holds the stamp of the list that
// the page came from, because a changed list makes an offset skip or repeat
// entries without a word. The stamp of a list read from the saved scan is
// the time of the scan and the time of each area in `area_scans`, which a
// check moves (scanStamp); the notified table changes without a scan, so
// flare_notifications stamps its own rows (ruling R466).
//
// It also holds the tool and a hash of the filters that made the list
// (ruling R467): the offset counts entries of that list only, so a cursor
// sent to another tool or with another tier or update would give a wrong page
// without a word.
type cursor struct {
	Tool   string `json:"tool"`
	Args   string `json:"args"`
	Stamp  string `json:"stamp"`
	Offset int    `json:"offset"`
}

// scanStamp is the stamp of a list that comes from the saved scan out: the
// list changes when a new scan saves its output, and also when a check
// merges one area into it, which keeps `generated` and moves one time of
// `area_scans` (rulings R466 and R675). The stamp is `generated` and then
// each area in sorted order as |<area>=<time>.
func scanStamp(out finding.Output) string {
	var b strings.Builder
	b.WriteString(out.Generated.UTC().Format(time.RFC3339Nano))
	areas := make([]string, 0, len(out.AreaScans))
	for area := range out.AreaScans {
		areas = append(areas, area)
	}
	sort.Strings(areas)
	for _, area := range areas {
		b.WriteString("|" + area + "=" + out.AreaScans[area].UTC().Format(time.RFC3339Nano))
	}
	return b.String()
}

// argsStamp is the hash of the arguments that choose the entries of a list:
// every argument except the page size and the cursor. A tool ignores the
// arguments it does not take, and a client sends only the ones that the
// tool declares, so the hash changes only with a filter of the tool.
func argsStamp(a toolArgs) string {
	a.Limit, a.Cursor = 0, ""
	body, _ := json.Marshal(a)
	return shortHash(body)
}

// shortHash is the first 12 bytes of the SHA-256 of body in hex: enough to
// tell two lists or two sets of filters apart in a cursor.
func shortHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:12])
}

// encode gives the cursor as an opaque string. The agent only passes it back.
func (c cursor) encode() string {
	body, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(body)
}

// page is the page that a call asks for: where it starts, how many entries
// it holds, and the cursor of the next page without its offset. pageOf
// makes it, and paged reads it, so the cursor that a page gives is checked
// against the same tool, filters and stamp.
//
// asked is the limit that the agent gave when it was above the cap, else 0.
// fitFrom is the size of the page before the budget cut it, else 0. Both
// make the page_note of the result (ruling R479).
type page struct {
	offset, limit int
	asked         int
	fitFrom       int
	most          int
	next          cursor
}

// pageOf returns the page that the arguments ask for, in the list of the
// given stamp. A cursor of another tool or of other filters is bad_request:
// the list has not changed, the agent mixed two calls. A cursor of another
// stamp (another scan, or changed notified rows) is the stale_cursor error,
// so the agent starts again from the first page. A limit above maxLimit is
// cut to maxLimit and not refused (ruling R444): the agent still gets every
// entry, one page at a time.
func pageOf(a toolArgs, stamp string) (page, error) {
	return pageSized(a, stamp, defaultLimit, maxLimit)
}

// pageSized is pageOf with the page size of the tool: def entries when the
// agent gives no limit, at most most.
func pageSized(a toolArgs, stamp string, def, most int) (page, error) {
	p := page{limit: a.Limit, next: cursor{Tool: a.tool, Args: argsStamp(a), Stamp: stamp}}
	switch {
	case p.limit < 0:
		return page{}, fail(codeBadRequest, "limit must be 1 or more")
	case p.limit == 0:
		p.limit = def
	case p.limit > most:
		p.asked = p.limit
		p.limit = most
	}
	p.most = most
	// fit is set when the handler calls the tool again because the answer
	// was over the budget (ruling R479). The cursor does not hold the limit
	// (R467), so a shorter page starts at the same offset and its
	// next_cursor starts at the first entry that it leaves out.
	if a.fit > 0 && a.fit < p.limit {
		p.fitFrom, p.limit = p.limit, a.fit
	}
	if a.Cursor == "" {
		return p, nil
	}
	var c cursor
	body, derr := base64.RawURLEncoding.DecodeString(a.Cursor)
	if derr != nil || json.Unmarshal(body, &c) != nil || c.Offset < 0 {
		return page{}, fail(codeBadRequest, "the cursor cannot be read; give the next_cursor of the previous page, or no cursor")
	}
	if c.Tool != p.next.Tool || c.Args != p.next.Args {
		return page{}, fail(codeBadRequest, "the cursor belongs to another tool or to other filters; send the same tool and filters as for the previous page, or no cursor")
	}
	if c.Stamp != stamp {
		return page{}, fail(codeStaleCursor, "the list changed since the cursor was given (a new scan or new notifications); call again without a cursor for the first page")
	}
	p.offset = c.Offset
	return p, nil
}

// pageNote is the sentence that says why a page is shorter than the agent
// asked, or "" when it is not. It names the cap or the budget, and tells the
// agent that next_cursor gives the rest.
func (p page) pageNote() string {
	note := ""
	if p.asked > 0 {
		note = fmt.Sprintf("You asked for %d entries; a page holds at most %d. ", p.asked, p.most)
	}
	if p.fitFrom > 0 {
		note += fmt.Sprintf("The answer is limited to %d bytes, so this page holds at most %d entries. ", answerBudget, p.limit)
	}
	if note == "" {
		return ""
	}
	return note + "When next_cursor is not null, give it to get the rest."
}

// paged returns the entries of list on page p, and the page fields of the
// result: the total, the page size that was used, the cursor of the next
// page (null on the last page) and, when the page is shorter than the agent
// asked, the note that says why.
func paged[T any](list []T, p page) ([]T, map[string]any) {
	start := min(p.offset, len(list))
	end := min(start+p.limit, len(list))
	fields := map[string]any{"total": len(list), "limit": p.limit, "next_cursor": nil}
	if note := p.pageNote(); note != "" {
		fields["page_note"] = note
	}
	if end < len(list) {
		next := p.next
		next.Offset = end
		fields["next_cursor"] = next.encode()
	}
	return list[start:end], fields
}
