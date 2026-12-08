CREATE TABLE IF NOT EXISTS feed_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS shard_state (
    shard TEXT PRIMARY KEY,
    seq   INTEGER NOT NULL,
    -- The last time a sync said that a scan needed this shard (RFC 3339).
    -- PruneShards drops a shard that nothing needed for a long time. NULL
    -- means no sync marked it yet, and such a shard is never pruned.
    last_needed TEXT
) WITHOUT ROWID;

-- A record ID is unique inside one shard only, as in the pipeline store.
-- data is the record JSON compressed with feed.CompressBlob.
CREATE TABLE IF NOT EXISTS records (
    id    TEXT NOT NULL,
    shard TEXT NOT NULL,
    data  BLOB NOT NULL,
    PRIMARY KEY (shard, id)
) WITHOUT ROWID;

-- The primary key is the lookup index for RecordsFor: ecosystem and
-- normalized name come first.
CREATE TABLE IF NOT EXISTS affected (
    ecosystem TEXT NOT NULL,
    name_norm TEXT NOT NULL,
    shard     TEXT NOT NULL,
    record_id TEXT NOT NULL,
    PRIMARY KEY (ecosystem, name_norm, shard, record_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS affected_record ON affected (shard, record_id);

-- One row per CVE and signal shard, with only the fields of that shard
-- (feed.SignalPart). Signals joins the rows of a CVE into one feed.Signal.
CREATE TABLE IF NOT EXISTS signal_parts (
    cve   TEXT NOT NULL,
    shard TEXT NOT NULL,
    json  TEXT NOT NULL,
    PRIMARY KEY (cve, shard)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS eol (
    id      TEXT PRIMARY KEY,
    product TEXT NOT NULL,
    json    TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS eol_product ON eol (product);

CREATE TABLE IF NOT EXISTS products (
    id   TEXT PRIMARY KEY,
    json TEXT NOT NULL
) WITHOUT ROWID;

-- The app update guidance of the apps shard, one feed.AppGuide as JSON per
-- entry ID (spec 5.2). It is a table of its own because an apps entry has no
-- vuln, so it has no place in records.
CREATE TABLE IF NOT EXISTS app_guides (
    id   TEXT PRIMARY KEY,
    json TEXT NOT NULL
) WITHOUT ROWID;

-- The inputs that the scanners read (a lock file, an image, an app), with
-- the fingerprint of what was read and the components and not checked
-- entries it gave as JSON. A scan skips an input whose fingerprint did not
-- change. Kind is part of the key, because two scanners can read one path
-- (a Cellar folder is a formula and a runtime).
CREATE TABLE IF NOT EXISTS inputs (
    kind        TEXT NOT NULL,
    path        TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    json        TEXT NOT NULL,
    PRIMARY KEY (kind, path)
) WITHOUT ROWID;

-- The matches of each component at the last scan that matched it, as JSON.
-- component is the identity of the component as it was matched, so a
-- changed component has no row. A change to a record deletes the rows of
-- its packages through the index on ecosystem and normalized name, so a row
-- that is left is still true. area and path say which scan area found the
-- component and where, so that a scan deletes only the rows of what it
-- covered.
CREATE TABLE IF NOT EXISTS matches (
    component TEXT PRIMARY KEY,
    area      TEXT NOT NULL,
    path      TEXT NOT NULL,
    ecosystem TEXT NOT NULL,
    name_norm TEXT NOT NULL,
    json      TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS matches_package ON matches (ecosystem, name_norm);

-- The result of the last Go call check of each Go module (engine design
-- 5.3), by the path of its go.mod. fingerprint covers what the check read
-- (the go command, go.mod, go.sum, vendor/modules.txt and the records it
-- checked), so a scan runs the check again only when one of them changed,
-- or when the result is old enough to check again. json is the result by
-- record and module, or a failed check, with the time of the check.
CREATE TABLE IF NOT EXISTS gocalls (
    module      TEXT PRIMARY KEY,
    fingerprint TEXT NOT NULL,
    json        TEXT NOT NULL
) WITHOUT ROWID;

-- The stamps of the rules that made the inputs, matches and gocalls rows:
-- 'slow_version' (the hand-raised version of the image inputs and the Go
-- call results) and 'build' (the engine build). 'version' is the key of
-- engines before the build stamp. UseCacheStamps says what each clears.
-- The key 'things_rules' ('<slow version>:<build>') names the rules that
-- made the stored things; SaveThings writes it (ruling R471).
CREATE TABLE IF NOT EXISTS cache_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

-- The findings of the scans, by finding key. first_seen is the first scan
-- that found the key and is kept when a later scan finds it again; json is
-- the finding of the last scan that found it. area and path say which scan
-- area found it and where, so that a scan deletes only the stored findings
-- of what it covered.
CREATE TABLE IF NOT EXISTS findings (
    key        TEXT PRIMARY KEY,
    area       TEXT NOT NULL,
    path       TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    json       TEXT NOT NULL
) WITHOUT ROWID;

-- The owner's marks and the reviews of the harness, in one store (engine
-- design 6.2). A mark covers one finding key or a pattern: scope 'vuln' (a
-- primary ID), 'component' (ecosystem|name) or 'image' (a digest). One who
-- has one verdict for one scope and value, so the owner and the builder can
-- each have their own on the same finding. tier and facts are those of the
-- finding at the time of the mark; facts is a JSON finding.Facts.
CREATE TABLE IF NOT EXISTS marks (
    scope   TEXT NOT NULL,
    value   TEXT NOT NULL,
    who     TEXT NOT NULL,
    verdict TEXT NOT NULL,
    reason  TEXT NOT NULL,
    date    TEXT NOT NULL,
    tier    TEXT NOT NULL,
    facts   TEXT NOT NULL,
    -- When a cleanup first saw that no finding has this key any more, as
    -- RFC 3339 in UTC; empty while the finding exists. Cleanup deletes an
    -- irrelevant key mark 90 days after it. The date column cannot do this:
    -- it is the day of the decision, not the day of the fix.
    gone_since TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (scope, value, who)
) WITHOUT ROWID;

-- The findings that a notification was sent for, with their primary
-- vulnerability ID and the tier and facts (a JSON finding.Facts) at the time
-- it was sent. A CVE notifies again only when a finding of it is more urgent
-- than its rows (main design 7.2, ruling R28); the rows stay per key so the
-- history shows each finding that was sent.
CREATE TABLE IF NOT EXISTS notified (
    key   TEXT PRIMARY KEY,
    vuln  TEXT NOT NULL,
    tier  TEXT NOT NULL,
    facts TEXT NOT NULL,
    date  TEXT NOT NULL,
    -- When a cleanup first saw that the row is not live: its key is no stored
    -- finding and no stored finding has its vuln as its notification ID
    -- (every stored finding counts, also those of an area that the scan did
    -- not cover). Empty while live. Cleanup deletes the row 30 days after it.
    gone_since TEXT NOT NULL DEFAULT '',
    -- Which rule wrote the row: alert, summary, reminder or first (ruling
    -- R69). A row from before the channel existed was an alert, so it
    -- defaults to that.
    channel TEXT NOT NULL DEFAULT 'alert'
) WITHOUT ROWID;

-- The settings that the engine keeps before the app exists (engine design
-- 12.3): agent access on or off, since when, and the selected code folders.
-- One row per setting; a missing row is the default (access off, no folders).
CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

-- The output of the last scan, as the JSON that the scan command writes. The
-- MCP server answers the agent from it and never computes findings itself
-- (engine design 12.4). It has one row.
CREATE TABLE IF NOT EXISTS last_output (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    generated TEXT NOT NULL,
    json      TEXT NOT NULL
);

-- The things of the last scan that recorded its notifications: one row per
-- thing, with its place, the paths it covers (a JSON map from area to
-- paths), its JSON body, when a scan last saw it and the filter set of the
-- feed of the last scan that checked it (ruling R521; Open adds the column
-- to an older table). The next scan compares with these rows to tell which
-- things are done.
CREATE TABLE IF NOT EXISTS things (
    id      TEXT PRIMARY KEY,
    place   TEXT NOT NULL,
    paths   TEXT NOT NULL,
    body    TEXT NOT NULL,
    seen_at TEXT NOT NULL,
    filters TEXT NOT NULL DEFAULT '',
    worktrees TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

-- The things that were done (the update happened), with the time word of the
-- thing before it was done (today, this_week or later) and when a scan saw
-- it done. One thing can be done more than once, so the time is in the key.
CREATE TABLE IF NOT EXISTS things_done (
    id      TEXT NOT NULL,
    body    TEXT NOT NULL,
    "when"  TEXT NOT NULL,
    done_at TEXT NOT NULL,
    PRIMARY KEY (id, done_at)
) WITHOUT ROWID;

-- The "Tomorrow" marks: a thing that the owner put off until a time, with
-- the facts of the thing then, so that a worse fact can end the mark. One
-- mark per thing.
CREATE TABLE IF NOT EXISTS things_tomorrow (
    thing_id TEXT PRIMARY KEY,
    until    TEXT NOT NULL,
    facts    TEXT NOT NULL,
    created  TEXT NOT NULL
) WITHOUT ROWID;

-- The thing marks: one row for each flaw and place (the package, and its
-- lock file or Dockerfile, or the image name of an image package;
-- finding.MarkPlace) that the owner ignored in one thing, with the tier and
-- facts of the most urgent finding then, so that a worse fact brings the
-- thing back (R534, R535). Only the owner makes them, so there is no who.
-- keys holds the finding keys that the last recording scan hid with the row, as a JSON array, so
-- that a thing that gets a new ID can take its rows (R537). The table has no
-- schema version of its own, as app_guides (R509).
CREATE TABLE IF NOT EXISTS thing_marks (
    thing_id TEXT NOT NULL,
    flaw_id  TEXT NOT NULL,
    place    TEXT NOT NULL,
    reason   TEXT NOT NULL,
    date     TEXT NOT NULL,
    tier     TEXT NOT NULL,
    facts    TEXT NOT NULL,
    keys     TEXT NOT NULL,
    PRIMARY KEY (thing_id, flaw_id, place)
) WITHOUT ROWID;

-- The use of images that the Dockerfile and Compose files of the owner's
-- chosen folders gave (R557): one row for each file (kind dockerfile or
-- compose, json the use of the file), with the time of that scan; an older
-- build also wrote a folder row (kind folder), which no rule reads now
-- (R573). A scan with Docker off, or one that cannot read a folder, still
-- knows what the files said, so the use that they gave holds; an image is
-- unused only when the scan itself read every file that could use it. It is a cache of facts
-- that the scans write, not of the rules, so new cache stamps keep it.
-- The table has no schema version of its own, as app_guides (R509).
CREATE TABLE IF NOT EXISTS docker_files (
    path    TEXT PRIMARY KEY,
    kind    TEXT NOT NULL,
    json    TEXT NOT NULL,
    read_at TEXT NOT NULL
) WITHOUT ROWID;

-- The first sight of each flaw on each image tag: the first time that a scan
-- that saves its state showed the flaw ID on an image whose tag (the image
-- ref of its findings) is ref, with a tier other than hidden. It is the
-- clock of the pull advice (R687, R688): a tag set after it means that the
-- pulled copy still holds the flaw. A finding key and a notified row hold
-- the image digest, so a pull that brings a new copy starts them again,
-- while this row stays. A new row has the time of the saving scan that
-- writes it. Only a scan that covered the images, with feed data that can
-- give every finding of the images, drops the rows of the flaws that it did
-- not show. The table has no schema version of its
-- own, as app_guides (R509) and thing_marks (R534).
CREATE TABLE IF NOT EXISTS image_flaws_shown (
    ref         TEXT NOT NULL,
    flaw        TEXT NOT NULL,
    first_shown TEXT NOT NULL,
    PRIMARY KEY (ref, flaw)
) WITHOUT ROWID;
