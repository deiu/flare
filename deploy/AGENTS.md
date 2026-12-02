# deploy: how the pipeline runs

The three ways the pipeline publishes the feed: the feed workflow in GitHub Actions (the only writer of the public feed since the handover of 2026-11-10), Docker on the owner's Mac (the stopped fallback) and launchd (older). Each one publishes the real feed with the signing key: read the root Landmines before you run or change anything here. The owner's steps: `deploy/README.md`, `deploy/docker/README.md` and `deploy/ci/README.md`.

## The feed workflow: `.github/workflows/feed.yml` and `deploy/ci/`

- Two scheduled runs a day and runs by hand (input `new_store`: start empty, run longer, pass `--accept-drops`; input `accept_drops`: a normal run that passes `--accept-drops`, for a real loss upstream that OSV did not mark as withdrawn; a withdrawn loss passes by itself, R785). One job, with a global lock `flare-feed` that never cancels a run. Never start it, and never change it or `deploy/ci/` without the owner's go.
- The keys reach `~/flare-secrets` from the repo secrets through `env:` only.
- The order (R839): restore, `run --publish-only`, save the state (only after run exit 0 or 2), `flare-pipeline upload` (only after that save worked), `upload --check`, save the state again, prune. The first save keeps the saved state from ever being behind the bucket.
- The run and the upload each go under coreutils `timeout --signal=INT -k 2m`, shorter than their step limit, so a step limit never leaves the pipeline running while the state is saved. Exit 124 is that stop. The job limit is the sum of the step limits from the run to the last save, plus 20 minutes; `deploy/ci/README.md` gives the numbers.
- The last save runs after every run that has a `pipeline.db`, and the job fails on an exit code other than 0 of the run or the upload only after that save. Exit 6 of the run or of the upload (the bucket is ahead) skips the last save, because that state is behind the public feed.
- `state.sh prune` keeps the newest 6 archives, because a run that publishes saves two.
- `actions/checkout` and `actions/setup-go` are pinned to commit SHAs; no other action is used.
- `state.sh get|put|prune` keeps the state as archives in the private bucket `flare-state`. The archive goes up first and the pointer `current` (key and SHA-256) last. `get` exits 3 when the bucket has no pointer. Tar goes through `zstd` so that BSD tar and GNU tar both work.
- `deploy/ci/state_test.go` uses the fake AWS CLI `deploy/ci/testdata/aws`, the only `aws` that a test may call.

## Docker: `Dockerfile`, the compose files and `deploy/docker/`

- The image runs as user `flare` (uid 10001) in the working folder `/etc/flare-pipeline`, so `--config` can be left out.
- `docker-compose.yml` runs `pipeline` (`flare-hourly`) and `feed` (`serve` on `127.0.0.1:8787`, the volume read-only) on the volume `flare_feed-data`. The signing key is a secret from `FLARE_SIGNING_KEY`, whose default is the owner's `feed.key`.
- The config folder `FLARE_PIPELINE_CONFIG_DIR` (default `./deploy/docker`) is mounted read-only in `pipeline` only. It is a folder, not a file, because a file mount keeps the old file after `git pull` and every run then fails with `read config`. `feed` reads the image's copy of the config, so the service with a port cannot read the folder.
- `docker-compose.upload.yml` adds the R2 credentials secret to `pipeline` only. It stays out of `docker-compose.yml` because a missing `file:` secret stops `up`. `.env` turns it on with `COMPOSE_FILE`.
- `deploy/docker/`: the container config `pipeline.yaml` (every path under `/data`), `hourly.sh` (one run each hour, start to start), and `import.sh` and `export.sh`, which copy the state between a launchd install, the volume and a Mac folder. Each refuses a target that is not empty; a copy is safe only when the old writer stops first.

## A test with Docker

`docker compose up`, `make docker-start` and `make docker-rebuild` publish the real feed with the owner's key on the volume `flare_feed-data`. An agent may build the image, and may run one-off containers only by this recipe:

- Use the project `-p flare-test` (so the volume is `flare-test_feed-data`), or `FLARE_PROJECT=<name>` for the make targets, and set `FLARE_SIGNING_KEY` to a test key in the scratchpad. Never mount the owner's `feed.key` or `r2.credentials` into a test container.
- `.env` in the repo folder applies to every compose command there, also to a test. It may turn the upload on. So set in the shell, which wins over `.env`: `COMPOSE_FILE=docker-compose.yml` (plus your own override files), `FLARE_PIPELINE_CONFIG_DIR` to a folder whose `pipeline.yaml` is a test config with the upload off, and, only with the upload override, `FLARE_R2_CREDENTIALS` to a fake file. Or run in a worktree, which has no `.env`.
- Use a `FLARE_FEED_PORT` other than the owner's (8787 by default), and add an override that limits the run; else it is a full run of every source.
- Remove the containers and volumes after (`docker compose -p flare-test down --volumes`), and the `flare-test-pipeline` and `flare-test-feed` images with `docker rmi`. A volume made with `docker volume create` needs `docker volume rm`.
- Set `LAUNCHD_JOB` to another label only to see the refusal.
- Run `make docker-stop` only when the owner asks.

## launchd: `deploy/launchd/`

The launchd job of the pipeline. Only the owner starts, stops or installs it.
