# cmd/flare-pipeline: the pipeline CLI

The command that collects the sources, publishes the signed feed and uploads it to the bucket. `run` and `upload` change the owner's real feed and bucket: read the root Landmines first.

## Subcommands

- `run`: one run (`internal/pipeline`). `--accept-drops` accepts a shard drop that the drop check refused. `--publish-only` publishes and leaves the upload to a later `upload` (the feed workflow saves the state between the two, R839); with the upload off it is a usage error (64), refused before any folder or lock. The summary gives each source's duration, bytes and requests, an `upload` line after `manifest seq=` when the upload ran (or `upload left to a later step` after `--publish-only`), one `accepted: shard <s> lost <n> records, <w> withdrawn upstream` line for each loss that withdrawals let through the drop check (R785), and a total line.
- `runs`: the run history of `pipeline.db` (`--limit`, `--sources`). Read-only, no lock, and it never makes the file. A run that uploaded shows `upload_files=`, `upload_bytes=` and `upload_deleted=`; `--sources` adds its `upload error:`.
- `upload`: uploads the current local feed with no run. It takes the run lock and records no run. `--accept-drops`; `--timeout` (default 1h).
- `upload --check`: reads only the bucket's manifest and sends a HEAD for each file that it names. It prints the `curl` lines for `public_url` and does not request them.
- `serve`, `keygen`, `mapping-candidates`.

## Exit codes

The codes are the constants in `main.go`. Facts that the code does not make plain:

- 6 (`exitBucketAhead`, the bucket is ahead of the store, before the run or at the upload after a local publish) wins over 5 and 2. 5 (published locally, upload failed) wins over 2.
- `upload` exits 0, 1, 3 (a run holds the lock), 4, 5 or 6. 1 is also a stop, and a local feed that is missing or does not match.
- `upload --check` exits 1 when a file is missing, holds other bytes, or the bucket cannot be read.
