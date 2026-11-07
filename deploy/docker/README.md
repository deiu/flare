# Run the feed service with Docker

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

The container reads `deploy/docker/pipeline.yaml`. It has the defaults of `pipeline.example.yaml`, with every path under `/data` and the key at `/run/secrets/feed_key`. To use a file of your own (for example with a short `osv_ecosystems` list), copy `deploy/docker/pipeline.yaml`, change only `osv_ecosystems`, and set `FLARE_PIPELINE_CONFIG` to the path of the copy. Never point it at `pipeline.local.yaml` or `pipeline.example.yaml`: their paths are Mac paths, which fall under `/home/flare` in the container, outside the volume, so the data would be lost with the container. After a change, run `docker compose up -d --force-recreate`. This stops a run that goes (exit code 1, no publish), and the new container starts a run at once.

For the NVD lookups, `FLARE_NVD_API_KEY` goes into the `pipeline` service when it is set in the shell where you run `docker compose up`, or in a file `.env` next to `docker-compose.yml` (Git ignores it):

```sh
FLARE_NVD_API_KEY=your-key
```

The same `.env` file can also set `FLARE_SIGNING_KEY`, `FLARE_PIPELINE_CONFIG` and `FLARE_FEED_PORT` (the port on the Mac, default 8787). A `flare-pipeline serve` that still runs from the launchd setup holds port 8787 too: stop it, or set another port.

## 4. The first run: keep your feed or start a new one

A new empty volume starts a new feed at seq 1. An app that read your old feed refuses a lower seq until you run `flare-engine sync --reset` on each Mac. To keep the feed that your apps already read, copy the data of the launchd install into the volume one time, before the first `docker compose up`:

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

To undo it, delete the empty `pipeline.db`, `pipeline.db-wal` and `pipeline.db-shm` that a refused run made, if any, and rename the three files back. The old database is behind the Docker feed, so an app that read the Docker feed refuses its lower seq until `flare-engine sync --reset`.

## 5. Start the service

```sh
make docker-start
```

It runs `docker compose up -d` (which builds the image when it is missing) after the checks of `scripts/docker-guard.sh`. When a check refuses, the guard exits 1, and make shows `Error 1` and exits 2. It refuses:

- when Docker does not answer. Start Docker Desktop;
- while the launchd job is loaded, or when launchd gives no clear answer. It prints the `bootout` and `disable` commands;
- while the volume holds no `pipeline.db` and no feed folder, or does not exist. It prints the import command of step 4. Only `make docker-start NEW_FEED=1` starts a new feed on such a volume;
- when it cannot look into the volume (for example, the key file is missing).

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

## Stop, update and remove

- Stop: `make docker-stop` (`docker compose stop`). A run that goes stops without a publish (exit code 1), and the next start runs at once.
- Start again: `make docker-start`.
- Update to new code: `git pull`, then `make docker-rebuild`. It makes the same checks as `make docker-start`, builds the image again with new Go and Alpine base images (`docker compose build --pull`), and makes new containers on the same volume (`docker compose up -d --force-recreate`). A run that goes stops without a publish, and the new container starts a run at once.
- Remove the containers: `docker compose down`. The volume and the feed stay.

`docker compose down --volumes` deletes the volume with the database and the feed. Do not run it unless you want to start a new feed.
