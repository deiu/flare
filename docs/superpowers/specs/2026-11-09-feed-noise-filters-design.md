# Feed noise filters and smaller shards: design

Date: 2026-11-09. Status: approved by the owner on 2026-11-10 ("approved").

Marks: **(owner)** the owner decided it; **(my call)** the author chose it, and the owner can change it; **(builder)** left to the builder.

## 1. Why

A dry run of Flare in Claude Desktop (2026-11-09) showed hundreds of findings that nobody can act on: every Debian kernel CVE on the kernel headers of `golang` images, and old disputed glibc CVEs that Debian rates `unimportant`. The owner: "we need to filter out all the noise that users can't act on" and "There's no point adding more data that is useless and can't be acted on" **(owner)**. The owner wants the filtering in the pipeline, to cut disk space and download size **(owner)**.

A research pass over the pipeline data of seq 2 (2026-11-09, the cache and `pipeline.db`) measured what can go. Today every Mac downloads about 2.75 MB of shared shards (`epss` 691 KB, `severity` 520 KB), plus the shards of the ecosystems it uses (npm 6.7 MB, PyPI 3.5 MB, about 5.4 MB per Debian release).

The engine already skips the kernel headers of an image and lists them as not checked (commit 5176e93, R517). That stays.

## 2. Goals, non-goals, anti-goals

Goals **(owner: "Do A and B together")**:

- A. Filters with evidence: the pipeline leaves out data that can never apply on a Mac or that the source rates as not mattering (section 4).
- B. Smaller shards with no loss: the same findings with fewer bytes (section 5).
- Every change is measured: the plan records the size of each affected shard before and after, from a test feed or a stored database.

Non-goals:

- No filter that needs data the pipeline does not have. Fixes older than a release (Debian 12 could shrink from 3 MB to 1.35 MB) need each release's original package versions; not now **(owner, by choosing A and B)**.
- No change to how a finding is matched, its tier or its key, except the findings that the filters remove on purpose.

Anti-goals:

- A real flaw hidden by a guess (`docs/conventions/hide-only-on-evidence.md`). A real flaw with no fix stays.
- A Mac that matches less than before on the data that stays. Section 5 changes bytes, never results.

## 3. Constraints

- `docs/conventions/hide-only-on-evidence.md` (owner, 2026-11-09): data that can never apply, or that the source rates as not mattering, the pipeline leaves out, and `NOTICE.md` names each filter.
- The R68 drop check: the first publish after the filters loses more than 10% of the Debian shards, and the publish check refuses it before it writes anything (so `upload --accept-drops` does not help). The first filtered publish is made by the Docker service, before the CI handover, with one run that accepts the drops: `docker compose exec pipeline flare-pipeline run --accept-drops` **(my call; the owner runs it)**. If the handover happens first, the plan adds a plain `accept_drops` input (by hand only) to `.github/workflows/feed.yml`, which changes the approved CI design in that one point.
- The apps-shard work (plan `docs/superpowers/plans/2026-11-09-apps-shard.md`) runs first; this work starts after its final review, because both change `internal/feed`, `internal/feedsync` and the engine.
- An older engine reads the new feed. Section 6 says what it loses.

## 4. A. The filters (pipeline)

All in the OSV conversion of the pipeline (`internal/osvjson`, `internal/source/osv`), on source evidence:

1. **Kernels.** Leave out the affected entries of Debian (and Ubuntu, when it is configured) whose package is the source `linux` or a versioned kernel source such as `linux-6.12` (pattern `^linux(-[0-9]+\.[0-9]+)?$`, exact, so `linux-ftpd`, `linux-atm`, `linuxptp` and `linux-pam` stay). Evidence: a container runs on the host's kernel, and a Mac never runs a Debian kernel. Measured: 54,569 of 199,904 Debian entries; the backport `linux-6.12` adds 2,889 in Debian 12.
2. **Code a container cannot run.** Leave out the affected entries of the Debian sources `intel-microcode`, `amd64-microcode`, `firmware-nonfree`, `shim`, `zfs-linux` and `nvidia-open-gpu-kernel-modules`. Keep `qemu`, `xen`, `grub2`, `edk2` and the user-space NVIDIA drivers, which have parts that run in containers **(my call, from the research)**.
3. **Debian `unimportant`.** Leave out each Debian affected entry whose `ecosystem_specific.urgency` is `unimportant` (12,193 entries). Keep `end-of-life` and `not yet assigned` (real flaws).
4. **Alpine `fixed: 0-r0`.** Leave out each Alpine affected entry whose only fix event is `0-r0`: Alpine uses it to mean "never affected in this branch" (23 entries; 10 of them give doubtful findings today).
4b. **Alpine kernels.** Leave out the Alpine affected entries of the kernel packages `linux-lts`, `linux-grsec`, `linux-virt` and `linux-edge` (exact names; `linux-pam` and `linux-headers` stay), for the same reason as filter 1 **(my call)**.
5. **Signals follow.** The CVE facts of CVEs that no remaining record references are not published in `epss` and `severity` (the 13,452 kernel-only CVEs remove about 170 KB from every Mac), and NVD lookups skip them. This already follows from `CVEFacts` and the aliases of the remaining records (checked by the builder review); the one gap is a kernel CVE that is in KEV, which keeps its `kev` row (the changelog and R384 use it) but gets no `epss` or `severity` row when no remaining record names it **(my call)**.

