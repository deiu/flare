# internal/publish: snapshots and the signed manifest

Writes the feed folder: snapshots, deltas, retention, the signed manifest, `changes.atom` and `NOTICE.md`.

- `Fields` sets the manifest's `expires`, `next_key` and `moved_to` from the `manifest_valid_for`, `next_key` and `moved_to` keys of `pipeline.yaml`, and `filters` from `feed.FilterSet`.
- The shard drop check (`FindDrops`, exit code 4 of the CLI) refuses a publish where shards lose many records (R68). Records that OSV withdrew since the last manifest (`store.WithdrawnBetween`) do not count as lost (R785); a loss that only they explain is an `Excused` entry, which `PublishWithExcused` returns and the run reports. `Publish` is the same with no `Excused`, for the callers that do not report. `Fields.Retired` shards are left out of the manifest and of the drop check; after the manifest, their store rows go with `DropShard` and their files and empty folder are removed.
- `changes.atom`: an unsigned Atom changelog of the last 100 publishes that changed a record, written after the manifest from the `changelog` table. Its ids come from a hash of the signing key and never name a host. A failure is `ErrChangelog` and does not fail the publish.
- `NOTICE.md` (in this package, embedded): the unsigned notice of the source licenses, written after the changelog. A failure is `ErrNotice` and does not fail the publish. Each source has a `### ` heading, which `notice_test.go` compares with the names in the app's `DataSources.swift`; keep the two in step. The section "Data that the feed leaves out" has no heading of that kind.
- `ParseManifest` reads a manifest envelope with no signature check (for the upload).
