# The feed workflow: the owner's steps

The workflow `.github/workflows/feed.yml` runs the pipeline on a GitHub runner. After the handover below, it is the one writer of the public feed. The Docker service of `deploy/docker/README.md` is then the fallback. Until the handover, the Docker service stays the writer, and the workflow runs only when you start it.

Spec: `docs/superpowers/specs/2026-11-09-feed-pipeline-in-ci-design.md`. Agents never start the workflow, never set a secret and never touch the bucket `flare-state`. You do every step on this page.

## How it works

- A run restores the state from the private bucket `flare-state`, runs the pipeline, uploads the feed to `flare-feed`, and saves the new state.
- The state is `pipeline.db` with its `-wal` and `-shm` files, the feed folder and the cache. It goes up and down as one archive, so the database and its feed folder never come from two runs.
- The bucket keeps the newest 3 archives and one small object, `current`, that names the newest good archive. A failed upload leaves the old state in use.
- The state is saved after every run, also a failed one. The job fails only after the save, so you get GitHub's email and the next run starts where this one ended.
- The runs go one at a time (`concurrency: flare-feed`). A run in progress is never cancelled.
- `--timeout` is 60 minutes and the job limit is 90. For a `new_store` run they are 120 and 150.

## 1. Make the bucket and its token

The state bucket is private: no custom domain and no `r2.dev` address.

1. Log in: `npx wrangler login`.
2. Make the bucket: `npx wrangler r2 bucket create flare-state`.
3. Check that it has no public address: `npx wrangler r2 bucket dev-url get flare-state` must say that the r2.dev URL is disabled. If it is enabled, run `npx wrangler r2 bucket dev-url disable flare-state`. Also check `npx wrangler r2 bucket domain list flare-state`: it must list no domain.
4. Make a token (dashboard, R2 object storage, API Tokens, Manage, Create Account API token): permission "Object Read & Write", for the bucket `flare-state` only. Copy the Access Key ID and the Secret Access Key. The dashboard shows the secret only once. Use a token other than the one of `flare-feed`, so the token of the feed cannot read the state and the token of the state cannot write the feed.
5. Write them into a credentials file outside the repo, with mode 600:

   ```sh
   cd ~/Library/Application\ Support/flare-pipeline
   read -r "id?Access Key ID: "
   read -rs "secret?Secret Access Key: "
   (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' "$id" "$secret" > state.credentials)
   unset id secret
   ls -l state.credentials
   ```

   `ls` must show `-rw-------`. Never paste the values into a chat with an agent.

The account ID in the endpoint is `927519f42875083d0eb4d3c8cbe4a1e1`. It is not a secret. The endpoint is `https://927519f42875083d0eb4d3c8cbe4a1e1.r2.cloudflarestorage.com`.

## 2. Set the four secrets

Use the same `feed.key` that the Docker service uses: the `FLARE_SIGNING_KEY` path of `.env` when it is set, else `~/Library/Application Support/flare-pipeline/feed.key`. The engine trusts only that key. Run these in the repo folder. `gh` reads the value from the file and never prints it.

```sh
gh secret set FLARE_SIGNING_KEY < ~/Library/Application\ Support/flare-pipeline/feed.key
gh secret set FLARE_R2_CREDENTIALS < ~/Library/Application\ Support/flare-pipeline/r2.credentials
gh secret set FLARE_STATE_CREDENTIALS < ~/Library/Application\ Support/flare-pipeline/state.credentials
gh secret set FLARE_NVD_API_KEY
```

The last command asks for the NVD key. Paste it at the prompt. `gh secret list` shows the names and the times, never the values.

You accepted that the signing key lives in GitHub Secrets (2026-11-09). Any change to a workflow file on `main` can use it to sign a feed, so read each change to `.github/workflows/` and `deploy/ci/` before you merge it.

## 3. The handover from Docker

