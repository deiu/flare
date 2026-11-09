# Feed pipeline in GitHub Actions: design

Date: 2026-11-09. Status: approved by the owner on 2026-11-09 ("looks good").

Marks: **(owner)** the owner decided it; **(my call)** the author chose it, and the owner can change it; **(builder)** left to the builder.

## 1. Why

Since 2026-11-09 the public feed (`https://feed.flarescan.dev/`, R2 bucket `flare-feed`) comes from the Docker feed service on the second Mac (`docs/DECISIONS.md`, section 3). Two things are wrong with that **(owner)**:

- **Two writers.** The owner works on two Macs. If both run the uploading service with the same key, the second one can upload over the public feed. The upload stops a second writer only when its seq is lower than the bucket's, or equal with other bytes (`internal/upload/upload.go`, step 2). A store at a higher seq uploads, and the apps accept it.
- **A Mac must stay on.** The feed is only fresh while a Mac is on and runs Docker.

GitHub Actions becomes the only writer of the public feed. Both Macs only build and run the app.

## 2. Goals, non-goals, anti-goals

Goals:

- A scheduled GitHub Actions workflow in the private repo `deiu/flare` runs the pipeline **2 times a day** **(owner)** and uploads the feed to `flare-feed`, as the Docker service does now.
- Only one run goes at a time, also when a run is started by hand.
- The feed continues at the next seq after the handover from Docker. No new key, no `sync --reset`, no change for the apps.
- A failed run reaches the owner as the normal GitHub email for a failed workflow **(owner)**.
- The Docker service stays in the repo as a fallback that the owner can switch back to **(owner)**.

Non-goals:

- No test CI for pushes or pull requests. The workflow runs tests only as the gate of its own publish (section 5.1); "There is no CI; you are the gate" in `AGENTS.md` stays true for every other change.
- No change to the feed format, the upload code or the engine.
- No move of the app build or notarization to CI.

Anti-goals (a failure even if it works):

- A second writer: the Docker service and the workflow both uploading, or two workflow runs at once.
- The signing key, the R2 keys or the NVD key in the repo, in a log, in the state bucket or in an artifact.
- State in the public bucket. The custom domain serves every object of `flare-feed`, so `pipeline.db` there would be public.
- A silent reset: a run that starts a new store by itself and hides that the old state was lost.

## 3. Constraints

- The repo is private, on GitHub Free as far as the author knows: 2,000 Actions minutes a month. 2 runs a day must stay far below that.
- The state of a run is large: `pipeline.db` is about 1.1 GB, the cache about 125 MB, the feed folder about 40 MB (2026-11-09, Docker volume). A runner starts empty each time.
- `pipeline.db` and the feed folder must stay together. A `pipeline.db` without its feed folder makes the next publish refuse with "this run would be seq N" (`deploy/README.md`).
- The pipeline runs on Linux already (the Docker image), so the run itself needs no Go change, with one small exception: the `cvelist` source asks `api.github.com` with no token, and GitHub runners share IP addresses for the limit of 60 requests an hour without a token. The source should send the `GITHUB_TOKEN` of the job when it is set **(my call)**; the token goes only to `api.github.com`.
- The owner accepts the signing key in GitHub Secrets, knowing that any workflow change in the repo could use it to sign a feed **(owner, 2026-11-09, "ok")**. This changes the earlier rule that the key stays on the owner's Mac.
- Agents never run Wrangler and never send requests to the owner's buckets or domain (`AGENTS.md`, landmines); the owner does the Cloudflare steps and the first handover steps.

## 4. What the owner decided

- CI replaces the Mac as the writer, for both reasons of section 1 **(owner)**.
- 2 runs a day for now **(owner)**.
- The signing key, the R2 token and the NVD key go into GitHub Secrets **(owner)**.
- A failed run is reported by GitHub's email **(owner)**.
- Docker stays as a fallback **(owner)**.
- Docker closes the NVD gap before the handover, and CI then does 1,500 NVD lookups a run **(owner)**, section 5.9.
- The job runs the pipeline tests before it builds and signs **(owner)**, section 5.1.

## 5. The design

### 5.1 The workflow

