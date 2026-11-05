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
