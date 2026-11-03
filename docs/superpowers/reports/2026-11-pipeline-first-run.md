# Pipeline first live run (2026-11-03)

## Setup

- Binary: `go build -o bin/flare-pipeline ./cmd/flare-pipeline` on branch `feature/pipeline` (commit 0a95eac).
- Mac: Apple silicon, macOS 26 (Darwin 25.6.0).
- Config: `pipeline.local.yaml` (not committed) with `osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]`. All other keys use the defaults.
- Key: `bin/flare-pipeline keygen --config pipeline.local.yaml`.
- The CVE List baseline was already in the cache from an earlier test, so the full run did not download it again. The OSV zips, the Git repositories (Homebrew, Node.js security-wg), KEV, EPSS, SOFA and endoflife.date were fetched live.
- To measure one day of signals churn without waiting a day, the full run used the EPSS file of 2026-11-02 (`epss_scores-2026-11-02.csv.gz`). The incremental run used the current file (score date 2026-11-03).

## Full run (`run --full`)

Command: `/usr/bin/time -l bin/flare-pipeline run --config pipeline.local.yaml --full`

| Measure | Value | Target |
|---|---|---|
| Exit code | 0 | 0, or 2 with the source named |
| Wall time | 146 s | none |
| CPU time | 129 s user, 46 s system | none |
| Maximum resident set size | 352,026,624 bytes (336 MB) | below 1,073,741,824 bytes: met |
| Peak memory footprint | 326,501,264 bytes | none |
| Shards published | 46 | none |
| Published size on disk | 40 MB | none |

Per source:

| Source | Puts | Warnings | Time |
|---|---|---|---|
| mapping | 9 | 0 | under 1 ms |
| cvelist | 6,193 | 132 | 25.5 s |
| osv:npm | 230,343 | 1 | 20.8 s |
| osv:PyPI | 26,151 | 1 | 4.6 s |
| osv:Go | 9,635 | 0 | 2.5 s |
| osv:Debian | 181,981 | 0 | 27.8 s |
| osv:Alpine | 91,654 | 0 | 13.1 s |
| homebrew | 15,979 | 0 | 7.1 s |
| nodejs | 204 | 0 | 1.1 s |
| sofa | 156 | 0 | 0.4 s |
| kev | 1,766 entries (facts only) | 0 | 0.2 s |
| epss | 398,815 rows (facts only) | 0 | 1.0 s |
| nvd | disabled | 0 | none |
| eol | 157 | 0 | 1.0 s |
| signals | 85,982 | 0 | 13.9 s |
| publish | 46 shards | none | 27 s |

Notes:

- cvelist skipped 1,311 records for platforms other than macOS (for example Chrome on Android and iOS). The 132 warnings are version entries that the converter cannot use, such as "before Blink M11 and M12".
- The OSV warnings are 2 records with an invalid CVSS 4.0 vector (a trailing `/`). The record is kept and the vector is skipped.
- Of the 230,343 npm records, 222,678 are `MAL-` (malicious package) records.

## Incremental run

Command: `/usr/bin/time -l bin/flare-pipeline run --config pipeline.local.yaml`, about 1 minute after the full run.

| Measure | Value |
|---|---|
| Exit code | 0 |
| Wall time | 12.9 s |
| Maximum resident set size | 99,123,200 bytes (95 MB) |
| Manifest seq | 2 |

Changes per shard: `signals` got 32,649 puts. All other shards had no changes, because no upstream source changed in that minute (OSV, CVE List, Homebrew, Node.js, SOFA, KEV and endoflife.date all gave 0 changes). The only new input was the new EPSS day.

## Sizes compared with OSV

| Ecosystem | OSV `all.zip` | Flare snapshot | Ratio |
|---|---|---|---|
| npm | 219,827,590 B | 6,798,238 B | 32 times smaller |
| PyPI | 37,610,176 B | 3,351,707 B | 11 times smaller |
| Go | 12,707,004 B | 1,244,077 B | 10 times smaller |
| Debian (all 14 release shards) | 80,305,664 B | 16,927,119 B | 4.7 times smaller |
| Alpine (all 23 release shards) | 9,043,164 B | 8,395,027 B | 1.1 times smaller |

Other shards: homebrew 982,246 B; flare-macapp 378,915 B; flare-runtime 28,980 B; flare-apple-os 17,696 B; eol 3,026 B; mapping 1,114 B; signals 1,211,331 B. All snapshots together: 39,339,476 B.

Target missed: the spec target is 5 to 10 times smaller. Debian (4.7) and Alpine (1.1) miss it when you add all release shards. The cause is that one OSV distro record covers many releases, and the pipeline writes one copy per release shard. The app downloads only the shards for the releases in the user's images, so the real download is small: the largest Debian shard (debian-14) is 5,409,554 B, 15 times smaller than the Debian zip, and the largest Alpine shard (alpine-v3.24) is 794,319 B, 11 times smaller than the Alpine zip. I recommend that the target is measured per downloaded shard, not per sum of shards.

## Signals churn

- `signals` snapshot: 1,211,331 B (85,982 CVEs).
- `signals` delta after one EPSS day (delta-1-2): 481,459 B, which is 40% of the snapshot. This is more than the 20% limit.
- Cause: of the 32,649 changed signals, 32,330 changed only the `percentile` value, 294 changed both values, and 25 changed only `epss`. No KEV, Apple or severity value changed.
- Simulation with `percentile` rounded to 2 decimals (and `epss` kept at 3): 3,790 signals change, which is 12% of the current delta count and 4.4% of all signals.

