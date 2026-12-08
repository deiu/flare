# internal/feed: the feed format

The format that the pipeline writes and the engine reads: records, shards, the zstd codec and the signed manifest. A change here changes both sides.

- Signal shards: the engine reads `kev`, `epss` and `severity`, and the pairs `epss-debian` and `severity-debian`, or `epss-alpine` and `severity-alpine`, when the Mac has an image of that distro. The helpers are in `shard.go`. For `SignalHomes`, an Ubuntu shard counts as no distro. The pipeline keeps the old `signals` shard only for apps of an older build, while `legacy_signals` is true.
- `SignalPart` and `MergeSignalPart` (`signalparts.go`) are the one rule of which field of a `Signal` goes into which shard.
- `CutSummary` (`summary.go`): every converter calls it. A text over 200 runes is cut at the last white space at or before rune 200 and ends with `…`.
- `leftout.go`: `LeftOutSource` is the one list of the Debian and Alpine kernel and firmware sources whose OSV entries the pipeline leaves out and the image scan lists as not checked. `FilterSet` is the stamp that the manifest signs. Raise it with every change of a filter, and raise `slowCacheVersion` in `internal/engine/engine.go` with every change of `LeftOutSource`, because the stored image reads keep the old list.
- `compact.go`: `CompactRecord` and `ExpandRecord`, the compact form of a malicious record with one entry. A field is left out only when it equals its derived value.
- The `apps` shard: `AppGuide`, `Entry.App`. `ValidCaskToken` and `ValidFormulaName` are the checks that let a name into a `brew upgrade` command (root Landmines, "Commands are never data").
- The signed manifest body also holds `expires`, `next_key`, `moved_to` and `filters`. `VerifyManifestWith` checks a set of keys and says which one signed.
