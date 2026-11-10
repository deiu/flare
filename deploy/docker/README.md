# Run the feed service with Docker

After the handover of `deploy/ci/README.md`, the feed workflow (`.github/workflows/feed.yml`) is the writer of the public feed, and this Docker service is the fallback. Until the handover, this service is the writer. Never run the service and the workflow together. `flare-export` (`deploy/docker/export.sh`) copies the state of the volume into a Mac folder for the handover.

`docker-compose.yml` in the repo root runs the feed service in Docker Desktop. It has two services:

- `pipeline` runs `flare-pipeline run` once an hour and publishes the signed feed into the volume `flare_feed-data`.
- `feed` serves the feed folder of that volume on `http://127.0.0.1:8787/`. Only this Mac can read it.

The volume holds `pipeline.db`, the feed folder and the cache. It stays when the containers stop or are removed. The image (`Dockerfile`) has only the pipeline. The engine and the app run on the Mac as before.

## The rule: one writer for one feed

Run the launchd job OR the Docker service, never both. Do not run `make feed` while the Docker service runs. Each one has its own `pipeline.db`, and the run lock works only for one database. Two writers make two feeds with the same key that grow apart. Each app reads one address, so it sees only one of them, and nothing warns you.

Before you start the Docker service, stop the launchd job and disable it:

```sh
launchctl bootout gui/$(id -u)/com.flare.pipeline
launchctl disable gui/$(id -u)/com.flare.pipeline
```

`bootout` unloads the job only until the next login: launchd loads every plist in `~/Library/LaunchAgents` again when you log in. `disable` keeps it from loading until you enable it again. To go back to the launchd job, stop the Docker service first, then:

```sh
launchctl enable gui/$(id -u)/com.flare.pipeline
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.flare.pipeline.plist
```

## 1. Build the image

From the repo root:

```sh
make docker-build
```

It runs `docker compose build`.

This builds `flare-pipeline` for Linux in a Go build image and puts it in a small Alpine image with `git`, the CA certificates and the time zone data. The container runs as the user `flare` (uid 10001), not as root.

## 2. The signing key

Compose reads the private key from `~/Library/Application Support/flare-pipeline/feed.key`. To use another file, set `FLARE_SIGNING_KEY` to its full path. Compose mounts the key read-only at `/run/secrets/feed_key`, in the `pipeline` service only. The key is never in the image and never in the volume. Docker Desktop lets the `flare` user read the key, also when the file on the Mac has mode 0600. On Linux, a `file:` secret keeps the owner and the mode of the host file, so there the key file must be readable by uid 10001.

When you have no key yet, make one as in the main `README.md`, section 1 (`flare-pipeline keygen`).

## 3. The configuration

The container reads `deploy/docker/pipeline.yaml`. It has the defaults of `pipeline.example.yaml`, with every path under `/data` and the key at `/run/secrets/feed_key`. Compose mounts the folder `deploy/docker` read-only at `/etc/flare-pipeline` in the `pipeline` service only, and the pipeline reads `pipeline.yaml` in it. It mounts the folder, not the file, so the container always sees the current file, also after `git pull` or an editor writes a new file. The `feed` service gets no config folder: it reads the copy of `deploy/docker/pipeline.yaml` in the image, which needs only `out_dir` (`/data/feed`), so the only service with a port cannot read the folder.

To use a config of your own (for example with a short `osv_ecosystems` list), make a folder of its own, copy `deploy/docker/pipeline.yaml` into it with the name `pipeline.yaml`, and change only `osv_ecosystems` and, for the upload, the `upload` block ("Upload to Cloudflare R2" below):

```sh
mkdir -p ~/Library/Application\ Support/flare-pipeline/docker
cp deploy/docker/pipeline.yaml ~/Library/Application\ Support/flare-pipeline/docker/pipeline.yaml
```

Then set `FLARE_PIPELINE_CONFIG_DIR` in `.env` (below) to the full path of the folder (`.env` does not expand `~`), and run `make docker-rebuild`:

```sh
FLARE_PIPELINE_CONFIG_DIR=/Users/YOU/Library/Application Support/flare-pipeline/docker
```

