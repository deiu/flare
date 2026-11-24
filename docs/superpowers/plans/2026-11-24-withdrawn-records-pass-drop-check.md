# Withdrawn records pass the drop check Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A shard loss that OSV marks as withdrawn no longer makes the drop check (R68) refuse the publish or the upload.

**Architecture:** The store keeps each withdrawal in a new table `withdrawals` (the `changes` table is pruned by the publish before the upload of the same run, so it cannot hold them). The OSV source uses the new mark. The drop check of the publish and of the upload subtracts, per shard, the withdrawn IDs since the seq it compares with, and the run reports each loss that the withdrawals let through.

**Tech Stack:** Go, SQLite (`internal/store`).

**Spec:** `docs/superpowers/specs/2026-11-24-withdrawn-records-pass-drop-check-design.md`

## Global Constraints

- Only the OSV field `withdrawn` makes a withdrawal. A record that no longer names a shard, a record that a full sync's sweep removes, and a 404 are never withdrawals.
- The thresholds stay: a drop is `lost > 100` and `lost*10 > was`, with `lost = was - now - withdrawn`.
- The feed format, the manifest, the deltas and the engine do not change: a withdrawn delete is an ordinary `del` change.
- An older `pipeline.db` opens and gets the table `withdrawals(source TEXT, shard TEXT, id TEXT, seq INTEGER, PRIMARY KEY(source, shard, id))` (`CREATE TABLE IF NOT EXISTS` in the schema of `Open`).
- The ruling of this change is R785. The owner decision is "accept withdrawals by themselves" (2026-11-24).

## Review Focus

- A record withdrawn and then put back (OSV un-withdraws it) in a later run before the next publish: it must not count as withdrawn (a `Put` removes its row).
- A refused run, then a second run: the second run must still subtract the withdrawals of the first (they are in the store, after `prev.Seq`).
- The upload check of a CI run, in the same run as the publish (which prunes `changes`): the bucket manifest is one seq behind; the upload must use `WithdrawnBetween(bm.Seq, m.Seq)` and pass. Test it through the pipeline: withdrawals, publish, then upload, on one store.
- An upload of local feed N after run N+1 was refused: the withdrawals of N+1 must not count (the upper bound `m.Seq`).
- A full sync that meets a withdrawn record: the record must be removed as withdrawn, not by `DeleteMissing`.
- A loss partly withdrawn and partly not: only the unexplained part counts against the thresholds.

### Task 1: The store marks withdrawals, and OSV uses the mark

**Files:**
- Modify: `internal/store/store.go` (schema of `Open`, `Put`, `DropShard`, new `Withdraw`, `WithdrawnBetween`, `PruneWithdrawals`)
- Modify: `internal/source/osv/osv.go` (`applyIncremental`, the full sync about lines 236 to 277)
- Test: `internal/store/store_test.go`, `internal/source/osv/osv_test.go`
- Docs: `internal/store/AGENTS.md`, `internal/source/AGENTS.md` (one line each)

**Interfaces:**
- Produces: `func (s *Store) Withdraw(source, shard, id string, seq int64) (bool, error)`: as `Delete` (an ordinary `del` change), and it writes or replaces the `withdrawals` row, in the same transaction, only when a record was deleted.
- Produces: `func (s *Store) WithdrawnBetween(after, upTo int64) (map[string]int64, error)`: per shard, the rows with `after < seq <= upTo`.
- Produces: `func (s *Store) PruneWithdrawals(upTo int64) error`: deletes the rows with `seq <= upTo`.
- `Put` deletes the row of its (source, shard, id); `DropShard` deletes the rows of its shard.