- A record whose affected entries are all filtered leaves the shard.
- The OSV conversion gets a converter version, as `cvelist` has (R427): a change of the filters or of the conversion converts every stored OSV record again at the next run.
- `NOTICE.md` gets a section "Data that the feed leaves out" with the filters in plain words, under a `##` heading with no `### ` headings inside (a test ties each `### ` heading to a data source of the app).
- A record of Debian `urgency` exists only on the `DEBIAN-CVE-*` and `CVE-*` records; no DSA, DLA or DTSA record brings an `unimportant` package back (checked in the cache).

## 5. B. Smaller shards with no loss

1. **Signals split by source** **(my call: the names)**. The `epss` and `severity` shards hold only the CVEs that a non-distro record references (apps, runtimes, Homebrew, npm, PyPI, Go and the Flare shards). New shards `epss-debian`, `severity-debian`, `epss-alpine` and `severity-alpine` hold the CVEs that only Debian or only Alpine records reference. A CVE referenced by both a distro and a non-distro record stays in the general shards. An engine downloads `epss-debian` and `severity-debian` when it needs any `debian-N` shard, and the same for Alpine. A Mac with no such image downloads about 700 KB less. `kev` stays one shard (small, and the changelog and the R384 guard use it).
2. **Version lists covered by ranges.** In an affected entry with both `ranges` and `versions`, leave out each listed version that `internal/version` proves is inside a kept range of the same entry; keep any version that it cannot compare or that is outside every range (`match.Affects` reads the list by exact string first). Measured with a stand-in compare: up to 0.45 MB per Debian release and 1.2 MB for PyPI; the plan measures it again in Go.
3. **Malicious npm records.** The 222,878 npm records of kind `malicious` have a fixed summary, first reference and action. The feed carries them in a compact form (a flag and the fields that differ), and the engine builds the fixed parts. Measured: npm 6.68 MB to 5.33 MB **(builder: the compact form, with a golden test that the engine's finding of a compact record equals the finding of the full record)**.

- B2 uses the matcher's own range check (`internal/match`, with inverted pairs and `last_affected`), never a looser compare, so a certain match can never turn into a doubt.

Proof for B: a test runs the engine's match over the golden data and a sample of real records in both forms and gets the same findings, keys and actions.

## 4c. The engine lists what the filters hide

The source package `linux` also builds programs that run in a container (`linux-perf`, `bpftool`, `usbip`, `linux-cpupower`, `hyperv-daemons`, `rtla`), and some kernel CVEs are real flaws in them. With the kernel records left out of the feed, these programs can never get a finding. So the engine lists them **(owner, 2026-11-10, "go with recommendations for the kernel tools")**:

- One list of the filtered source names (filters 1, 2 and 4b) lives in `internal/feed`, and both the pipeline and the engine use it.
- When an image holds a binary package whose source is on that list, and the engine does not already skip it as kernel headers (R517), the engine lists the image once under "not checked" with a new reason (for example `source_left_out`, "Flare leaves out the vulnerability data of this package"), with the package names, as R517 does for headers.
- **This changes a rule that the owner approved: ruling R517 kept a real kernel package (`linux-image-*`) of an image matched; now it is listed as not checked instead,** because a container never runs it and its records are no longer in the feed.
- The engine's cache version goes up, so every image is read again once.

## 5b. Things that leave because of a filter

A thing whose findings all go away because the feed left them out is not fixed. The signed manifest gets a `filters` value (a short version string of the filter set) **(my call)**; the engine stores it, and on the first scan after it changes it records no done rows, as it does for a change of its own rules (R471). Ubuntu is not in the owner's configs; its kernel sources (`linux-aws`, `linux-hwe-*` and others) are not filtered until Ubuntu is configured **(my call)**.

## 6. Older engines

An engine built before this change reads the new feed:

- A: it simply sees fewer records. Nothing breaks.
- B1: it reads only `epss` and `severity`, so a distro-only CVE has no EPSS and no NVD severity; the finding falls back to the record's own severity. B2: no change for it. B3: a compact malicious record would give it an empty title and no link **(my call: accept, because only the owner's Macs run Flare today and they are rebuilt; the plan's docs task tells the owner to rebuild the app before the first publish with B)**.

## 7. Rollout

1. The code lands with the filters and the split; tests and the measurements are in the plan.
2. The owner rebuilds and installs the app (the engine must know the new shards) and rebuilds the Docker service (`make docker-rebuild`).
3. The first run converts every OSV record again and publishes smaller shards; the drop check refuses it; the owner runs one upload with `--accept-drops`.
4. `docs/QA.md` gets the owner's checks: the kernel and `unimportant` findings are gone, an image still shows its real glibc and openssl findings, the sizes of the shards, and an npm malicious finding still has its title and link.

## 8. Left to the builder

- The record shape of the compact malicious form and of the split signal shards in `internal/feed`.
- Where in the conversion each filter sits, and the converter version mechanism.
- The measurement tooling (a Go test or a small command over a test database).
