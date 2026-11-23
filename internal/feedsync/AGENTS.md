# internal/feedsync: the engine sync

Downloads the feed from a folder or URL, verifies it and applies the needed shards to `internal/edb`. It also holds the feed check of `flare-engine feed-check`.

- `NeededShards` always holds `apps`. It adds the `-debian` signal pair for a `Debian:*` input and the `-alpine` pair for an `Alpine:*` one. The engine passes `Flare:browser-extension` for a Chrome extension or Firefox add-on (no ecosystem before `match.Resolve`), so a scan syncs `flare-browser-extension` only on a Mac with one. `flare-engine sync` follows the stored ecosystems.
- Trust: a `Trust` holds the keys of the build, plus the one key that a signed `next_key` announced and the build still vouches for, unless `Exact` (for `--pubkey`). The feed identity is the hash of the signing key.
- The manifest request has `If-None-Match` or `If-Modified-Since`. A 304 plans from the stored envelope.
- "Not newer" (`Result.NotNewer`): a manifest of the same feed with a lower seq. Nothing is applied, stored or followed; the needed shards and `feed_checked` still move, with one note; a needed shard that the database lacks is stale. Another key is still `ErrSeqBackward`, and a move target with a lower seq is `ErrMoveTargetOlder`.
- `SyncFeed` follows one signed `moved_to`: checked, read and verified at the new address first, and stored only then. A redirect is never a move.
- It stores the verified manifest with its validators, the signed `expires` and `filters` (`SetFeedFilters`; a "not newer" sync keeps the stored one) and the check time.
- `Check` (`check.go`): one `GET manifest.json` with the stored validator of the same address and no other request. It reads the database read-only and writes nothing. It says `Newer` only for a verified higher seq of the stored feed, or any verified manifest while no feed is stored. On a 304 it does not verify the stored manifest again.