Do this only when a run of the Docker service reports fewer NVD lookups than its limit of 1,000. Then no CVE waits for its first NVD check. The count is `lookups=N` in the log line `msg="nvd sync"` of the run (`docker compose logs pipeline`). The Docker service of this Mac keeps running until you stop it in step 2.

1. **Install the tools** (one time): `brew install awscli zstd` (no harm when `zstd` is there).
2. **Stop the Docker service after a run has ended.** In the repo folder, run `docker compose logs --tail 20 pipeline` and look for "run ended". Then run `make docker-stop`. The copy must run with the service stopped, so that `pipeline.db`, `-wal` and `-shm` match.
3. **Copy the state out of the volume** into a new empty folder on the Mac. The folder must be empty, and outside the repo:

   ```sh
   mkdir ~/flare-state-export
   docker compose run --rm --no-deps -v "$HOME/flare-state-export:/export" --entrypoint flare-export pipeline
   ```

   The last lines show the last run of the copy. Check that `pipeline.db`, `feed/manifest.json` and `cache/` are in the folder. If `flare-export` is not found, build the image first with `make docker-build`.
4. **Send it to the bucket:**

   ```sh
   FLARE_STATE_CREDENTIALS="$HOME/Library/Application Support/flare-pipeline/state.credentials" \
   FLARE_STATE_ENDPOINT=https://927519f42875083d0eb4d3c8cbe4a1e1.r2.cloudflarestorage.com \
   deploy/ci/state.sh put ~/flare-state-export
   ```

   The first `put` is slow: the archive is large. It ends with exit code 0.
5. **Start one run by hand:** `gh workflow run feed`, or the Actions tab, workflow `feed`, "Run workflow" with `new_store` off. Open the run. It must publish the next seq after the one that Docker published, upload it, pass the "Check the bucket" step and save the state. A failed step sends you GitHub's email; section 5 says what to do.
6. **Check the time.** The first runs show the real time of the restore and the save. A state archive holds all three parts: `pipeline.db` is the big one (about 1.1 GB on 2026-11-09), then the cache (about 125 MB) and the feed folder (about 40 MB). The job limit (90 minutes) leaves 30 minutes after the 60 minutes of `--timeout`: check in the run log that the restore plus the save fit in that time. If they do not, tell the agent, and do not turn the schedule on.
7. **Delete the copy** when the run passed: `rm -rf ~/flare-state-export`. It holds the same data as the volume; it holds no key.
8. **Check the key.** After the run, sync an engine or the app (`flare-engine sync` or "Scan now"). There must be no key error: the key of CI is the trusted key.
9. **Then Task 5.** After the hand-started run passes and the Actions minutes fit (next section), tell the agent to prepare the commit that adds the schedule (05:17 and 17:17 UTC). You make that commit yourself. Leave the Docker service stopped from then on.

No writer runs between the hand-started run and Task 5: Docker is stopped, the workflow has no schedule, and the feed expires 48 hours after its last publish. Commit Task 5 within about 36 hours of the hand-started run, or start one hand run every 12 hours until then.

`docs/QA.md` section 4i has the checks of this handover as a list.

## 4. Check the Actions minutes

The repo is private. All the private repos of the account share 2,000 free Actions minutes a month. The spec expects 2 runs a day at 20 to 25 minutes each, about 1,200 to 1,500 minutes a month.

- Before Task 5: read the minutes of the hand-started run (the run page shows its time). Multiply by 60 runs a month. The result must stay well under 2,000, with room for other repos of the account.
- Each month after: open GitHub, Settings, Billing and plans, Usage, and look at the Actions minutes.
- When the minutes run out, the scheduled runs stop with no error. The feed then goes outdated 48 hours after the last publish (the signed `expires`). If you see the minutes near the limit, switch to the fallback (section 6) or pay for more minutes.

## 5. What a failure email means

GitHub sends an email when a run fails. Open the run and read the "Result" step.

