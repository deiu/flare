# internal/osvjson: the OSV conversion

Parses OSV records and converts them to feed records, in two steps. `Convert` is `ConvertFull` then `Slim`. The package imports `internal/match`, so that the slim step uses the matcher's own range check.

- `ConvertFull` holds the filters. They skip each affected entry that a source fact shows can never apply: the kernel and firmware sources of `feed.LeftOutSource`, a Debian `urgency` of `unimportant`, and an Alpine entry whose only fix is `0-r0`. A shard with no entry left gets no record. A filter change raises `feed.FilterSet`.
- `Slim` makes the record smaller and must not change any finding: `match.TrimCoveredVersions` on each entry, then `feed.CompactRecord`. `TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed` in `internal/finding` proves it.
- The conversion cases are in `testdata/golden/pipeline/osv/`; `-update` rewrites every `want.json`.