The `pipeline` service can read every file in that folder, so keep only `pipeline.yaml` there. Keep `out_dir: /data/feed` in the copy: the `feed` service serves that folder, and the guard refuses another value. Never use the folder `~/Library/Application Support/flare-pipeline` itself: it holds `feed.key`, `r2.credentials` and the `pipeline.yaml` of the launchd job. The `pipeline.yaml` must never be a copy of `pipeline.local.yaml` or `pipeline.example.yaml`: their paths are Mac paths, which fall under `/home/flare` in the container, outside the volume, so the data would be lost with the container. The older variable `FLARE_PIPELINE_CONFIG` (a file) is gone, and `scripts/docker-guard.sh` refuses to start while it is set in the shell or in `.env`. The comments in `deploy/docker/pipeline.yaml` still name `FLARE_PIPELINE_CONFIG` and a file mount: that file stays unchanged, because a service of an older build mounts it, and a new file in its place breaks every run of that service. This section is the current text.

After a change in the file, the next hourly run reads it; no new container is needed. To use it at once, run `docker compose restart pipeline`. This stops a run that goes (exit code 1, no publish), and the container starts a run at once. A new value of `FLARE_PIPELINE_CONFIG_DIR` needs new containers: run `make docker-rebuild`.

For the NVD lookups, `FLARE_NVD_API_KEY` goes into the `pipeline` service when it is set in the shell where you run `docker compose up`, or in a file `.env` next to `docker-compose.yml` (Git ignores it):

```sh
FLARE_NVD_API_KEY=your-key
```

The same `.env` file can also set `FLARE_SIGNING_KEY`, `FLARE_PIPELINE_CONFIG_DIR` and `FLARE_FEED_PORT` (the port on the Mac, default 8787), and for the upload `COMPOSE_FILE` and `FLARE_R2_CREDENTIALS` ("Upload to Cloudflare R2" below). A `flare-pipeline serve` that still runs from the launchd setup holds port 8787 too: stop it, or set another port.

## 4. The first run: keep your feed or start a new one

A new empty volume starts a new feed at seq 1. An app that read your old feed then keeps its old data, and each scan shows "The feed host served an older feed (seq X); Flare kept the data of seq Y.", until you run `flare-engine sync --reset` on each Mac. To keep the feed that your apps already read, copy the data of the launchd install into the volume one time, before the first `docker compose up`:

1. Stop and disable the launchd job (above). Make sure that no `make feed` and no other run goes.
2. Copy the data:

   ```sh
   docker compose run --rm --no-deps \
     -v "$HOME/Library/Application Support/flare-pipeline:/import:ro" \
     --entrypoint flare-import pipeline
   ```

`flare-import` copies `pipeline.db` with its `-wal` and `-shm` files and the feed folder into the volume, then prints the last run. It refuses a volume that already holds a `pipeline.db` or a feed folder. The folder is mounted read-only, and the script copies no other file from it (also not the key). It does not copy the cache (`~/Library/Caches/flare-pipeline`): each source downloads its cached files again when it needs them. `pipeline.db` can be larger than 1 GB, so Docker Desktop needs that much free disk space, and the copy takes some minutes.

The next run in Docker continues at the next seq.

To start a new feed instead, skip this step and start with `make docker-start NEW_FEED=1` in step 5. The first run is then a full run (about 25 minutes).

When the Docker feed works (steps 5 and 6), rename the old database on the Mac. Do this also when you started a new feed:

```sh
cd ~/Library/Application\ Support/flare-pipeline
mv pipeline.db pipeline.db.in-docker
mv pipeline.db-wal pipeline.db.in-docker-wal   # only when the file is there
mv pipeline.db-shm pipeline.db.in-docker-shm   # only when the file is there
```

Without this, a launchd run or a `make feed` would continue the old feed next to the Docker feed, with no warning. With it, such a run makes a new empty `pipeline.db`, finds the feed folder at a higher seq, and stops with exit code 1 ("this run would be seq N") before it downloads anything.

To undo it, delete the empty `pipeline.db`, `pipeline.db-wal` and `pipeline.db-shm` that a refused run made, if any, and rename the three files back. The old database is behind the Docker feed. An app that read the Docker feed then keeps its data, and each scan shows "The feed host served an older feed (seq X); Flare kept the data of seq Y.", until `flare-engine sync --reset` on that Mac.

## 5. Start the service

```sh
make docker-start
```

It runs `docker compose up -d` (which builds the image when it is missing) after the checks of `scripts/docker-guard.sh`. When a check refuses, the guard exits 1, and make shows `Error 1` and exits 2. It refuses:

