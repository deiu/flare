# deploy: how the pipeline runs

The three ways the pipeline publishes the feed: the feed workflow in GitHub Actions (the only writer of the public feed since the handover of 2026-11-10), Docker on the owner's Mac (the stopped fallback) and launchd (older). Each one publishes the real feed with the signing key: read the root Landmines before you run or change anything here. The owner's steps: `deploy/README.md`, `deploy/docker/README.md` and `deploy/ci/README.md`.

## The feed workflow: `.github/workflows/feed.yml` and `deploy/ci/`

- Two scheduled runs a day and runs by hand (input `new_store`: start empty, run longer, pass `--accept-drops`; input `accept_drops`: a normal run that passes `--accept-drops`, for a real loss upstream that OSV did not mark as withdrawn; a withdrawn loss passes by itself, R785). One job, with a global lock `flare-feed` that never cancels a run. Never start it, and never change it or `deploy/ci/` without the owner's go.
- The keys reach `~/flare-secrets` from the repo secrets through `env:` only.
- The pipeline runs under coreutils `timeout --signal=INT -k 2m`, shorter than the step limit, so the step limit never leaves the pipeline running while the state is saved. Exit 124 is that stop.
- The state is saved after every run that has a `pipeline.db`, and the job fails on a run exit code other than 0 only after that save. A run with exit 6 (the bucket is ahead) saves no state, because that state is behind the public feed.
- `actions/checkout` and `actions/setup-go` are pinned to commit SHAs; no other action is used.
- `state.sh get|put|prune` keeps the state as archives in the private bucket `flare-state`. The archive goes up first and the pointer `current` (key and SHA-256) last. `get` exits 3 when the bucket has no pointer. Tar goes through `zstd` so that BSD tar and GNU tar both work.
- `deploy/ci/state_test.go` uses the fake AWS CLI `deploy/ci/testdata/aws`, the only `aws` that a test may call.

## Docker: `Dockerfile`, the compose files and `deploy/docker/`

- The image runs as user `flare` (uid 10001) in the working folder `/etc/flare-pipeline`, so `--config` can be left out.
- `docker-compose.yml` runs `pipeline` (`flare-hourly`) and `feed` (`serve` on `127.0.0.1:8787`, the volume read-only) on the volume `flare_feed-data`. The signing key is a secret from `FLARE_SIGNING_KEY`, whose default is the owner's `feed.key`.
- The config folder `FLARE_PIPELINE_CONFIG_DIR` (default `./deploy/docker`) is mounted read-only in `pipeline` only. It is a folder, not a file, because a file mount keeps the old file after `git pull` and every run then fails with `read config`. `feed` reads the image's copy of the config, so the service with a port cannot read the folder.
- `docker-compose.upload.yml` adds the R2 credentials secret to `pipeline` only. It stays out of `docker-compose.yml` because a missing `file:` secret stops `up`. `.env` turns it on with `COMPOSE_FILE`.
- `deploy/docker/`: the container config `pipeline.yaml` (every path under `/data`), `hourly.sh` (one run each hour, start to start), and `import.sh` and `export.sh`, which copy the state between a launchd install, the volume and a Mac folder. Each refuses a target that is not empty; a copy is safe only when the old writer stops first.

## launchd: `deploy/launchd/`

The launchd job of the pipeline. Only the owner starts, stops or installs it.
