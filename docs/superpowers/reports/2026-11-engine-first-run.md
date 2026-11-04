# Engine first live run (Task 23, 2026-11-04)

This report gives the numbers of the live QA of the engine on the owner's Mac (`docs/QA.md`). It uses counts, not the names of the owner's repos or apps. Layer 3 names stay on the Mac.

State: steps 1 to 5 and part of step 7 are done. Step 6 (owner checkpoint), step 8 (agent check) and the container part of step 7 wait for the owner.

## Setup

- Mac: Apple silicon, macOS 26.6.2 (Darwin 25.6.0).
- Builds: commits `b03cddb`, `2b23f01` and `8cdfbd9` on `main`.
- Go 1.26.3 for the build. The `go` on PATH for the scans is Go 1.25.0 (`/usr/local/go`).
- Reference tools: npm 11.19.1, osv-scanner 2.7.0 (installed for the QA), govulncheck v1.9.0 (installed for the QA), `brew vulns`, Docker Scout 1.24.0.
- Docker 29.7.2 with the containerd image store.
- Code folders: two folders with about 80 lock files. One of them holds the Flare repo itself, with its test fixtures that are vulnerable on purpose.

## Feed

| Run | Result | Time | Peak memory |
|---|---|---|---|
| Incremental (`run`) | seq 4, 46 shards, no failed source | 59 s | 108 MB |
| Full (`run --full`) | seq 5, 1,011 Go records parsed again | 66 s | 349 MB |

The full run was necessary. The Go imports and symbols came into the feed with commit 6dc1e1a, and an incremental run does not parse the old Go records again. Without them, the Go call check checked no module. `docs/QA.md` section 2.3 now says this.

## Step 1: build

`go vet ./...`, `go test -race ./...`, the docs gate and the three builds passed, before and after each fix below.

## Step 3: scans

| Measure | Value | Target |
|---|---|---|
| First scan, first build (all inputs read) | 13.3 s, 200 MB | none |
| Second scan, no changes | 1.3 s, 153 to 158 MB | below 10 s: met |
| Scan that runs the Go call check on 6 modules | 10.7 s | none |
| Peak memory of the engine process | 99 to 200 MB | below 300 MB: met |
| Peak memory of the Go call child (govulncheck analysis) | 724 MB | below 300 MB: **not met** |
| Data folder after the first scan | 320 MB | below 500 MB: met |
| Data folder after one Debian 12 image | 496 MB | below 500 MB: met, with no margin |

`GOMEMLIMIT=256MiB` is a soft target. It does not stop a child whose live heap is larger. `/usr/bin/time -l` gives 823 MB for the scan, because it counts the largest child.

The Debian 12 shard holds 102 MB of records. It came in with one test image and stays after the image is removed. One more distro would take the folder above 500 MB.

Findings of the final build (whole Mac, both code folders):

| Tier | Count |
|---|---|
| notify | 115 (all certain) |
| top | 716 (31 certain, 685 not sure) |
| list | 2,526 |
| hidden | 856 |

- Notifications: 85. Of these, 61 are for one browser app: one app update, one notification per vulnerability (ruling R28).
- Not checked: 740. Reasons: `ecosystem_not_in_feed` 587, `not_in_mapping` 75, `unparsed` 44, `not_from_registry` 14, `eol_product_unknown` 14, `go_call_check_failed` 3, `format_not_supported` 2, `no_tag` 1.
- Stale shards: none. Missing shards: none.
- Errors: 1. It is the malformed lock file of a test fixture, which is broken on purpose.
- The Go call check failed for 2 of the owner's modules: one needs modules that are not in the module cache (`GOPROXY=off`), and one needs Go 1.25.5 while the local Go is 1.25.0 (`GOTOOLCHAIN=local`). Both follow the design. Their findings keep their tier.

The first scan, before the fixes, had 148 `notify` findings. 67 of them were Go findings that stayed at `notify` only because the call check had no import paths.

## Step 4: layer 2 (public projects and images)

| Run | Differences | Result |
|---|---|---|
| First run | 643 (255 Flare only, certain) | fail |
| After the fixes | 184 (0 Flare only, certain) | pass |
| After the builder reviews | 0 | pass |

- Errors among reviewed differences: E1 0, E2 0, E3 0, E4 0. No `flare_wrong` verdict.
- Builder reviews: 67, in `harness/layer2/reviews.json`. One is `tool_wrong` (npm audit names the fix of a different package). The others are `accepted`: severity source (Flare takes CISA ADP or CNA first, decision log 5), fix versions that the merged records explain, and the stdlib under ruling R50.
- Missed findings: govulncheck 60. All are stdlib at the local Go 1.25.0, while Flare matches the go line (ruling R50).
- Not sure rate: 17.5%.
- Docker Scout was skipped on both images: it needs `docker login`.
- The harness pulled the two pinned images and removed them after the run, four times. The removal worked against a real Docker.
- Run time: 54 s.

The closest case to a false alarm: 8 critical findings of one Go dependency, where the CISA ADP score (no privileges needed) is critical and the GHSA score (low privileges) is medium. They notify by the rule "severity from signals first". The Go records have no import paths, so the call check cannot lower them.

## Step 5: layer 3 (the owner's Mac and code)

