# Feed pipeline in GitHub Actions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A GitHub Actions workflow publishes and uploads the public feed twice a day, with its state in a private R2 bucket, so that no Mac is the writer.

**Architecture:** The workflow builds `flare-pipeline` from the commit of the run after the pipeline tests pass, gets the last state archive (`pipeline.db` with its `-wal` and `-shm` files, the feed folder and the cache) from the private bucket `flare-state` with `deploy/ci/state.sh`, runs one `flare-pipeline run` with the upload on, saves the new state as a new archive and moves a pointer to it last, then fails the job when the run's exit code is not 0. A Docker script `flare-export` copies the data of the Docker volume to a Mac folder for the one-time handover.

**Tech Stack:** GitHub Actions (`ubuntu-latest`), Go (version from `go.mod`), POSIX `sh`, AWS CLI v2 against the R2 S3 API, `tar` piped through `zstd`.

**Spec:** `docs/superpowers/specs/2026-11-09-feed-pipeline-in-ci-design.md` (approved 2026-11-09). Read it with this plan.

## Global Constraints

- Read `AGENTS.md` first. Conventions that apply: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `one-change-at-a-time.md`, `docs-in-simple-english.md`, `inventory-stays-on-the-mac.md`.
- Agents never start the workflow (`workflow_dispatch` or a push that adds a schedule), never set or read GitHub Secrets, never run Wrangler, `aws` or `curl` against `flare-feed`, `flare-state` or `feed.flarescan.dev`, and never run `make docker-start`, `make docker-rebuild` or `docker compose` with the default project.
- Until Task 5, the workflow has **no `schedule` trigger**: only `workflow_dispatch` (spec 5.6, step 2). Task 5 is the owner's commit.
- Times of the schedule (Task 5 only): `17 5,17 * * *` (05:17 and 17:17 UTC).
- Concurrency: `group: flare-feed`, `cancel-in-progress: false`.
- Timeouts: run `--timeout 60m` and job `timeout-minutes: 90`; with `new_store`, run `--timeout 120m` and job 150.
- `--accept-drops` only with the `new_store` input. A scheduled run never passes it.
- Secrets (repo secrets; GitHub Environments are not available for a private repo on GitHub Free): `FLARE_SIGNING_KEY`, `FLARE_R2_CREDENTIALS`, `FLARE_STATE_CREDENTIALS`, `FLARE_NVD_API_KEY`. No step prints one; no `set -x`.
- On the runner, data lives in `~/flare/data` (`pipeline.db`, `feed`, `cache`) and secrets in `~/flare-secrets` (mode 700, files 600), never inside the data folder, so a state archive can never hold a secret.
- State bucket `flare-state`, endpoint `https://927519f42875083d0eb4d3c8cbe4a1e1.r2.cloudflarestorage.com`, keep the newest 3 archives.
- AWS CLI against R2 needs `AWS_REQUEST_CHECKSUM_CALCULATION=when_required`, `AWS_RESPONSE_CHECKSUM_VALIDATION=when_required` and `AWS_DEFAULT_REGION=auto`: newer AWS CLI versions send checksum headers that R2 refuses.
- Every exit code of the run other than 0 fails the job, and only after the state is saved (spec 5.5).
- Verification of each task: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, and `(cd app && swift test)` before the last commit.

## Review Focus

1. An archive upload that fails half way must leave the old pointer, so the next run reads the last complete state. Test in Task 2.
2. A pointer whose archive has other bytes (a corrupt or replaced object) must stop the run before anything is signed. Test in Task 2.
3. No state and no `new_store` must fail with a clear message and run nothing. Test in Task 2 (exit 3 of `get`), wired in Task 3.
4. A stray secret or lock file in the data folder must not go into an archive. Test in Task 2.
5. The GitHub token must reach only `api.github.com`, never another host of the `cvelist` source. Test in Task 1.

---

### Task 1: The cvelist source sends the job's GitHub token to api.github.com

**Files:**
- Modify: `internal/source/cvelist/sync.go` (`listReleases`, around line 181)
- Test: `internal/source/cvelist/sync_test.go`

**Interfaces:**
- Produces: package variable `githubAPIHost = "api.github.com"` (a variable only so the test can point it at its server); environment variable `GITHUB_TOKEN`, read with `os.Getenv` at the call.