- One workflow file under `.github/workflows/`, with two triggers: a `schedule` of 2 runs a day, and `workflow_dispatch` so the owner can start a run by hand.
- Times: 05:17 and 17:17 UTC **(my call)**. Off the full hour, because GitHub delays more runs at the full hour. 12 hours apart, so the signed `expires` (48 hours, `manifest_valid_for`) survives three missed runs.
- `concurrency: { group: flare-feed, cancel-in-progress: false }`: a second run waits, it never stops a run that goes.
- Timeouts **(my call)**: the pipeline's `--timeout` is 60 minutes for a scheduled run and 120 minutes for a `new_store` run, and the job timeout is 30 minutes more than that, so a run that hits its own deadline stops with exit 1 and the state is still saved before GitHub cancels the job.
- Runner: `ubuntu-latest`. How the pipeline gets built (Go from `go.mod`, or the Docker image) is **(builder)**; the binary is built from the commit of the run, which for a scheduled run is the head of `main`.
- Tests first **(owner, 2026-11-09, "run the tests first")**: before the run, the job runs `go vet` and `go test` on the packages that the pipeline binary is built from (the builder lists them; at least `cmd/flare-pipeline` and the `internal` packages it imports). A failure ends the job before the state is downloaded and before anything is signed, so the owner gets the failure email and the public feed stays as it was. No live test (`FLARE_LIVE`) runs in CI.
- Config: a file in the repo, `deploy/ci/pipeline.yaml` **(my call)**. It must publish the same shards as the Docker service of the second Mac, or the R68 drop check refuses the upload. That config is `deploy/docker/pipeline.yaml` of 2026-11-09 with exactly four changes: `osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]`, `legacy_signals: false`, and the upload block (`enabled: true`, `account_id: "927519f42875083d0eb4d3c8cbe4a1e1"`, `bucket: flare-feed`, `public_url: https://feed.flarescan.dev/`); every other key keeps its default. The CI config keeps those values and changes only the paths (to the runner) and the NVD lookups (section 5.9). The account ID is not a secret. The paths of the key file and of the credentials file point to files that the job writes from the secrets, with mode 600, in a temporary folder that is removed at the end.

### 5.2 Secrets

GitHub Secrets of the repo **(my call; a GitHub Environment with a branch rule for `main` is better when the plan of the account allows it, (builder) to check)**:

- `FLARE_SIGNING_KEY`: the content of `feed.key`.
- `FLARE_R2_CREDENTIALS`: the content of `r2.credentials` (the token of `flare-feed`).
- `FLARE_STATE_CREDENTIALS`: an access key ID and secret for the state bucket only (section 5.3).
- `FLARE_NVD_API_KEY`: the NVD key, read by the pipeline from the environment as now.

No step prints a secret; `set -x` stays off in steps that touch them.

### 5.3 State between runs

