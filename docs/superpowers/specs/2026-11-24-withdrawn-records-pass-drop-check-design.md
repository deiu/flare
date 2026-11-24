# Withdrawn records pass the drop check: design

Date: 2026-11-24. Size: a small change to the pipeline.

## Intent

On 2026-11-24 OSV withdrew about 1,500 Debian records in one batch. The
shard `debian-11` fell from 2,643 to 1,530 records, the drop check (R68)
refused the publish, and the feed stayed old until the owner started a run
by hand with `accept_drops`. The owner wants a loss that OSV itself marks as
withdrawn to pass the check with no run by hand (owner, 2026-11-24: "Yes,
accept withdrawals by themselves"). Every other loss still stops the run.

## Rule

A record counts as withdrawn only when the OSV record that the pipeline
read has the field `withdrawn`. Nothing else counts:

- A record that is still there but no longer names a shard (for example, a
  Debian record that drops `Debian:11`) is not a withdrawal. A format change
  upstream looks the same, and the check exists to catch it.
- A record that a full sync no longer finds (the sweep, `DeleteMissing`) is
  not a withdrawal.
- A record that is listed but returns 404 is kept, as today.

The check of a shard becomes: `lost = was - now - withdrawn`, where
`withdrawn` is the number of records of that shard that were deleted as
withdrawn after the seq that `was` comes from, and not put back since. The
thresholds stay: more than 100 records and more than 10% of `was`.

## Where

1. `internal/store`: a new table `withdrawals(source, shard, id, seq)`,
   one row per withdrawn record, with the key (source, shard, id). A new
   `Store.Withdraw(source, shard, id, seq)` deletes like `Delete` (an
   ordinary `del` change, so the deltas of the feed do not change) and
   writes or replaces the row. A `Put` of the same (source, shard, id)
   removes the row, so a record that OSV puts back no longer counts.
   `Store.WithdrawnBetween(after, upTo int64) (map[string]int64, error)`
   counts the rows per shard with `after < seq <= upTo`.
   `Store.PruneWithdrawals(upTo int64)` deletes the rows with `seq <= upTo`;
   `DropShard` deletes the rows of its shard. The rows cannot live in the
   `changes` table: `Publish` prunes `changes` up to its seq before the
   upload of the same run, so the upload check would find nothing (found
   by the builder before the first edit; builder call).
2. `internal/source/osv`: an incremental sync calls `Withdraw` for a
   withdrawn record. A full sync calls `Withdraw` for each stored record of a
   withdrawn ID before its sweep, so the sweep does not delete it as missing.
3. `internal/publish`: `findDrops` takes the withdrawn counts and subtracts
   them; `Publish` reads them with `WithdrawnBetween(prev.Seq, seq)`.
4. `internal/upload`: the check against the bucket's manifest does the same
   with `WithdrawnBetween(bucketManifest.Seq, localManifest.Seq)`, so a CI
   run is not refused at the upload. The upper bound keeps the withdrawals
   of a later, refused run out of the upload of an older local feed.
   After an upload that worked, the upload calls
   `PruneWithdrawals(localManifest.Seq)`. With the upload off, the pipeline
   calls it after the publish with the published seq.
5. The run log: when withdrawals cover a loss that the old rule would have
   refused, the run logs one line per shard, for example
   `shard debian-11 lost 1113 records, 1050 withdrawn upstream; accepted`,
   and the summary prints it, so the owner sees it in the GitHub summary.

## Approaches

- Chosen: keep the withdrawals in their own table of the store. It survives a
  refused run (the state is saved and the next run must still know) and
  serves both the publish and the upload check.
- Not chosen: a column on the `changes` table: the publish prunes that
  table before the upload of the same run reads it.
- Not chosen: count the withdrawals of the current run in memory. A refused
  run saves its deletes, so the next run would not know them, and the upload
  check could not see them.
- Not chosen: a shard-level rule ("accept when the shard's source had
  withdrawals"). It would let a format break through whenever one withdrawal
  arrives in the same run.

## Non-goals

- No change for CVE List (`REJECTED` records) or other sources; OSV only.
- No change to the feed format, the manifest or the engine.
- `accept_drops` in the workflow stays, for a loss that is real but not
  marked as withdrawn.

## Cost if wrong

A mass withdrawal by mistake at OSV reaches the engines with no check. The
owner accepted this.

## Left to the builder

- The exact log words, the migration code, the test cases (one table test
  for the drop rule with a withdrawn column; one store test for
  `WithdrawnBetween` with a withdrawal that is put back later; one OSV test for
  each sync mode).