| Run | Differences | Flare only, certain |
|---|---|---|
| First run | 2,545 | 1,356 |
| After the fixes | 3,902 | 959 |
| After the builder reviews | 959 | 959 |

The count went up after `--no-ignore` (ruling R55), because osv-scanner then also reads lock files that Flare does not read. Each of those has a review.

- Builder reviews: 1,326, all `accepted`, stored as marks in the engine database on this Mac.
- Errors among reviewed differences: E1 0, E2 0, E3 0, E4 0.
- Not sure rate: 34.2%.
- Run time: 136 s. Peak memory of the harness run: 3.1 GB, from the reference tools, not from the engine.

Missed findings per tool, with the reason:

| Tool | Count | Reason |
|---|---|---|
| osv-scanner | 1,721 | Cargo is not in the feed. Flare lists each Cargo.lock as not checked. |
| osv-scanner | 298 | bun.lock files. Flare does not read the format yet and now lists them as not checked (ruling R54). |
| osv-scanner | 254 | requirements files with ranges, or transitive packages. osv-scanner resolves them online; Flare sends no inventory and lists range lines as `unparsed`. |
| osv-scanner | 7 | Maven files inside a dependency folder. |
| govulncheck | 180 | stdlib at the local Go (ruling R50). |
| brew vulns | 23 | Feed gap: the Homebrew advisory repository has no record for these formulas. |

What waits for the owner (Flare only, certain, 959 in 16 components):

| Kind | Components | Findings | Builder's view |
|---|---|---|---|
| Mac apps | 3 | 590 | Real. One browser is at a version below the fixed version of 61 critical flaws, and it does not run, so it did not update itself. |
| Installed Go toolchains | 1 (10 versions) | 328 | Real. No reference tool checks installed toolchains. |
| Homebrew formula | 1 | 22 | Homebrew advisory records for packages that the formula bundles, with no fix. |
| npm packages of one project | 11 | 19 | Real. That lock file has no `resolved` URLs, and osv-scanner skips such entries (checked against the osv.dev API). Flare checks them (ruling R43). |

## Step 7: Docker

- The scan read one public multi-platform image (pulled for the test, then removed) by its image ID in the containerd image store. It found 146 Debian 12 package findings, none at `notify`, because no container ran.
- Time 7.5 s, peak memory 81 MB, for an image of 315 MB.
- Not tested: the image ID of a running container (exposure), peak memory for a large image, and the time budget. A container must run for the first one, and the owner starts it.

## Errors found and fixed

| Problem | Effect | Fix |
|---|---|---|
| Go records without import paths in the feed | the Go call check checked no module, so critical Go findings stayed at `notify` | `run --full` once; QA plan step |
| The stdlib of a go.mod was `certain` at the go line | the largest source of `notify` findings; no reference tool agreed | ruling R50 |
| Chrome `KSChannelID` `universal` read as an unknown channel | every Chrome match was `not_sure`, so real critical findings were hidden | ruling R51 |
| Node.js fixes used a line of two numbers | "upgrade to a supported major" for a fix in the same major | ruling R52 |
| bun.lock files skipped without a word | 298 findings with no trace | ruling R54 |
| Harness joins: image digest, go.sum, PyPI normal form, npm audit ranges, .gitignore | about 1,900 false differences | rulings R53 and R55 |
| QA plan: `~` after a comma is not expanded | `folders set` failed | `$HOME` in the example |

## "Please verify" items (QA plan section 4)

1. The Command Line Tools Python 3.9 has a `certain` end-of-life finding in the list, "Update python to 3.15.2". The owner cannot do that action. Still open for the owner.
2. Homebrew node and python get "update" titles. The node title was wrong (ruling R52) and is fixed.
3. End-of-life advice for base images says, for example, "Rebuild on node:26-alpine". For the owner to judge.
4. Real Chrome `KSChannelID`: `universal` on a stable Chrome. Fixed (ruling R51).
8. Safari is read by the macOS scan (one finding in the list).
9. All 14 `not_from_registry` entries are in test fixtures. No public package is there.

Items 5, 6, 7, 10 and 11 were not seen in this run.

## Correction

The first version of this report (commit 69d38b6) said "three times" for the image removal and "4 versions" for the Go toolchains. The right numbers are four and ten.

## Decisions for the owner

1. The memory of the Go call child (724 MB against a target of 300 MB).
2. The data folder: distro shards stay after their image is gone (496 MB with one Debian image).
3. One notification per vulnerability gives 61 notifications for one app update. A group per app update, like the macOS group (ruling R31), would give one.
4. The cost of ruling R50: high stdlib findings of a go.mod go to `top` with "not sure", and medium ones are hidden.
5. A browser that the owner uses is not in the mapping. It ships its Chromium version in its framework (Chromium 154 on this Mac), so it can be mapped to the Chrome records as "not sure".
6. Homebrew coverage: `brew vulns` finds 23 issues that the Homebrew advisory repository does not have.
7. bun.lock support (OSV-Scalibr has an extractor; the private registry rule must be added for it).
8. `docker login` for Docker Scout, and a container with a published port for the exposure check.
9. The Go call check uses the first `go` on PATH (Go 1.25.0 here), while Homebrew Go 1.27.1 is also installed. The newest Go found would let a module that needs a newer Go pass the check.
