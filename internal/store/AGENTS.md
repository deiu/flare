# internal/store: the pipeline state

The SQLite state of the pipeline (`pipeline.db`): records, the change log, CVE facts, publish state, the changelog, the run history and the upload state.

- `CVEFacts.Shards`: the sorted record shards whose records name the CVE.
- `DropShard` deletes the rows of a retired shard with no change log.
- `withdrawals`: one row per record that its source withdrew and that is still withdrawn (R785). `Withdraw` writes it with an ordinary `del` change, `Put` removes it, and `WithdrawnBetween(after, upTo)` counts it for the drop check. The table is apart from `changes`, because the publish prunes `changes` before the upload of the same run reads them. `PruneWithdrawals` runs after an upload, or after the publish when the upload is off; `DropShard` removes the rows of its shard.
- `changelog` holds the newest 100 published seqs that changed a record. `kev_entered` holds the CVEs that got a row in the `kev` shard in a run.
- Run history: `runs` and `run_sources`, kept 90 days. `ReadRuns` reads it read-only. The upload fields of a run read as zero in an older database, and a run can have the result `not_uploaded` or `upload_later` (`run --publish-only`).
- Upload state: `uploaded_files` is what the bucket holds, with `unlisted_at` for the delete grace time. `upload_state` is the last manifest, changelog and `NOTICE.md` that went up. Open adds the `notice_sha256` column to an older database.
- `StartAfter`: a new store starts its first seq after the bucket's seq, and a store that has used a seq refuses it (R392).