- while `FLARE_PIPELINE_CONFIG` is set in the shell or in `.env`. Compose no longer reads it; use `FLARE_PIPELINE_CONFIG_DIR` (section 3);
- when Docker does not answer. Start Docker Desktop;
- while the launchd job is loaded, or when launchd gives no clear answer. It prints the `bootout` and `disable` commands;
- while the volume holds no `pipeline.db` and no feed folder, or does not exist. It prints the import command of step 4. Only `make docker-start NEW_FEED=1` starts a new feed on such a volume;
- when the config folder has no file named `pipeline.yaml`, holds `feed.key`, `r2.credentials` or `pipeline.db`, or its `pipeline.yaml` has an `out_dir` other than `/data/feed`. The one-off container of the next item checks this, so the check runs only when the volume exists and `NEW_FEED` is not 1;
- when it cannot look into the volume or mount the config folder (for example, the key file is missing, the config folder is missing, or `COMPOSE_FILE` names `docker-compose.upload.yml` and the credentials file is missing, also with `enabled: false`).

The checks start no service. To look into the volume, they run one one-off container, which builds the image first (you see the build) when it is missing, and makes the network of the project. A plain `docker compose up -d` has no checks.

The make variable `FLARE_PROJECT` sets the compose project (default `flare`; the volume is `<project>_feed-data`). Make stops when it has a character outside a-z, 0-9, _ and -.

The first run starts at once. Each next run starts one hour after the last one started; a run that takes longer than one hour is followed at once by the next one. Only one run goes at a time. A run that ends with any exit code does not stop the service: it logs the code and waits for the next run. The codes are in `deploy/README.md`, "Exit codes". Each run stops after 3 hours, as with the launchd job.

`docker compose ps` shows the `feed` service as unhealthy until the first run writes `manifest.json`.

## 6. Look at the runs

The log of each run, with one line per source and the manifest seq:

```sh
docker compose logs -f pipeline
```

After each run, a line `flare-hourly: run ended with exit code N (...); next run at ...` says the result and the time of the next run.

The stored runs (`--sources` adds one line for each source):

```sh
docker compose exec pipeline flare-pipeline runs
```

The image reads `pipeline.yaml` from its working folder, so the commands in the container need no `--config`. When the service is stopped, use `docker compose run --rm --no-deps --entrypoint flare-pipeline pipeline runs`.

To start one run now, with `--full` or `--accept-drops` when `deploy/README.md` says so:

```sh
docker compose exec pipeline flare-pipeline run
docker compose exec pipeline flare-pipeline run --accept-drops
```

When the hourly run goes at the same time, this run stops with exit code 3 and changes nothing. Let such a run end before you stop the service: `docker compose stop` sends its stop signal only to the hourly loop.

Look at the feed:

```sh
curl -I http://127.0.0.1:8787/manifest.json
```

## 7. Let the app read this feed

Build the app with the address of the feed service:

```sh
FLARE_FEED_URL=http://127.0.0.1:8787/ make app
```

You can also put the address on the first line of `feed-url.local` in the repo folder. A build with no address reads the folder `~/Library/Application Support/flare-pipeline/feed` on the Mac, and the Docker volume does not update that folder. When you imported your feed in step 4, the app continues with the same feed. `make notarize` needs an `https://` address, so a notarized app cannot read this local address.

## Upload to Cloudflare R2

After each publish, the pipeline can copy the feed to a Cloudflare R2 bucket. Apps can then read the feed from the public address of the bucket: an app build with that address (step 7, `FLARE_FEED_URL`, or `feed_url` of `internal/feedtrust/trust.json`), or a signed `moved_to` in the config (`deploy/README.md`, "Rotate the key or move the feed"). The upload is off by default. `deploy/README.md`, "Upload the feed to Cloudflare R2", says more about the `upload` block. You need the bucket, its public address and an R2 API token with "Object Read & Write" on that bucket only.

The access key ID and the secret of the token go into a credentials file on the Mac. They never go into the config, the image or the volume. Compose gives the file to the `pipeline` service only, as the secret `r2_credentials`, mounted read-only at `/run/secrets/r2_credentials`. This secret is in its own compose file, `docker-compose.upload.yml`, because `docker compose up` stops when the file of a secret is missing. So without the override file, `make docker-start` needs no credentials file.

### Turn the upload on

