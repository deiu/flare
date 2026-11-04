CREATE TABLE IF NOT EXISTS feed_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS shard_state (
    shard TEXT PRIMARY KEY,
    seq   INTEGER NOT NULL
) WITHOUT ROWID;

-- A record ID is unique inside one shard only, as in the pipeline store.
CREATE TABLE IF NOT EXISTS records (
    id    TEXT NOT NULL,
    shard TEXT NOT NULL,
    json  TEXT NOT NULL,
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

CREATE TABLE IF NOT EXISTS signals (
    cve  TEXT PRIMARY KEY,
    json TEXT NOT NULL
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