- [ ] **Step 1: Write the failing tests** in `sync_test.go`, with the existing fake release server of that file:
  - `TestCVEListSendsTheGitHubTokenOnlyToTheGitHubAPI`: `t.Setenv("GITHUB_TOKEN", "tok")`, set `githubAPIHost` to the host:port of the test server (restore it with `t.Cleanup`), run a sync; assert the releases request had `Authorization: Bearer tok`, and that no asset download request had an `Authorization` header.
  - `TestCVEListSendsNoTokenToAnotherHost`: same token, `githubAPIHost` left as `api.github.com`; assert the releases request to the test server had no `Authorization` header.
  - `TestCVEListSendsNoTokenWhenNoneIsSet`: `t.Setenv("GITHUB_TOKEN", "")`, `githubAPIHost` set to the test server; assert no `Authorization` header.
- [ ] **Step 2: Run** `go test ./internal/source/cvelist/ -run 'Token|NoToken'`. Expected: the first test FAILS (no header).
- [ ] **Step 3: Implement.** In `listReleases`, after building `hdr`: when `os.Getenv("GITHUB_TOKEN")` is not empty and the host of the releases URL (`url.Parse(api).Host`) equals `githubAPIHost`, set `hdr.Set("Authorization", "Bearer "+token)`. A comment says why: GitHub runners share IP addresses for the limit of 60 requests an hour without a token. Never log the header.
- [ ] **Step 4: Run** `go test -race ./internal/source/cvelist/`. Expected: PASS. Break each new test once (prove-each-new-test) and put it back.
- [ ] **Step 5: Commit** `git commit -m "Send the GitHub token of a CI job to api.github.com when the cvelist source lists the releases"`.

### Task 2: The state script and the CI config

**Files:**
- Create: `deploy/ci/state.sh` (mode 755)
- Create: `deploy/ci/pipeline.yaml`
- Create: `deploy/ci/state_test.go` (package `ci`; the folder has no other Go file) and `deploy/ci/testdata/aws` (the fake AWS CLI, mode 755)

**Interfaces:**
- Produces: `deploy/ci/state.sh get <dir>`, `deploy/ci/state.sh put <dir>`, `deploy/ci/state.sh prune`.
  - Environment: `FLARE_STATE_CREDENTIALS` (path to a file with the lines `access_key_id=<id>` and `secret_access_key=<secret>`, the format of `r2.credentials`), `FLARE_STATE_ENDPOINT`, `FLARE_STATE_BUCKET` (default `flare-state`), `FLARE_STATE_KEEP` (default `3`), `FLARE_STATE_LABEL` (default `manual`; the workflow passes the run ID).
  - Exit codes: 0 done; 1 error; 3 (`get` only) the bucket has no pointer.
  - Bucket layout: `states/<UTC time as YYYYMMDDTHHMMSSZ>-<label>.tar.zst`, and the pointer object `current` with two lines: `key=<archive key>` and `sha256=<hex of the archive>`.
  - `put` archives only these names of `<dir>` that exist: `pipeline.db`, `pipeline.db-wal`, `pipeline.db-shm`, `feed`, `cache`. It uploads the archive first and the pointer last.
  - `get` reads `current`, downloads its archive, checks the SHA-256 before it extracts, and extracts into `<dir>` (which must be empty or missing).
  - `prune` deletes every `states/` object except the newest `FLARE_STATE_KEEP` by name and the key that `current` names.
  - The script reads the credentials file without printing it, exports `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and the three AWS variables of the Global Constraints, and calls only `aws s3 cp`, `aws s3 ls` and `aws s3 rm`, each with `--endpoint-url "$FLARE_STATE_ENDPOINT"`. It pipes `tar -cf - … | zstd -q -T0` and `zstd -dc | tar -xf -`, so it works with the BSD tar of macOS too (the owner runs `put` on the Mac in the handover).
- Produces: `deploy/ci/pipeline.yaml`: a copy of `deploy/docker/pipeline.yaml` with `cache_dir: ~/flare/data/cache`, `out_dir: ~/flare/data/feed`, `db_path: ~/flare/data/pipeline.db`, `signing_key: ~/flare-secrets/feed.key`, `osv_ecosystems: [npm, PyPI, Go, Debian, Alpine]`, `legacy_signals: false`, `nvd.max_lookups_per_run: 1500`, and the upload block `enabled: true`, `account_id: "927519f42875083d0eb4d3c8cbe4a1e1"`, `bucket: flare-feed`, `public_url: https://feed.flarescan.dev/`, `credentials_file: ~/flare-secrets/r2.credentials`. Every other key keeps its value. Its header comment says that it is the config of the workflow, and that the shards it publishes must match the writer before it (spec 5.1).

