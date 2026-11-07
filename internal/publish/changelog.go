package publish

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/store"
)

const (
	atomName = "changes.atom"
	// keepChangelog is how many published seqs the Atom file lists (spec 5.8:
	// about 4 days of hourly runs).
	keepChangelog = 100
	// maxListedKEV bounds the CVE IDs in one entry, so that a big KEV change
	// cannot make a huge file.
	maxListedKEV = 50
	atomSubtitle = "For people. Flare apps read the signed manifest.json, not this file."
)

// ErrChangelog wraps a failure to write changes.atom or its row. The publish
// is complete when Publish returns it, as with ErrCleanup: the changelog is
// for people and must never stop a feed (R385).
var ErrChangelog = errors.New("publish: changelog not written")

// shardChange counts what one shard got at one seq: the puts and deletes of
// its delta, or, for a first snapshot, the records in it.
type shardChange struct {
	Puts     int  `json:"puts,omitempty"`
	Deletes  int  `json:"deletes,omitempty"`
	Snapshot bool `json:"snapshot,omitempty"`
	Records  int  `json:"records,omitempty"`
}

func (c shardChange) total() int { return c.Puts + c.Deletes + c.Records }

// changeBody is the JSON in a changelog row.
type changeBody struct {
	Shards map[string]shardChange `json:"shards"`
	NewKEV []string               `json:"new_kev,omitempty"`
}

// parseBody reads the JSON of a changelog row.
func parseBody(raw string) (changeBody, error) {
	var b changeBody
	err := json.Unmarshal([]byte(raw), &b)
	return b, err
}

// writeChangelog stores the row of seq, trims the table, and writes
// changes.atom from the kept rows. changes holds only shards with a change;
// with none, seq gets no row but the file is still written, so that it always
// matches the table. kevFrom is the seq at which the kev shard was last
// published before this run: the CVEs that entered kev since then are new in
// this entry. That also names those of a run whose publish was refused or
// crashed, which no later run would show otherwise (R384).
func writeChangelog(st *store.Store, outDir string, seq int64, now time.Time, changes map[string]shardChange, kevFrom int64, key ed25519.PrivateKey) error {
	if len(changes) > 0 {
		body := changeBody{Shards: changes}
		// A first snapshot of kev holds all its records, and its line says
		// so, so no ID is listed for it.
		if k, ok := changes[feed.ShardKEV]; ok && !k.Snapshot {
			ids, err := st.KEVEntered(kevFrom, seq)
			if err != nil {
				return err
			}
			body.NewKEV = ids
		}
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := st.SetChangelog(seq, now, string(raw)); err != nil {
			return err
		}
	}
	if err := st.TrimChangelog(keepChangelog); err != nil {
		return err
	}
	rows, err := st.Changelog(keepChangelog)
	if err != nil {
		return err
	}
	data, err := renderAtom(rows, key.Public().(ed25519.PublicKey), now)
	if err != nil {
		return err
	}
	// There is no syncDir after this rename, unlike the manifest: the file
	// is for people and the next run writes it again from the table, so a
	// rename lost in a crash costs one hour of staleness.
	_, err = writeFile(outDir, atomName, func(w io.Writer) (bool, error) {
		_, err := w.Write(data)
		return true, err
	})
	return err
}

// atomLink is an Atom link element, as in the file's link to manifest.json.
type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

// atomContent is a text content element of an entry.
type atomContent struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

// atomEntry is one published seq in the Atom file.
type atomEntry struct {
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Content atomContent `xml:"content"`
}

// atomFeed is the Atom document that changes.atom holds.
type atomFeed struct {
	XMLName  xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	ID       string   `xml:"id"`
	Title    string   `xml:"title"`
	Subtitle string   `xml:"subtitle"`
	Updated  string   `xml:"updated"`
	Author   struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Link    atomLink    `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

// renderAtom builds the Atom file from rows (newest first). The ids use a
// hash of the signing key and never a host, because the feed can move
// (spec 5.2). With no rows, updated is now, since Atom requires it.
func renderAtom(rows []store.ChangelogRow, pub ed25519.PublicKey, now time.Time) ([]byte, error) {
	sum := sha256.Sum256(pub)
	id := "urn:flare-feed:" + hex.EncodeToString(sum[:])[:16]
	f := atomFeed{ID: id, Title: "Flare feed changes", Subtitle: atomSubtitle,
		Updated: now.UTC().Format(time.RFC3339), Link: atomLink{Rel: "related", Href: manifestName}}
	f.Author.Name = "Flare pipeline"
	for i, r := range rows {
		b, err := parseBody(r.Body)
		if err != nil {
			return nil, fmt.Errorf("changelog row %d: %w", r.Seq, err)
		}
		at := r.Generated.UTC().Format(time.RFC3339)
		if i == 0 {
			f.Updated = at
		}
		f.Entries = append(f.Entries, atomEntry{
			ID:      fmt.Sprintf("%s:seq:%d", id, r.Seq),
			Title:   entryTitle(r.Seq, b),
			Updated: at,
			Content: atomContent{Type: "text", Text: entryContent(b)},
		})
	}
	out, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// plural writes n with the singular or the plural form of a noun.
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// entryTitle is the title of an entry: the seq, the records changed and, when
// there are some, the new KEV entries. People read it, so its text is the
// contract.
func entryTitle(seq int64, b changeBody) string {
	n := 0
	for _, c := range b.Shards {
		n += c.total()
	}
	t := fmt.Sprintf("Feed %d: %s changed", seq, plural(n, "record", "records"))
	if k := len(b.NewKEV); k > 0 {
		t += ", " + plural(k, "new KEV entry", "new KEV entries")
	}
	return t
}

// entryContent is the text of an entry: one line for each shard, then the
// CVEs that entered kev, at most maxListedKEV of them.
func entryContent(b changeBody) string {
	shards := make([]string, 0, len(b.Shards))
	for sh := range b.Shards {
		shards = append(shards, sh)
	}
	sort.Strings(shards)
	var lines []string
	for _, sh := range shards {
		c := b.Shards[sh]
		if c.Snapshot {
			lines = append(lines, fmt.Sprintf("%s: new snapshot, %d records", sh, c.Records))
		} else {
			lines = append(lines, fmt.Sprintf("%s: %d put, %d deleted", sh, c.Puts, c.Deletes))
		}
	}
	if len(b.NewKEV) > 0 {
		ids := b.NewKEV
		more := ""
		if len(ids) > maxListedKEV {
			more = fmt.Sprintf(" and %d more", len(ids)-maxListedKEV)
			ids = ids[:maxListedKEV]
		}
		lines = append(lines, "New in kev: "+strings.Join(ids, ", ")+more)
	}
	return strings.Join(lines, "\n")
}
