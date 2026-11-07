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
    compact_ms INTEGER NOT NULL DEFAULT 0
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