1. Make the credentials file with mode 600:

   ```sh
   cd ~/Library/Application\ Support/flare-pipeline
   (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' '<id>' '<secret>' > r2.credentials)
   ls -l r2.credentials
   ```

   `ls` shows `-rw-------`. The pipeline refuses the file when group or other may read it, with the error `upload: the credentials file may be read by other users`. Keep the file out of the repo, and never paste its values into a chat with an agent. Compose reads the file from `~/Library/Application Support/flare-pipeline/r2.credentials`. To use another file, set `FLARE_R2_CREDENTIALS` in `.env` to its full path. Docker Desktop lets the `flare` user read the file, also with mode 600. If the first run in the container still shows that error, Docker Desktop shows the secret with a wider mode: run `chmod 600` on the file on the Mac, then `make docker-rebuild`, and tell the agent when the error stays. On Linux, a `file:` secret keeps the owner and the mode of the host file, so there the file must be owned by uid 10001, with mode 600.

2. Add this line to `.env` next to `docker-compose.yml`:

   ```sh
   COMPOSE_FILE=docker-compose.yml:docker-compose.upload.yml
   ```

   Every `docker compose` command in the repo folder then reads both files, also the commands of the make targets and of `scripts/docker-guard.sh`.

3. Turn the upload on in your copy of the container config, never in `deploy/docker/pipeline.yaml` (it is in Git) and never in `pipeline.local.yaml` (`make feed` must not upload). When `FLARE_PIPELINE_CONFIG_DIR` already names a folder, change the `pipeline.yaml` in it. Else make a folder of its own outside the repo, with a copy (section 3 says why the folder must hold nothing else):

   ```sh
   mkdir -p ~/Library/Application\ Support/flare-pipeline/docker
   cp deploy/docker/pipeline.yaml ~/Library/Application\ Support/flare-pipeline/docker/pipeline.yaml
   ```

   In the copy, set the `upload` block:

   ```yaml
   upload:
     enabled: true
     account_id: "<your Cloudflare account ID>"
     bucket: flare-feed
     endpoint: ""
     public_url: https://feed.<your domain>/
     credentials_file: /run/secrets/r2_credentials
     delete_grace: 48h
   ```

   Use the name of your bucket. An empty `endpoint` means `https://<account_id>.r2.cloudflarestorage.com`. `credentials_file` is the path in the container, not on the Mac. Then name the folder of the copy in `.env`, with your full home folder (`.env` does not expand `~`):

   ```sh
   FLARE_PIPELINE_CONFIG_DIR=/Users/YOU/Library/Application Support/flare-pipeline/docker
   ```

4. Make new containers with the secret and the new config:

   ```sh
   make docker-rebuild
   ```

   Use `make docker-rebuild`, not `make docker-start`: it makes new containers for both services, so `pipeline` gets the new secret and a new config folder, and it runs the checks of the guard first. The checks run a one-off container with the same secrets, so a missing credentials file stops them with "could not look into the volume". The run that starts after the rebuild uploads the feed. The first upload sends every file that the manifest names.

5. Look at the first upload:

   ```sh
   docker compose logs -f pipeline
   ```

   The run summary has a line `upload files=<n> bytes=<b> deleted=<d> duration=<t>` after the manifest seq, and the run ends with `flare-hourly: run ended with exit code 0`. Then check the bucket:

   ```sh
   docker compose exec pipeline flare-pipeline upload --check
   ```

   It reads the manifest of the bucket through the S3 API and sends a HEAD for each file that it names. It prints one `missing:` line for each missing file and one `wrong bytes:` line for each file whose `x-amz-meta-sha256` is not the SHA-256 in the manifest, then a line `checked manifest seq=<n> files=<n> missing=<n> wrong_bytes=<n>`. It exits 1 when a file is missing or wrong, or when the bucket cannot be read, else 0. It also prints how many files have no `x-amz-meta-sha256`, which tells you whether R2 keeps that metadata. When `public_url` is set, it ends with three `curl` lines for you to run by hand. The pipeline sends no request to `public_url`. The check only reads and takes no lock.

### Upload without a run

```sh
docker compose exec pipeline flare-pipeline upload
```

It uploads the feed of the volume as it is, with no new run, and records no run in `runs`. It takes the run lock: when the hourly run goes at the same time, it stops with exit code 3 and changes nothing, so run it again after that run ends. While the upload holds the lock, an hourly run that starts stops with exit code 3, and the next run is one hour later. It exits 0 when the bucket has the feed, 1 for a setup error, a stop signal or the timeout, 4 when the drop check against the bucket refused the upload, and 5 when the upload failed. For exit 4 and `--accept-drops`, see `deploy/README.md`, "refused: shard X has N records". `--timeout` (default 1 hour, 0 means no limit) stops a stalled upload. A failed upload of `changes.atom` or `NOTICE.md` alone is only a warning and exits 0. `deploy/README.md`, "Upload the feed to Cloudflare R2", has the details. When the service is stopped, use `docker compose run --rm --no-deps --entrypoint flare-pipeline pipeline upload` (or `upload --check`).

