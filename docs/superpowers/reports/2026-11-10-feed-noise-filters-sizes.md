# Feed noise filters: measured sizes (2026-11-10)

Plan: `docs/superpowers/plans/2026-11-10-feed-noise-filters.md`. Rulings R519 to R530 in `docs/superpowers/rulings.md`.

## How it was measured

- Tool: `TestMeasureConvertedShards` in `internal/osvjson` (`FLARE_MEASURE=1`; with `FLARE_MEASURE_OSV` it reads the whole OSV cache, read-only). It converts upstream OSV records and writes nothing.
- "Sample" is `testdata/golden/pipeline/sample/` (184 records). "Cache" is the pipeline's OSV cache of 2026-11-09 (541,864 records, the sum of the Task 1 cache counts: 183,590 + 91,793 + 230,549 + 26,201 + 9,731).
- Sizes are zstd bytes of one shard snapshot, as the feed ships it. Each task is measured after the one before it. The numbers are from the "Measured:" lines of the commits of Tasks 1, 3, 8, 10 and 11.

## Task 1: the baseline (`90611a5`)

| Shard | Sample records | Sample zstd | Cache records | Cache zstd |
|---|---|---|---|---|
| debian-12 | 39 | 7,357 | 54,738 | 5,255,263 |
| debian-13 | 20 | 5,229 | 57,138 | 5,184,953 |
| alpine-v3.24 | 12 | 2,219 | 8,821 | 792,088 |
| npm | 43 | 3,469 | 230,549 | 6,810,187 |
| pypi | 23 | 4,547 | 26,201 | 3,328,202 |
| go | 11 | 1,828 | 9,731 | 1,363,256 |

Measured (from the Before row of `46a3402`): debian (all releases) cache 183,590 records, 16,859,984 B; alpine (all releases) cache 91,793 records, 8,309,729 B.

## Task 3: the filters (`46a3402`, `1569972`)

| Step | Debian cache records | Debian cache zstd | Alpine cache records | Alpine cache zstd |
|---|---|---|---|---|
| Before | 183,590 | 16,859,984 | 91,793 | 8,309,729 |
| Kernels, firmware, Alpine kernels | 128,601 | 11,681,873 | 91,713 | 8,302,252 |
| Debian `unimportant` | 117,806 | 10,680,126 | 91,713 | 8,302,252 |
| Alpine `0-r0` (23 entries) | 117,806 | 10,680,126 | 91,693 | 8,299,738 |

Measured: debian-12 54,738 to 35,195 records and 5,255,263 to 3,349,728 B; debian-13 57,138 to 35,114 records and 5,184,953 to 3,193,625 B; debian-14 58,586 to 34,716 records and 5,396,436 to 3,192,268 B. In total Debian 16.86 MB to 10.68 MB (37 % less) and Alpine 8.31 MB to 8.30 MB (10 KB less). Sample: Debian 120 to 94 records and 27,630 to 22,292 B; Alpine 66 to 33 records and 16,667 to 11,232 B.

What the numbers do not show: the sample is picked by shape, so its percentages are larger than the cache's. The Alpine kernels and `0-r0` filters save little in bytes; they remove false findings.

## Task 8: the split signal shards (`4a2198b`)

Measured: CVE homes over the OSV cache (58,953 CVEs; OSV records only, so the distro counts are an upper bound): general 18,151, Debian 31,168, Alpine 1,464, Debian and Alpine 8,170. Over the sample: general 26, Debian 61, Alpine 13.

| Golden feed shard | Before the split (zstd) | Split (zstd) |
|---|---|---|
| epss | 180 | 167 (`epss`) and 92 (`epss-alpine`) |
| severity | 183 | 177 (`severity`) and 102 (`severity-alpine`) |

What the numbers do not show: the real `epss` and `severity` shards were not measured, because the signals source needs the CVE facts of a full run, which is the owner's live run. The gain is that a Mac with no Debian image never downloads the large `-debian` pair. The task before it (`e926832`, a CVE that only KEV names gets no `epss` or `severity` row) is not measurable offline; it is bounded by about 1,500 rows in each shard.

## Task 10: the version trim (`642a899`)

| Shard | Versions before | Versions after | Zstd before | Zstd after |
|---|---|---|---|---|
| sample debian-12 | 1,208 | 0 | 6,502 | 4,364 |
| sample debian-13 | 1,134 | 0 | 4,202 | 2,279 |
| sample pypi | 345 | 9 | 4,547 | 3,728 |
| sample npm | 58 | 47 | 3,469 | 3,419 |
| cache debian-12 | 2,343,288 | 0 | 3,349,728 | 3,007,335 |
| cache debian-13 | 948,752 | 0 | 3,193,625 | 3,028,147 |
| cache pypi | 1,411,582 | 16,617 | 3,328,202 | 2,304,774 |
| cache npm | 53,872 | 27,071 | 6,810,187 | 6,705,825 |

Measured: cache debian-12 versions 2,343,288 to 0 and 3,349,728 to 3,007,335 B; cache pypi versions 1,411,582 to 16,617 and 3,328,202 to 2,304,774 B (31 % less).

What the numbers do not show: Homebrew records are left as they are (`704ea64`), and Ubuntu and the other ecosystems keep their versions where the compare cannot prove a range. The Go and crates.io shards were not measured after this step.

## Task 11: the compact malicious form (`a65f5dd`)

| Shard | Sample zstd before | Sample zstd after | Cache zstd before | Cache zstd after |
|---|---|---|---|---|
| npm | 3,419 | 3,129 | 6,705,825 | 5,331,650 |
| pypi | 3,728 | 3,721 | 2,304,774 | 2,206,959 |

Measured: npm cache 6,705,825 to 5,331,650 B (20 % less); pypi cache 2,304,774 to 2,206,959 B.

What the numbers do not show: only OSV records are measured. The other sources (CVE List, Homebrew, Node.js, SOFA, KEV, EPSS, NVD, endoflife.date) are not changed by the filters or the trim, and a record of another source with a zero `action` or `severity` gets a new hash once (R529). The first publish after the plan is a full OSV conversion with a large delta (about 222,000 npm records) and a new npm snapshot, so the first download of each Mac is larger, not smaller; the saving shows from the second publish. The owner's real before and after is step 1 and step 5 of `docs/QA.md` section 4n.

## All OSV steps, cache

| Shard | Before | After all steps |
|---|---|---|
| debian-12 | 5,255,263 | 3,007,335 (filters and trim) |
| debian-13 | 5,184,953 | 3,028,147 (filters and trim) |
| npm | 6,810,187 | 5,331,650 |
| pypi | 3,328,202 | 2,206,959 |

Each "after" is the value of the last step that measured the shard.