- A second, private R2 bucket, `flare-state` **(my call)**, with no custom domain and the `r2.dev` address off. Its own R2 token, "Object Read & Write" on `flare-state` only, so the token of the public bucket cannot read the state and the token of the state cannot write the feed.
- The state is three parts: `pipeline.db`, the feed folder and the cache. They go up and down together as one unit **(my call)**, so `pipeline.db` and its feed folder can never come from two different runs.
- At the start of a run, the job downloads the state. At the end, it uploads the new state, **also after a failed run**, as long as the run did not stop before it opened the store (the store records every run, also a failed one). The run's exit code decides the job's result only after the state is saved.
- A new state replaces the old one only when its upload is complete (for example: upload under a new name, then write a small pointer object last) **(builder: the mechanism)**. A half-written state must never be read as the current one.
- Keep the last 3 states **(my call)**; delete older ones. Storage is about 1.3 GB each, a few cents a month.
- How to move the data (AWS CLI, which GitHub's runner has, `rclone`, or Go code) and whether to compress it (zstd) is **(builder)**. The upload client of `internal/upload` is not enough as it is: its `Get` reads at most 8 MiB, and `pipeline.db` needs a multipart upload.

### 5.4 When the state is missing or behind

- **No state at all** (an empty `flare-state`): the run fails with a clear message and uploads nothing **(my call)**. A first run on purpose is a `workflow_dispatch` with an input such as `new_store: true`; then the pipeline starts a new store after the bucket's seq (`StartAfter`, R392) and makes a full run.
- A new store has none of the NVD severities of the old store, so its `severity` shard can lose more than 10% against the bucket, and the R68 check refuses the upload (exit 4). So a `new_store` run passes `--accept-drops` **(my call)**: the owner starts it by hand and knows that it is a reset. A scheduled run never passes `--accept-drops`.
- **State behind the bucket** (the upload says "the bucket holds a newer feed than this Mac", for example after a state upload failed): the run fails and the owner gets the email. The fix is the same `new_store` run. No run resets by itself (anti-goal "a silent reset").

### 5.5 Exit codes

- 0: success.
- 2 (a source failed, the feed was published and uploaded), 4 (refused drop), 5 (upload failed), 1 (fatal): the job fails after the state is saved, so the owner gets the email **(my call: also for 2, so a source that stays broken is seen; at 2 runs a day that is at most 2 emails a day)**.
- 3 (lock) cannot happen in CI; treat it as a failure.
- The job summary (`$GITHUB_STEP_SUMMARY`) gets the run summary lines of the pipeline: one line per source, `manifest seq=`, `upload files=`, and the total line **(my call)**.

### 5.6 The handover from Docker

The owner does these steps; an agent writes them down and prepares the commands.

1. The owner makes `flare-state` and its token (Wrangler and the dashboard, as in `docs/QA.md` section 4f part B), and adds the four secrets to the repo.
2. The workflow is merged with the schedule off (only `workflow_dispatch`), so nothing runs by itself yet.
3. When the NVD gap is closed (section 5.9), the owner stops the Docker service after a run has ended (`make docker-stop`).
4. The owner copies the state of the Docker volume (`pipeline.db` with its `-wal` and `-shm` files, the feed folder and the cache) into `flare-state`, in the layout that section 5.3 sets. The tool for that (a script next to `flare-import`, for example `flare-export`, run in a one-off container) is **(builder)**.
5. The owner starts one run by hand. It must publish the next seq and upload it, and `flare-pipeline upload --check` (in the job, or by hand) must pass.
6. Then the schedule goes on (one small commit), and the owner leaves the Docker service stopped. The docs say that Docker is the fallback, not the writer.

### 5.7 The fallback to Docker

To switch back **(my call: the simple way)**: the owner turns the workflow off (Actions tab, "Disable workflow"), waits until no run goes, then starts Docker with an empty volume, `make docker-start NEW_FEED=1`, with the upload on. Its first run starts a new store after the bucket's seq (`StartAfter`) and makes a full run. That run is refused at the upload by the drop check (a new store, as in section 5.4), so the owner then runs `docker compose exec pipeline flare-pipeline upload --accept-drops` once; the docs say so. No copy of the state back to the Mac is needed. To go to CI again later, the same handover (section 5.6) runs again.

### 5.8 Docs

- `AGENTS.md`: the workflow in the repo map, and a landmine: the workflow publishes the real feed; agents never start it, never change its schedule, and never change the workflow file without the owner's go, because the file can use the signing key.
- `deploy/README.md` or a new `deploy/ci/README.md` **(builder)**: the secrets, the state bucket, the handover, the fallback and what to do after a failure email.
- `docs/DECISIONS.md`: the owner's decisions of section 4, and the line that the Docker service of the second Mac is the fallback.
- `docs/QA.md`: the owner's checks of the handover (section 5.6, steps 3 to 6), a failed run (bad bucket name) that sends the email and keeps the state, and the fallback once.

### 5.9 NVD lookups

The owner chose to close the NVD gap with Docker first **(owner, 2026-11-09, "use Docker")**:

- The new feed started on 2026-11-09 with about 40,000 CVEs that have no NVD severity yet, and each such CVE is checked again after 7 days (`recheckAfter` in `internal/source/nvd/nvd.go`).
- Before the handover, the Docker service of the second Mac runs with `nvd.max_lookups_per_run: 1000` (set on 2026-11-09). With the NVD key that is about 10 minutes a run and 24,000 lookups a day, so the gap closes in about 2 days. The handover (section 5.6) waits until a run reports fewer lookups than its limit, which means that no CVE is waiting for its first check.
- CI then runs with `max_lookups_per_run: 1500` **(owner)**: about 15 minutes of NVD a run, 3,000 lookups a day. New CVEs come first (the order of `candidates`); the rechecks come about every 2 weeks in place of every week.

## 6. Cost

- Actions: 2 runs a day at about 20 to 25 minutes each (about 15 minutes of NVD lookups, section 5.9, plus the other sources, the download and upload of about 1.3 GB of state and the Go build) is about 1,200 to 1,500 minutes a month, inside the 2,000 free minutes.
- R2: storage of 3 states of about 1.3 GB is about 4 GB, a few cents a month; downloads from R2 cost nothing; a few Class A and B operations per run.

## 7. Left to the builder

- How the pipeline is built in the job (Go or the Docker image).
- How the state moves (tool, compression, the pointer that marks a complete state).
- The export tool for the handover.
- Whether a GitHub Environment can hold the secrets on this plan.
- Where the CI steps are written down for the owner.
- That the commit which turns the schedule on comes from the owner's GitHub account, because GitHub sends the failure email of a scheduled run to the account that last changed the cron line.
