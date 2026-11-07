# Feed decoupling: the agent's QA run (2026-11-07)

An agent ran the engine part of `docs/QA.md`, section 4d, in isolation. It did not use the owner's key, `pipeline.db`, feed folder, engine database or app. The app UI steps still need the owner.

## Setup

- Three new Ed25519 test keys (A, B, C), made in the agent's scratch folder.
- A copy of the source with `internal/feedtrust/trust.json` set to key A only, built with `-ldflags -X ...feedtrust.buildURL=http://127.0.0.1:18791/`. This is an engine whose build trusts key A and whose feed address is a test port.
- A scratch publisher that runs the real `publish.Publish` with `publish.Fields` (`expires`, `next_key`, `moved_to`) on a scratch store, from the golden test feed (`testdata/golden/feed/seq1`, `seq2`).
- `flare-pipeline serve` on `127.0.0.1:18791` (feed 1) and `127.0.0.1:18792` (feed 2, a copy of feed 1 after each publish), and a small logging proxy on `127.0.0.1:18793`.
- The engine ran with `--data`, `--home` and `--root` in scratch folders and `--areas mac`.
- After the run, every process stopped and every file was removed.

## Results

| Check (QA 4d step) | Result | Proof |
|---|---|---|
| Feed line of `scripts/build-app.sh` (1) | Pass | `FLARE_FEED_URL=` prints `feed: development fallback: the local feed folder`; `FLARE_FEED_URL=http://127.0.0.1:18791/` prints `feed: http://127.0.0.1:18791/ (from FLARE_FEED_URL)`; with the variable unset, `feed-url.local` is used: `(from feed-url.local)`. The agent ran only the address part of the script, not a build. |
| Key from the build (4) | Pass | With `HOME` set to an empty folder and no `--pubkey`, a scan of a folder feed signed by key A works: `{"feed_seq":11,"feed_source":"folder",...,"errors":[]}`. The empty home folder stayed empty. |
| Output fields (3, 5) | Pass | First scan: `"feed_generated":"2026-11-07T15:25:58Z","feed_expires":"2026-11-09T15:25:58Z","feed_checked":"2026-11-07T15:26:19Z","feed_source":"127.0.0.1:18791"`. `feed_expires` is 48 h after `feed_generated` (R315). A folder feed gives `"feed_source":"folder"` (R317). |
| Conditional requests (6) | Pass | Proxy log: first scan `GET /manifest.json IMS="" -> 200`, then the shards; second scan `GET /manifest.json IMS="Sat, 07 Nov 2026 15:25:58 GMT" -> 304` with no shard request. After a new publish: `IMS="Sat, 07 Nov 2026 15:25:58 GMT" -> 200`. `feed_checked` moves on with each read (R316). |
| Move (7.1) | Pass | Seq 3 with `moved_to: http://127.0.0.1:18792/`: `"feed_source":"127.0.0.1:18792","errors":[]`; `feed_meta` has `manifest_url = http://127.0.0.1:18792/` and `moved_from = ["http://127.0.0.1:18791/"]`. The next scan: `"feed_source":"127.0.0.1:18792","errors":[]` (already here, R349). |
| Refusal to go back (7.2) | Pass | Seq 4 with `moved_to: http://127.0.0.1:18791/`: the feed stays at 18792, and `errors` is `["The feed says that it moved to http://127.0.0.1:18791/, but Flare refused the address: the feed would move back to an address that it left."]` (R348). |
| `sync --reset` (7.3) | Pass | Seq 5 without `moved_to`: the scan stays at 18792 with no error. `sync --reset` prints `feed seq 5: 7 shards updated`, exit 0; `moved_from` is gone and `manifest_url` is the build address. The next scan: `"feed_source":"127.0.0.1:18791","errors":[]` (R314). |
| `--feed` does not follow a move | Pass | `scan --feed <folder> --format text` prints `The feed says that it moved to http://127.0.0.1:18792/, but --feed was given, so Flare did not follow it.`, and the stored address stays the folder (R348). |
| Expired feed (8, engine part) | Pass | Seq 6 with `manifest_valid_for` 1 s, scanned 2 s later: exit 0, `"feed_expires":"2026-11-07T15:27:26Z"` before `"feed_checked":"2026-11-07T15:27:27Z"`, `errors` empty. The engine keeps the data and reports the end; the app decides the words. |
| Key rotation (`next_key`) | Pass | Seq 7, signed by A with `next_key` = B: `feed_meta` gets `accepted_key` and `accepted_key_announcer`. Seq 8, signed by B: the scan works with no reset; `pubkey_hash` stays the hash of A, so it is the same feed (R313). Seq 10, signed by C (never announced): `scan` exits 4 with `the feed was refused: feedsync: feed: bad manifest signature`, `sync` exits 4, and the stored seq stays 8. |
| Late read (9, engine part) | Pass | With the server on 18791 stopped, `scan` exits 1 with `connection refused`, and `feed_checked` keeps the time of the last read (`2026-11-07T15:27:37Z`), which the app uses for "Flare last read the feed <age>". |
| `--notarize` refuses the fallback (11) | Pass | `FLARE_FEED_URL= scripts/build-app.sh --notarize` and `FLARE_FEED_URL=http://127.0.0.1:18791/ scripts/build-app.sh --notarize` each exit 1 at once with `error: --notarize needs an https:// feed URL in FLARE_FEED_URL or feed-url.local (now: "...")`. Nothing was built or uploaded (R311, R338). |

## Bugs found

None.

## Observation

`serve` (Go's file server) sends `Last-Modified` with whole seconds and no `ETag`. When the pipeline publishes twice in the same second, and the engine read the first manifest in that second, the engine gets a 304 for the second manifest and keeps the first until the next publish. The agent saw this only because its scratch publisher published within one second; a real run publishes once an hour. It is why the first try of the key C row (seq 9, published in the same second as seq 8) gave exit 0 with no error: the engine got a 304 and never read the manifest of key C. The same check one second later (seq 10) read it and refused it with exit 4, as the table shows. Phase 3 (R2 sends an `ETag`) removes it. No change.

## Still for the owner

The app UI parts of steps 2, 3, 6 to 10 (the Health tab words, the light, the popover footer) and step 2 (no reset with the owner's real database). `feed-url.local` exists at the repo root now; step 1 asks that it does not exist, or use `FLARE_FEED_URL=` for the build.