- **Exit code 1:** a fatal error, the deadline or a stop. Read the log above it.
- **Exit code 2:** one or more sources failed. The feed was published and uploaded. A source that fails again and again needs a look.
- **Exit code 3:** another run held the lock. It cannot happen on a fresh runner. Tell the agent.
- **Exit code 4:** shards lost many records, and the publish or the upload was refused. Do not accept it without a look. A reset is a `new_store` run (below).
- **Exit code 5:** the feed was published in the local folder, but the upload failed. The next run uploads what is missing.
- **"No state in flare-state":** the bucket has no `current` object. Run the handover again (section 3), or, if the state is lost, a `new_store` run.
- **"the bucket holds a newer feed than this Mac":** the state is behind the public feed, for example after a state upload failed. Start a `new_store` run.
- **"The state was not saved":** the run is fine, but the next one will start from an older state. Look at the "Save the state" step. If the next run says the bucket holds a newer feed, start a `new_store` run.
- **"The check of the bucket ended with exit code 1 (exit 1: a file is missing, holds other bytes, or the bucket cannot be read)":** the feed was uploaded, but `upload --check` found a problem. Open the "Check the bucket" step. If the file is still missing after the next run, tell the agent.
- **"The run step has no exit code: it did not start, or it was cancelled or timed out; see the steps above":** the job limit (90 minutes) or a cancel stopped the step, or an earlier step failed. Read the steps above it. The state is still saved when the restore worked. A timeout means the run needs more than 60 minutes: tell the agent.
- **The tests failed:** the job stopped before it downloaded the state and before it signed anything. The public feed stays as it was. Fix the tests.

The `new_store` run: start it by hand with the input `new_store` on. It starts a new store after the seq of the bucket and makes a full run. It passes `--accept-drops`, because a new store has no NVD severities and its `severity` shard can lose more than 10%. A scheduled run never passes `--accept-drops`. Use it only when the state is lost or behind. It has 120 minutes of `--timeout` and a job limit of 150.

## 6. The fallback to Docker

Use it when the workflow cannot run (for example, the Actions minutes ran out). Do not start the old Docker volume as it is: after CI moved the bucket ahead, every Docker run stops with "the bucket holds a newer feed", and `upload --accept-drops` refuses for the same reason. Bring the state back first.

1. Turn the workflow off: the Actions tab, workflow `feed`, "Disable workflow". Wait until no run goes.
2. Restore the current state into a new empty folder, with the same `FLARE_STATE_*` settings as the handover `put` (section 3, step 4):

   ```sh
   mkdir ~/flare-state-restore
   FLARE_STATE_CREDENTIALS="$HOME/Library/Application Support/flare-pipeline/state.credentials" \
   FLARE_STATE_ENDPOINT=https://927519f42875083d0eb4d3c8cbe4a1e1.r2.cloudflarestorage.com \
   deploy/ci/state.sh get ~/flare-state-restore
   ```
3. Remove the old volume: `docker compose down`, then `docker volume rm flare_feed-data`. This is safe: the state is in `flare-state` and in the folder of step 2.
4. Copy the folder into the new volume with `flare-import`, as in `deploy/docker/README.md` step 4, with the folder mounted at `/import`:

   ```sh
   docker compose run --rm --no-deps -v "$HOME/flare-state-restore:/import:ro" --entrypoint flare-import pipeline
   ```
5. Start the service: `make docker-start`. Its first run continues the feed at the next seq. Then `rm -rf ~/flare-state-restore`.

Only when the state cannot be read (the bucket is lost): `make docker-start NEW_FEED=1` on an empty volume starts a new store after the seq of the bucket. Its first run is refused at the upload by the drop check, so run once `docker compose exec pipeline flare-pipeline upload --accept-drops`. This publishes a `severity` shard without NVD data until the NVD gap closes again.

Back to CI later: the same handover again (section 3): stop Docker, export, `put`, and start one run by hand.

Never let the workflow and the Docker service run together: two writers make two feeds.