Proposal: round `percentile` to 2 decimals. The delta would then be about 5% of the snapshot each day. Without this change, the 50% snapshot rule writes a new 1.2 MB signals snapshot about every 2 days, and every app downloads about 480 KB each day for values that the app does not show at 3 decimals.

## Spot check

All three records are in the expected shard, with the expected action and fixed version:

1. npm GHSA with a fix: `GHSA-35jh-r3h4-6jhm` (lodash command injection, alias CVE-2021-23337) is in shard `npm`. Severity high (CVSS 3.1). `lodash` and `lodash-es`: range introduced 0, fixed 4.17.21, action `bump_dependency` with fixed version 4.17.21. `lodash.template` and `lodash-template` have only `last_affected`, so their action is `remove_or_mitigate`.
2. npm `MAL-` package: `MAL-2026-999` (`react-dropzone-truffle`) is in shard `npm` with kind `malicious`, an explicit version list, and action `remove_package`. Its severity is `unknown` (OSV gives no score for malware). The engine must treat `kind: malicious` as critical.
3. Chrome CVE: `CVE-2025-6554` (V8 type confusion) is in shard `flare-macapp`. Package `chrome`, range introduced 0, fixed 138.0.7204.96, action `update_app` with that version. This matches the Google advisory. Its `signals` entry has the KEV flag (added 2025-07-02), severity high from the CISA ADP, and EPSS 0.141.

The signed manifest at seq 2 verifies with the public key, and the SHA-256 of all 47 listed files match.

## Targets missed and follow-ups

- Size target for Debian and Alpine when summed over all release shards (see "Sizes compared with OSV"). Per downloaded shard the target is met.
- Signals delta is 40% of the snapshot, more than the 20% limit. Proposal: round `percentile` to 2 decimals.
- For the engine plan: `MAL-` records have severity `unknown`, so the engine must give malicious packages the critical level.

## Second full run, after the review fixes

The branch review found data problems (commit hashes from GIT ranges in fix actions, Firefox ESR matched as Firefox, gaps in the non-Mac text filter). After the fixes, one more `run --full` converted all records again.

| Measure | Value |
|---|---|
| Exit code | 0 |
| Wall time | 219 s (the CVE baseline and the OSV zips were downloaded again) |
| Maximum resident set size | 352,387,072 bytes (336 MB): below the 1 GB limit |
| Manifest seq | 3 |

Changes from the fixes:

- cvelist: 1,128 puts and 106 deletes. The new non-Mac rules skip 110 more records (for example "only affected Windows operating systems" and "Docker Desktop for Windows") and keep 30 more (platform lists with only "Unknown" or architecture values now count as no list).
- osv:PyPI: 1,528 puts. These are records that had a commit hash as a fixed version.
- signals: 77,044 puts, because `percentile` is now rounded to 2 decimals. This is a one-time change. The daily churn with 2 decimals is simulated above at 4.4% of all signals; measure it again after the next EPSS day.

## Severity coverage (store at seq 3)

The engine notifies by severity, so a CVE without a severity can hide a real problem. This count uses the store after the second full run. NVD lookups were off (the default).

Of the 85,956 CVEs in `signals`, 39,865 (46%) have severity `unknown`: no CNA score and no CISA ADP score. None of them is in KEV. These 39,865 CVEs are exactly the NVD candidates (`CVEFacts` gives only CVEs that a record uses, or KEV CVEs).

Records with no severity from the record itself or from a signal (malicious records not counted):

| Shard group | Records | Malicious | No severity |
|---|---|---|---|
| npm | 230,395 | 222,727 | 1 |
| debian (all releases) | 181,981 | 0 | 40,300 |
| alpine (all releases) | 91,654 | 0 | 802 |
| pypi | 26,150 | 11,951 | 1,240 |
| homebrew | 15,989 | 0 | 217 |
| go | 9,635 | 20 | 779 |
| flare-macapp | 6,060 | 0 | 2,045 |
| flare-runtime | 278 | 0 | 13 |
| flare-apple-os | 156 | 0 | 41 |

In `flare-macapp`, the gap is in old browser CVEs: Chrome 1,293 of 4,660, Firefox 535 of 829 and Firefox ESR 209 of 269. By CVE year, almost all CVEs from 2016 to 2021 have no score, about half of the 2022 and 2023 CVEs have no score, and only one CVE from 2024 to 2026 has no score (CISA ADP adds scores from 2024). An up-to-date browser does not match these old CVEs, so the gap affects users with old app versions and Debian base images most.

Time to fill the gap with NVD on (`nvd.enabled: true`):

- 200 lookups per run (the default) and one run each hour: about 200 runs, which is 8 to 9 days. Without an API key, NVD allows 5 requests in 30 seconds, so 200 lookups take about 20 minutes of each run.
- With a free API key (50 requests in 30 seconds), `max_lookups_per_run: 2000` takes about 20 minutes per run and fills the gap in about 20 runs.

Defect found and fixed: a CVE with an NVD answer is checked again after 7 days, and the candidates were taken in CVE ID order. With 200 lookups each hour (33,600 in 7 days) and 39,865 candidates, the rechecks of low IDs would take all places after the first week, and the CVEs with the highest IDs would never be checked. Now CVEs that were never checked come first, then the rechecks that waited longest (test `TestNVDNeverCheckedBeforeRecheck`).