### A failed upload

When the upload fails, the run still publishes the feed in the volume, and the `feed` service serves it on `127.0.0.1`. The run summary has a line `upload error: ...`, and the log says `flare-hourly: run ended with exit code 5 (the feed was published in the local folder, but the upload failed)`. `flare-pipeline runs` shows the result `not_uploaded`. For a network or bucket error, you need not do anything: the next hourly run uploads all that is missing. When each run ends with exit code 5, look at the error line (for example a wrong bucket name or a token that was deleted). One error needs you, and a new run does not fix it: `upload: a file in the bucket has other bytes at the same path`. The log has a hint line after it. A bucket that is ahead of the volume ends the run with exit code 6 (the bucket holds a newer feed than the restored state; the state was not saved), before the run or after the publish. `deploy/README.md`, "Exit codes", codes 5 and 6, say what to do.

### Turn the upload off

1. In your config copy, set `enabled: false` in the `upload` block. Then run `make docker-rebuild`. This alone turns the upload off.
2. After that, you can remove the `COMPOSE_FILE` line from `.env`, and run `make docker-rebuild` again. Do not remove the line first: with `enabled: true` and no secret, each run stops with exit code 1 before it downloads anything, and publishes nothing.

## Stop, update and remove

- Stop: `make docker-stop` (`docker compose stop`). A run that goes stops without a publish (exit code 1), and the next start runs at once.
- Start again: `make docker-start`.
- Update to new code: `git pull`, then `make docker-rebuild`. It makes the same checks as `make docker-start`, builds the image again with new Go and Alpine base images (`docker compose build --pull`), and makes new containers on the same volume (`docker compose up -d --force-recreate`). A run that goes stops without a publish, and the new container starts a run at once.
- Rebuild before the `apps` shard: the first publish that carries the shard `apps` (the app guidance of `mapping/apps.yaml`) needs the new image. Run `make docker-rebuild` before it, or with it. An older pipeline does not know the shard. It either keeps publishing the stored `apps` rows unchanged, or, on a store without them, publishes a manifest without the shard. The feed then loses the app steps with no warning (the shard is too small for the drop check), and engines fall back to the general steps. The owner's app must also be rebuilt and installed (`make app`, `make install`), so that its engine reads the shard.
- Rebuild before the noise filters: the first publish with the feed noise filters (`docs/superpowers/specs/2026-11-09-feed-noise-filters-design.md`) needs the new image. Rebuild and install the app first (`make app`, `make install`), then run `make docker-rebuild`. The first run converts every OSV record again, so it is long and has a large delta, and the drop check refuses it (exit code 4) on the Debian shards and on `epss` and `severity`. Then run once `docker compose exec pipeline flare-pipeline run --accept-drops`. It is a run, not an upload: the publish check refuses before it writes. `docs/QA.md` section 4n has the steps.
- Remove the containers: `docker compose down`. The volume and the feed stay.

`docker compose down --volumes` deletes the volume with the database and the feed. Do not run it unless you want to start a new feed.

## Troubleshooting

### Each run fails with "read config: open /etc/flare-pipeline/pipeline.yaml: no such file or directory"

The log shows `flare-pipeline: read config: open /etc/flare-pipeline/pipeline.yaml: no such file or directory`, and each run ends with exit code 1.

With the current build, the folder in `FLARE_PIPELINE_CONFIG_DIR` has no file named `pipeline.yaml`. Rename your copy in that folder to `pipeline.yaml`; the next run reads it. When the folder itself was moved, deleted or made again, the container keeps the old folder: put the folder back in its place, then run `make docker-rebuild`.

On a container of an older build, the cause is another one. That build mounted the config file and not its folder. A `git pull` or a commit that changed `deploy/docker/pipeline.yaml`, or an editor that saved your copy as a new file, put a new file in place of the old one, and Docker Desktop kept the mount on the old, deleted file. To fix it, make the container again with the current build:

```sh
make docker-rebuild
```

`docker compose restart pipeline` also fixes it, but only until the next such change, as long as the container has the older file mount.
