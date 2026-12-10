# internal/edb: the engine database

SQLite (`schema.sql`), still schema version 6. New columns (`addThingsColumn`) and the tables `thing_marks` and `image_flaws_shown` (`CREATE TABLE IF NOT EXISTS`) came with no new version. The v6 upgrade dropped the old `signals` table and its state row, so marks stay and no `sync --reset` is needed.

It holds the feed data, the stored findings, the things of the last scan, the done things, the Tomorrow and ignore marks, the marks and reviews of the harness, the notified findings with their channel, the alert state, the scan caches (inputs, matches, Go call results), the Docker file use, the image flaw first sights, the settings, the last scan output and the feed state.

- Records are stored zstd-compressed in feed form; `decodeRecord` expands a compact record, so every reader sees the full one.
- `signal_parts` join in this order: distro parts first, the general parts last, so a frozen distro part never overrides a current general one. Among distro parts, the shard with the higher stored seq wins.
- A package or distro shard that no scan needed for 30 days and no stored input needs is dropped. A done row goes after 7 days; a Tomorrow row 7 days after its end once its thing has no row.
- Each `things` row keeps `filters` (emptied by `ResetFeed`) and `worktrees` of the last scan that checked it; `things_rules` in `cache_meta` (`<slow version>:<build stamp>`) names the rules that made them. `cache_meta` also holds `slow_version`, `build` and `version`, the key of engines before the build stamp; `UseCacheStamps` says what each clears.
- `thing_marks`: only the owner makes them. `ThingMarks` leaves out a bad row and returns an error for it. The harness reads `marks` and reviews, never `thing_marks`.
- `docker_files`: a `folder` row of an older build is skipped and proves nothing.
- Settings: `scan_worktrees` is off and `excluded_folders` is empty when there is no row.
- `feed_meta` (`feedmeta.go`) is cleared by one `ResetFeed`.
