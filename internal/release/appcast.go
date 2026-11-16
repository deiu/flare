package release

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"time"
)

const sparkleNS = "http://www.andymatuschak.org/xml-namespaces/sparkle"

// Appcast makes the whole appcast from the record, newest first. It is never
// merged with the copy in the bucket, so the record is the one source (R679).
// The notes sit in each item's description so that the update window needs no
// second request.
func Appcast(c Config, record []Release) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<rss version=\"2.0\" xmlns:sparkle=\"" + sparkleNS + "\">\n")
	b.WriteString("  <channel>\n    <title>Flare</title>\n    <link>https://flarescan.dev/</link>\n")
	for i := len(record) - 1; i >= 0; i-- {
		r := record[i]
		if r.Version == "" {
			return nil, fmt.Errorf("release %d has no version", i)
		}
		b.WriteString("    <item>\n")
		b.WriteString("      <title>" + esc("Flare "+r.Version) + "</title>\n")
		b.WriteString("      <pubDate>" + r.Date.UTC().Format(time.RFC1123Z) + "</pubDate>\n")
		b.WriteString("      <sparkle:version>" + strconv.Itoa(r.Build) + "</sparkle:version>\n")
		b.WriteString("      <sparkle:shortVersionString>" + esc(r.Version) + "</sparkle:shortVersionString>\n")
		b.WriteString("      <sparkle:minimumSystemVersion>" + esc(r.MinimumSystemVersion) + "</sparkle:minimumSystemVersion>\n")
		// NotesFragment escapes "]]>", so the CDATA section cannot end early.
		b.WriteString("      <description><![CDATA[" + NotesFragment(r.Notes) + "]]></description>\n")
		b.WriteString("      <enclosure url=\"" + esc(c.URL("Flare-"+r.Version+".dmg")) + "\" length=\"" +
			strconv.FormatInt(r.Length, 10) + "\" type=\"application/octet-stream\" sparkle:edSignature=\"" +
			esc(r.EdSignature) + "\"/>\n")
		b.WriteString("    </item>\n")
	}
	b.WriteString("  </channel>\n</rss>\n")
	return b.Bytes(), nil
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
