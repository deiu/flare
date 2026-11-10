# The frozen test feed

This folder is a small feed for the engine tests. It is kept as plain JSON
lines, so you can read every record. `internal/testfeed` turns it into a signed
feed with the real pipeline publish code, so the files have the same format as
the feed the pipeline ships.

## The key

`test.key` and `test.key.pub` are a test key pair. The private key is in Git on
purpose, so every test can sign the feed. Because of this, the key must never
sign a real feed, and the engine must never trust it outside tests. The real
signing key is `feed.key` in the pipeline data folder. It never goes in the
repo.

## Layout

- `seq1/` holds the first publish. One file per shard, named with the shard ID
  (`npm.jsonl`, `flare-macapp.jsonl`, `kev.jsonl`, `epss.jsonl`,
  `severity.jsonl`, `epss-alpine.jsonl`, `severity-alpine.jsonl`, and so on).
  The `-alpine` pair holds the parts of the CVE that only an Alpine record
  names (`CVE-2024-99302`). There is no `-debian` pair: the one CVE that
  only a Debian record names, `CVE-2024-99303` (glibc with no fixed version,
  for the Docker group tests), has no KEV or EPSS signal, and its severity is
  in its record.
- Each line is one feed entry: `{"op":"put","id":...}` with a `vuln`, `signal`,
  `eol`, `product` or `app` body (a `signal` is a part: each signal shard
  file holds only the fields of its base shard, as `feed.SignalPart` writes
  them), or `{"op":"del","id":...}`.
- `seq2/` holds only the changes of the second publish (today one delete in
  `npm.jsonl`).

## How to add entries

- To add a record that a test needs and that changes nothing else, append a
  line to the shard file in `seq1/`. Create the file if the shard is new.
- To test a change over time (a new record, a changed record or a delete),
  add the lines to a new folder `seqN/` that holds only those changes. Name the
  shard file the same way. A del must name a record that exists.
- A vuln record goes in the shard of its ecosystem: `feed.ShardID` of the
  `ecosystem` field. `Build` refuses a record in the wrong shard, an unknown
  field, and a del of a record that is not there.
- Build the feed in a test with `testfeed.Build(t, outDir, "seq1", "seq2")`.
  The feed seq follows the order of the folders you pass.
