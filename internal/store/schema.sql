CREATE TABLE IF NOT EXISTS records (
    source TEXT NOT NULL,
    shard  TEXT NOT NULL,
    id     TEXT NOT NULL,
    hash   TEXT NOT NULL,
    body   TEXT NOT NULL,
    PRIMARY KEY (source, shard, id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS records_shard ON records (shard, id);

CREATE TABLE IF NOT EXISTS changes (
    n      INTEGER PRIMARY KEY AUTOINCREMENT,
    seq    INTEGER NOT NULL,
    source TEXT NOT NULL,
    shard  TEXT NOT NULL,
    id     TEXT NOT NULL,
    op     TEXT NOT NULL,
    body   TEXT
);
CREATE INDEX IF NOT EXISTS changes_shard_seq ON changes (shard, seq);

CREATE TABLE IF NOT EXISTS aliases (
    cve    TEXT NOT NULL,
    source TEXT NOT NULL,
    shard  TEXT NOT NULL,
    id     TEXT NOT NULL,
    PRIMARY KEY (cve, source, shard, id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS aliases_record ON aliases (source, shard, id);

CREATE TABLE IF NOT EXISTS source_state (
    name  TEXT PRIMARY KEY,
    state TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS cve_facts (
    cve         TEXT PRIMARY KEY,
    cna         TEXT NOT NULL DEFAULT '',
    adp         TEXT NOT NULL DEFAULT '',
    nvd         TEXT NOT NULL DEFAULT '',
    nvd_checked INTEGER NOT NULL DEFAULT 0,
    kev         TEXT,
    apple       INTEGER NOT NULL DEFAULT 0,
    google      INTEGER NOT NULL DEFAULT 0,
    epss        REAL NOT NULL DEFAULT 0,
    percentile  REAL NOT NULL DEFAULT 0
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS publish_state (
    shard TEXT PRIMARY KEY,
    state TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS run_seq (
    id  INTEGER PRIMARY KEY CHECK (id = 1),
    seq INTEGER NOT NULL
);

-- The run history: one row per pipeline run and one per source of the run.
-- Times are Unix milliseconds in UTC; durations are milliseconds.
CREATE TABLE IF NOT EXISTS runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    start_ms   INTEGER NOT NULL,
    end_ms     INTEGER NOT NULL,
    full       INTEGER NOT NULL,
    seq        INTEGER NOT NULL,
    result     TEXT NOT NULL,
    error      TEXT NOT NULL DEFAULT '',
    publish_ms INTEGER NOT NULL DEFAULT 0,
    compact_ms INTEGER NOT NULL DEFAULT 0,
    upload_ms      INTEGER NOT NULL DEFAULT 0,
    upload_files   INTEGER NOT NULL DEFAULT 0,
    upload_bytes   INTEGER NOT NULL DEFAULT 0,
    upload_deleted INTEGER NOT NULL DEFAULT 0,
    upload_error   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS runs_start ON runs (start_ms);

CREATE TABLE IF NOT EXISTS run_sources (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id      INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    duration_ms INTEGER NOT NULL,
    puts        INTEGER NOT NULL,
    deletes     INTEGER NOT NULL,
    warnings    INTEGER NOT NULL,
    error       TEXT NOT NULL DEFAULT '',
    -- requests and bytes are NULL when unknown (a Git source does not
    -- download through the fetch client).
    requests          INTEGER,
    bytes             INTEGER,
    limiter_wait_ms   INTEGER NOT NULL DEFAULT 0,
    limiter_blocked   INTEGER NOT NULL DEFAULT 0,
    backoff_ms        INTEGER NOT NULL DEFAULT 0,
    rate_limit_stop   INTEGER NOT NULL DEFAULT 0,
    skipped           INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS run_sources_run ON run_sources (run_id);

-- One row per published seq that changed at least one record; the body is
-- JSON with the counts of each shard and the CVEs that entered kev. Publish
-- keeps the newest 100 and renders changes.atom from them (R385).
CREATE TABLE IF NOT EXISTS changelog (
    seq       INTEGER PRIMARY KEY,
    generated INTEGER NOT NULL, -- Unix ms
    body      TEXT NOT NULL
);

-- The CVEs that got a row in the kev shard in a run (R384). The change log
-- keeps only the last state of an ID, so it cannot tell a new KEV entry from
-- a changed one; the signals source records the new ones here.
CREATE TABLE IF NOT EXISTS kev_entered (
    seq INTEGER NOT NULL,
    cve TEXT NOT NULL,
    PRIMARY KEY (seq, cve)
) WITHOUT ROWID;

-- What the bucket holds, as far as this pipeline knows (spec 5.9, 5.10). A row
-- goes in only after the PUT returned 200. Times are Unix milliseconds.
CREATE TABLE IF NOT EXISTS uploaded_files (
    path        TEXT PRIMARY KEY,
    sha256      TEXT NOT NULL,
    size        INTEGER NOT NULL,
    uploaded_at INTEGER NOT NULL,
    unlisted_at INTEGER NOT NULL DEFAULT 0 -- 0 while the uploaded manifest names the file
) WITHOUT ROWID;

-- The last manifest, changelog and notice of the source licenses that went
-- up: one row.
CREATE TABLE IF NOT EXISTS upload_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    manifest_seq    INTEGER NOT NULL,
    manifest_sha256 TEXT NOT NULL,
    atom_sha256     TEXT NOT NULL DEFAULT '',
    uploaded_at     INTEGER NOT NULL,
    notice_sha256   TEXT NOT NULL DEFAULT ''
);

-- The records that OSV withdrew and that are still withdrawn (R785): one row
-- per (source, shard, id), with the seq of the withdrawal. The drop check
-- subtracts them. They cannot live in the changes table, because the publish
-- prunes it before the upload of the same run reads them. A Put of the
-- record removes its row; the upload (or the run, with the upload off)
-- prunes the rows up to the seq that went out.
CREATE TABLE IF NOT EXISTS withdrawals (
    source TEXT NOT NULL,
    shard  TEXT NOT NULL,
    id     TEXT NOT NULL,
    seq    INTEGER NOT NULL,
    PRIMARY KEY (source, shard, id)
) WITHOUT ROWID;