- [ ] **Step 1: Write the fake AWS CLI** `deploy/ci/testdata/aws`: a `sh` script that maps `s3://<bucket>/<key>` to `$FAKE_S3_ROOT/<bucket>/<key>` and implements `s3 cp <src> <dst>` (local to bucket, bucket to local, `-` for stdin and stdout), `s3 ls s3://<bucket>/states/` (lines ending with the key name, as the real CLI prints them) and `s3 rm s3://<bucket>/<key>`. It appends each call and the values of the three `AWS_*_CHECKSUM_*`/`AWS_DEFAULT_REGION` variables to `$FAKE_S3_ROOT/calls.log`. With `FAKE_S3_FAIL=<substring>`, a `cp` whose destination contains it exits 1 after it writes half the bytes.
- [ ] **Step 2: Write the failing tests** in `state_test.go`. Each test makes a temp `FAKE_S3_ROOT`, puts `testdata` first on `PATH`, writes a credentials file, and runs `sh state.sh …` with `exec.Command`. Skip the test when `zstd` is not on `PATH`.
  - `TestStatePutThenGetRestoresTheSameFiles`: a data folder with `pipeline.db`, `pipeline.db-wal`, `feed/manifest.json`, `cache/x`; `put`, then `get` into a new folder; assert the same names with the same bytes.
  - `TestStatePutLeavesOutEveryOtherFile`: the data folder also holds `feed.key`, `r2.credentials` and `pipeline.db.lock`; after `put` and `get`, none of them exists.
  - `TestStateGetWithNoPointerExitsThree`: an empty bucket; `get` exits 3 and the data folder stays empty.
  - `TestStateGetRefusesAnArchiveWithOtherBytes`: after `put`, change one byte of the archive object; `get` exits 1 and extracts nothing.
  - `TestStateFailedArchiveUploadKeepsTheOldPointer`: `put` once, then `put` again with `FAKE_S3_FAIL=states/`; the second exits 1, `current` is unchanged, and `get` restores the first state.
  - `TestStatePruneKeepsTheNewestAndTheCurrent`: five archive objects with increasing names and `current` naming the oldest; `prune` with `FLARE_STATE_KEEP=3` leaves the newest 3 and the oldest.
  - `TestStateSendsTheR2ChecksumSettings`: after `put`, every line of `calls.log` has `when_required` for both checksum variables and `auto` for the region.
- [ ] **Step 3: Run** `go test ./deploy/ci/`. Expected: FAIL (no `state.sh`).
- [ ] **Step 4: Implement** `deploy/ci/state.sh` as the Interfaces block says (`set -eu`; work files in a `mktemp -d` folder removed by a trap; the SHA-256 with `sha256sum`, else `shasum -a 256`). Write `deploy/ci/pipeline.yaml`.
- [ ] **Step 5: Run** `go test -race ./deploy/ci/` and `go vet ./...`. Expected: PASS. Break each new test once and put it back.
- [ ] **Step 6: Commit** `git commit -m "Add the state script and the config of the feed workflow"`.

### Task 3: The workflow, without a schedule

**Files:**
- Create: `.github/workflows/feed.yml`

**Interfaces:**
- Consumes: `deploy/ci/state.sh` and `deploy/ci/pipeline.yaml` (Task 2); `GITHUB_TOKEN` (Task 1).
- Produces: the workflow `feed`, trigger `workflow_dispatch` with the boolean input `new_store` (default `false`, description "Start a new store after the bucket's seq and accept the shard drops of a reset; only when the state is lost or behind"). No `schedule` yet.