- [ ] **Step 1: Failing store test** `TestWithdrawnBetweenCountsOnlyWithdrawalsThatStand`: put records a, b, c, d in shard `s` at seq 1; at seq 2 `Withdraw` a, `Delete` b, `Withdraw` c; at seq 3 put c again; at seq 4 `Withdraw` d. Expect `WithdrawnBetween(1, 3) == {"s": 1}` (a only: b is a plain delete, c is back, d is after the bound), `WithdrawnBetween(1, 4) == {"s": 2}`, and after `PruneWithdrawals(2)`, `WithdrawnBetween(0, 4) == {"s": 1}`. Also: `PruneChanges(4)` leaves the counts as they are.
- [ ] **Step 2: Failing OSV tests**, beside the existing ones and with their fake fetcher: an incremental sync that reads a withdrawn record that is stored in two shards gives `WithdrawnBetween` 1 for each shard; a full sync whose zip holds a withdrawn record that is stored gives the same, and a record missing from the zip is not counted.
- [ ] **Step 3: Run them and see them fail.** `go test ./internal/store/ ./internal/source/osv/`
- [ ] **Step 4: Implement.** In the OSV full sync, collect the withdrawn IDs; before each shard's `DeleteMissing`, call `Withdraw` for each withdrawn ID (it reports false when the shard does not hold it), and count it in `r.stats.Deletes`. In `applyIncremental`, call `Withdraw` in place of `Delete` when `res.withdrawn`.
- [ ] **Step 5: Run the tests, see them pass, and break each new test once** (`docs/conventions/prove-each-new-test.md`).

### Task 2: The drop check subtracts withdrawals, and the run reports them

**Files:**
- Modify: `internal/publish/publish.go` (`findDrops`, `FindDrops`, `Publish`)
- Modify: `internal/upload/upload.go` (the R68 check, about line 170)
- Modify: `internal/pipeline/pipeline.go` (`Report`), `cmd/flare-pipeline/main.go` (summary)
- Test: `internal/publish/*_test.go` (the existing drop table test), `internal/upload/*_test.go`, `internal/pipeline/*_test.go` or `cmd/flare-pipeline` (one case each, see below)
- Docs: `internal/publish/AGENTS.md`, `internal/upload/AGENTS.md`, `cmd/flare-pipeline/AGENTS.md`, `deploy/README.md` (section "refused: shard X has N records"), `deploy/ci/README.md` (exit code 4 at about line 113, and the `accept_drops` run at about line 127), `docs/superpowers/rulings.md` (R785), `docs/DECISIONS.md` section 3 (one line).

**Interfaces:**
- Consumes: `Store.WithdrawnBetween`, `Store.PruneWithdrawals` (Task 1).
- Produces: `type Excused struct { Shard string; Was, Now, Withdrawn int64 }` in `internal/publish`: a shard whose loss the old rule refuses and the withdrawals let through.
- Produces: `func FindDrops(prev feed.Manifest, counts map[string]int64, withdrawn map[string]int64, retired []string) ([]Drop, []Excused)`; `findDrops` the same with the retired set.
- Produces: `Report.Excused []publish.Excused`; the summary prints one line per entry: `accepted: shard <s> lost <was-now> records, <withdrawn> withdrawn upstream` and the run logs the same at INFO.

- [ ] **Step 1: Failing table test** for `findDrops`, a row per branch (was, now, withdrawn: result):
  - 2643, 1530, 0: a drop (the case of 2026-11-24).
  - 2643, 1530, 1050: excused (unexplained 63).
  - 1000, 500, 300: a drop (unexplained 200 > 100 and 2000 > 1000).
  - 1000, 950, 0: neither (a loss of 50).
  - a retired shard, 2643, 0, 0: neither.
- [ ] **Step 2: Failing tests of the upload.** (a) Pipeline level, on one store: withdrawals, then a publish (which prunes `changes`), then the upload against a bucket one seq behind: not refused, and the withdrawals up to the local seq are pruned after it. (b) Upper bound: local feed N, withdrawals stored at N+1 only, bucket at N-1 with a loss in N that has no withdrawal: the upload is refused.
- [ ] **Step 3: Run them and see them fail.**
- [ ] **Step 4: Implement.** `Publish` reads `WithdrawnBetween(prev.Seq, seq)` (prev.Seq is 0 when there is no previous manifest) before the check. The upload reads `WithdrawnBetween(bm.Seq, m.Seq)`, and after an upload that worked calls `PruneWithdrawals(m.Seq)`. With the upload off, the pipeline calls `PruneWithdrawals(seq)` after the publish. The run fills `Report.Excused` from the publish (expose it from `Publish` in the way that changes the fewest callers, for example a field on the returned value or a second return; say which in the report).
- [ ] **Step 5: Docs.** Every line that says a loss always stops the run is made true; R785 in `docs/superpowers/rulings.md` (decision, reason, cost if wrong: a mass withdrawal by mistake at OSV reaches the engines unchecked); one line in `docs/DECISIONS.md` section 3.
- [ ] **Step 6: Verify.** `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`. All pass. No live test: the OSV source change is covered by the fake fetcher, and a live run would publish the real feed.
