# internal/engine: the scan

`Run` (`engine.go`) is one scan: areas `mac` (apps, Homebrew, runtimes, extensions, macOS, Safari), `code` (lock files) and `docker` (images, Dockerfiles), then the sync, exposure, match, the Go call check, findings, marks, things, done things, notifications and the output. `config.go` has the options and resource limits. A scan reads again only changed inputs and matches again only changed components; a new build (the SHA-256 of the executable, `buildstamp.go`) redoes the matches, the non-image inputs and the things by itself. Two builds that scan one database in turn (an old `mcp` process after an update, a `bin/flare-engine`) redo them at each turn, so no done row is recorded until one stops. Raise `slowCacheVersion` only for a change of what the image scan fills or of the Go call results, and write the new pair to `internal/engine/testdata/slowcache.json`: a test fails when the stored image inputs of its test images change and the version does not.

## Feed

- `FeedLocation` and `FeedTrust`: `--feed` (fixed, no move followed), else a stored signed `moved_to`, else the build's URL, else the development fallback; `--pubkey` is one exact key, else the build's keys. A refused or unreadable move is a line of `errors`; the `--feed` line is `Stats.FeedInfo`.
- The engine reads no file of `flare-pipeline/` except the fallback feed folder. `feed_source` is a host or `folder`, never a path.
- A "not newer" sync scans and covers as after a 304, with a note in `errors`.
- The `apps` shard, the distro signal shards and `flare-browser-extension` are not core (`globalShard`): a missing `apps` keeps the coverage; a stale distro shard keeps that distro's stored findings and a missing one changes no coverage; a stale or missing browser extension shard keeps only the stored findings of extensions.

## What a scan may write

A recording scan (`--notify`) and a `KeepState` scan save. A scan with neither (an agent, the harness, `flare_scan`) is dry and writes no state.

- A dry scan gives each done thing its own time with `not_recorded`. Only a saving scan writes the done row, and its time then stays.
- No done row for a thing that leaves while the stored things come from other rules, another filter set or (for that row) another `scan_worktrees`, nor while its own finding keys are still there, hidden ones too (a hidden finding of another key does not block it), nor, for a repo or a Docker entry, when its location or a path of it is in an excluded folder below a chosen folder (`InExcluded`).
- A thing whose stored row has another non-empty `version` gets `updated_from` and `updated_at` (this scan); with the same version it keeps those of the row (`carryUpdate`). A dry scan shows them and stores nothing.
- Image flaw first sights: a saving scan writes the time of this scan, never an older `first_seen`, and drops rows only when the images were covered and no shard that an image reads had a gap. A dry scan writes none.

## Marks (`marks.go`, `thingmarks.go`, `tomorrow.go`)

- A Tomorrow mark follows its thing to a new ID when each finding of the new thing was in the old one.
- An ignore hides a finding when its thing ID, flaw ID and `finding.MarkPlace` match a `thing_marks` row, whatever the version, so a new package or file with the same flaw brings the thing back. A row follows its thing by its `keys`: a saving scan stores the follow, a dry scan applies it in memory only, the summary does not follow. An unreadable row is skipped with one error line.
- `IgnoreThing` refuses with `ErrThingChanged` when the saved thing holds a key that the person did not see (R538). `UnignoreThing` also deletes the rows of an old ID that follows to the thing.

## Passes on every scan, outside the caches

- `applyLockstep` (`lockstep.go`): checks each lift of `things.LockstepLifts` with `match.ProvenAt`, then `finding.ApplyLockstep`.
- `applyParentRanges` (`pnpmranges.go`): the range that each parent of an indirect pnpm package declares under `node_modules/.pnpm`.
- `applyGoRequires` (`gorequires.go`): reads the go.mod of each Go fix target from the module cache (`GOMODCACHE`, else `<home>/go/pkg/mod`) and raises the target of a module that a require line needs, after `match.ProvenAt` (a malicious record stops it). A file that is missing, over 1 MiB or not regular changes nothing. It follows the matches, not the shown findings (R641).
- A malicious npm package gets the "not installed" steps when its `node_modules` folder does not exist.
- The finding post-passes (`ApplyRecordNotes` to `ApplyPullAdvice`) take the raw components, so hidden findings count. `codeReadInFull` is true only when the code area had no error line and no not checked go.mod, worktree, excluded, gone, unreadable or cloud folder.

## Docker images group (`docker.go`)

`applyDockerUse` runs `docker.UseOf` and stores the use of the files in `docker_files`. A stored row gives use, never proof: an image is unused only when the owner has a chosen folder and this scan's walk read each one in full. The output gets the group thing `docker`; `progress` and `out.Actions` count entries. `mark --thing docker` is refused with exit 64. The banner counts the group as one card: `cardsByKey` (`cards.go`) maps each finding key to the top-level thing of the output, so an entry key maps to `docker` (R788). `TestWriteTheAppDockerFixture` writes the app's Docker fixture.

## Summary (`summary.go`)

`Summary` applies the marks and the "Tomorrow" holds to the saved findings, then calls `finding.BuildSummary`. It sets `OpenUrgent`: the cards (`cardsByKey` of the saved things; a key of no thing is a card of its own) that hold an active finding of tier `notify` or `EngineDue`, with or without a fix. When the things cannot be read, each Urgent key is a card of its own and the summary does not fail; the summary output has no errors field, so the error is not shown. `SummaryBanner` words the banner (R789): "<N> new high items" ("<N> new items" when `NewUrgent` > 0), the top title, and "<M> urgent items are still open." when `OpenUrgent` > 0.

## Check of one area (`merge.go`)

A whole-Mac scan and a merge (`Options.Merge`) write the saved output; a one-area scan with `--folders` or no `--merge` does not. The merge takes the checked area from the check and the rest from the saved output, then rebuilds order, Docker group, progress, `ignored`, actions and texts. A failed area keeps its saved not checked entries and `area_scans` time, and the things of a place that the check could not read stay. `checkBlind` never counts a merge as complete, and a merge never ends the first scan.