- [ ] **Step 1: Write `feed.yml`** with `permissions: contents: read`, the concurrency of the Global Constraints, one job on `ubuntu-latest` with `timeout-minutes: ${{ inputs.new_store && 150 || 90 }}`, and these steps in this order:
  1. `actions/checkout` and `actions/setup-go` with `go-version-file: go.mod`, both pinned to a full commit SHA with the version in a comment (the job holds the signing key, so a moved tag must not change what runs).
  2. Tests: `pkgs=$(go list -deps ./cmd/flare-pipeline | grep '^github.com/deiu/flare/')`, then `go vet $pkgs` and `go test $pkgs`. No `FLARE_LIVE`.
  3. Build: `go build -trimpath -o "$RUNNER_TEMP/flare-pipeline" ./cmd/flare-pipeline`.
  4. Secrets: `umask 077`, `mkdir ~/flare-secrets`, write `feed.key`, `r2.credentials` and `state.credentials` from the secrets through environment variables of the step (never `${{ secrets.X }}` inside the script text).
  5. State: unless `new_store`, run `deploy/ci/state.sh get ~/flare/data`; on exit 3 print "No state in flare-state. Start the workflow by hand with new_store only when the state is lost (deploy/ci/README.md)." and fail. With `new_store`, make an empty `~/flare/data`.
  6. Run (`id: run`, `continue-on-error: true`): `"$RUNNER_TEMP/flare-pipeline" run --config deploy/ci/pipeline.yaml --timeout 60m` (`120m` and `--accept-drops` with `new_store`), with `FLARE_NVD_API_KEY` and `GITHUB_TOKEN` in its environment; `tee` the output to `$RUNNER_TEMP/run.log`, keep the exit code in the step output `code`, and exit 0 so that the next steps run.
  7. Check: when `code` is 0, `"$RUNNER_TEMP/flare-pipeline" upload --check --config deploy/ci/pipeline.yaml`; its exit code is kept as `check`.
  8. Save (`if: always()` and the state step succeeded and `~/flare/data/pipeline.db` exists): `FLARE_STATE_LABEL=${{ github.run_id }} deploy/ci/state.sh put ~/flare/data`, then `deploy/ci/state.sh prune`.
  9. Summary (`if: always()`): the lines of `run.log` that do not start with `time=` go to `$GITHUB_STEP_SUMMARY`.
  10. Result (`if: always()`): fail with the meaning of the code (the `meaning` table of `deploy/docker/hourly.sh`) when `code` is not 0, when `check` is not 0, or when the save step failed.
  11. Cleanup (`if: always()`): `rm -rf ~/flare-secrets`.
- [ ] **Step 2: Check the file** with `python3 -I -c 'import sys,yaml; yaml.safe_load(open(sys.argv[1]))' .github/workflows/feed.yml` (or `ruby -ryaml`), and with `actionlint` when it is installed. Expected: no error. Read every `run:` block once for a printed secret and for `set -x`.
- [ ] **Step 3: Commit** `git commit -m "Add the feed workflow, started only by hand until the handover"`. Do not start it.

### Task 4: The export for the handover, and the docs

**Files:**
- Create: `deploy/docker/export.sh`; Modify: `Dockerfile` (copy it to `/usr/local/bin/flare-export`)
- Create: `deploy/ci/README.md`
- Modify: `AGENTS.md`, `README.md` (one line that points to `deploy/ci/README.md`), `deploy/docker/README.md` (Docker is the fallback), `docs/DECISIONS.md`, `docs/QA.md`

**Interfaces:**
- Produces: `flare-export [<dir>]` (default `/export`): refuses (exit 1) when `<dir>` is not empty or `/data/pipeline.db` or `/data/feed` is missing; copies `pipeline.db` with its `-wal` and `-shm` files, `feed` and `cache` from `/data` into a temporary folder inside `<dir>` first and moves them in place last, as `import.sh` does; prints `flare-pipeline runs --limit 1`. Run as `docker compose run --rm --no-deps -v "<mac folder>:/export" --entrypoint flare-export pipeline` with the service stopped.

- [ ] **Step 1: Write `export.sh`** after the pattern of `deploy/docker/import.sh`, and add the `COPY` line to the `Dockerfile` next to `flare-import`.
- [ ] **Step 2: Check it** with a test project only, as `AGENTS.md` says. In the shell: `COMPOSE_FILE=docker-compose.yml`, `FLARE_SIGNING_KEY` set to a key made with `bin/flare-pipeline keygen` in the scratchpad, and `FLARE_PIPELINE_CONFIG_DIR` set to a scratch folder that holds a copy of `deploy/docker/pipeline.yaml` with `nvd.enabled: false`. Then `docker compose -p flare-test build pipeline`, `docker compose -p flare-test run --rm --no-deps pipeline run --only mapping` (the `mapping` and `signals` sources send no request, so this makes `pipeline.db` and a feed with no network), and `docker compose -p flare-test run --rm --no-deps -v "<empty scratch folder>:/export" --entrypoint flare-export pipeline`. Expected: `pipeline.db` and `feed/manifest.json` in the folder; the same command again exits 1. Then `docker compose -p flare-test down --volumes` and `docker rmi` of the `flare-test-*` images.
- [ ] **Step 3: Write `deploy/ci/README.md`** for the owner, in simple English: the four secrets and how to set them (`gh secret set FLARE_SIGNING_KEY < ~/Library/Application\ Support/flare-pipeline/feed.key`, and so on, run by the owner); the bucket `flare-state` and its token (Wrangler and dashboard steps as in `docs/QA.md` section 4f part B, with the `r2.dev` address off); the handover of spec 5.6 with the exact commands (`make docker-stop`; `flare-export` into a new Mac folder; `brew install awscli zstd`; `FLARE_STATE_CREDENTIALS=… FLARE_STATE_ENDPOINT=… deploy/ci/state.sh put <folder>`; start the workflow by hand with `gh workflow run feed` or the Actions tab; then Task 5); how to check the Actions minutes before Task 5 and each month after (all private repos of the account share the 2,000 free minutes; when they run out, the scheduled runs stop and the feed is outdated 48 hours after the last publish); what each failure email means and what to do (the exit codes, "No state", "the bucket holds a newer feed", and the `new_store` run); the fallback of spec 5.7, with the one `upload --accept-drops`; and that the handover waits until a Docker run reports fewer NVD lookups than its limit of 1,000.
- [ ] **Step 4: Update the docs.** `AGENTS.md`: map rows for `.github/workflows/feed.yml` and `deploy/ci/`, the `flare-export` script in the `deploy/docker/` row, and a landmine: "The feed workflow publishes the real feed with the signing key. Never start it, never add or change its schedule, and never change `.github/workflows/feed.yml` or `deploy/ci/` without the owner's go." `docs/DECISIONS.md`: the owner decisions of spec section 4 (2026-11-09, mark owner), and Next-list lines for the handover and Task 5. `docs/QA.md`: a section 4i with the owner's checks of spec 5.8 (the handover run, a failed run with a wrong bucket name that sends the email and keeps the state, and the fallback once). `deploy/docker/README.md`: one paragraph at the top that the workflow is the writer after the handover and Docker is the fallback.
- [ ] **Step 5: Run** `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs` and `(cd app && swift test)`. Expected: PASS.
- [ ] **Step 6: Commit** `git commit -m "Add flare-export and the owner's steps of the feed workflow"`.

### Task 5: Turn the schedule on (the owner's commit, after the handover)

**Files:**
- Modify: `.github/workflows/feed.yml`, `docs/DECISIONS.md`

- [ ] **Step 1:** Only after the owner says that the hand-started run of the handover passed, and that the minutes fit: the owner reads the billed minutes of that run (the run page, "Usage") and the Actions minutes already used this month by every private repo of the account (GitHub, Settings, Billing; all private repos share the 2,000 free minutes). 60 times the minutes of one run, plus the other repos, must stay below 2,000 with room to spare; else the owner first chooses fewer NVD lookups or one run a day. Then add `schedule: [{cron: '17 5,17 * * *'}]` to `on:`.
- [ ] **Step 2:** `docs/DECISIONS.md`: the workflow is the writer; the Docker service of the second Mac is stopped and is the fallback.
- [ ] **Step 3:** The owner commits and pushes this change from their own account, so GitHub sends the failure emails of scheduled runs to them (spec section 7). An agent prepares the diff and does not push it.
