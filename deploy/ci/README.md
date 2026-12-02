# The feed workflow: the owner's steps

The workflow `.github/workflows/feed.yml` runs the pipeline on a GitHub runner. After the handover below, it is the one writer of the public feed. The Docker service of `deploy/docker/README.md` is then the fallback. Until the handover, the Docker service stays the writer, and the workflow runs only when you start it.

Spec: `docs/superpowers/specs/2026-11-09-feed-pipeline-in-ci-design.md`. Agents never start the workflow, never set a secret and never touch the bucket `flare-state`. You do every step on this page.

## How it works

- A run restores the state from the private bucket `flare-state`, runs the pipeline with `--publish-only` (it publishes the feed in the local folder and does not upload it), saves the state, uploads the feed to `flare-feed` with `flare-pipeline upload`, checks the bucket, and saves the state again.
- The first save comes before the upload, so the saved state is never behind the public feed (R839). If the runner dies after the upload and before the last save, the next run starts from the first save, publishes the next seq and uploads it.
- The state is `pipeline.db` with its `-wal` and `-shm` files, the feed folder and the cache. It goes up and down as one archive, so the database and its feed folder never come from two runs.
- The bucket keeps the newest 6 archives and one small object, `current`, that names the newest good archive. A run that publishes saves two archives, so the 6 archives cover about 3 runs, or 1.5 days at 2 runs a day. A failed upload of an archive leaves the old state in use.
- The first save runs only after a publish that worked (run exit code 0 or 2). The upload runs only after the first save worked. The last save runs after every run, also a failed one, except when the run or the upload ended with exit code 6 (the bucket holds a newer feed: a save would replace the good state). The job fails only after the last save, so you get GitHub's email and the next run starts where this one ended.
- The run history (`flare-pipeline runs`) shows the result `upload_later` for a run of the workflow, with no upload counts, because `flare-pipeline upload` records no run. The upload counts are in the Summary of the run on GitHub.
- The runs go one at a time (`concurrency: flare-feed`). A run in progress is never cancelled.
- The limits: the run has `--timeout` 60 minutes, a hard limit of 66 and a step limit of 70 (120, 126 and 130 for a `new_store` run). The first save has a step limit of 10. The upload has `--timeout` 20 minutes, a hard limit of 22 and a step limit of 25. The check of the bucket has `--timeout` 4 minutes and a step limit of 5, and the last save 10. The job limit is 140 minutes (200 for a `new_store` run): the sum of the step limits from the run to the last save, plus 20 minutes for the steps before the run, which have no limit of their own. While those steps stay under 20 minutes, no step limit can push the last save past the job limit.
- A run that you start by hand and that still waits is replaced when a scheduled run queues behind it (after Task 5). Only one run waits at a time.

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

Do this only after the first filtered publish of `docs/QA.md` section 4n (the feed noise filters, made by the Docker service with `--accept-drops`), and when a run of the Docker service reports fewer NVD lookups than its limit of 1,000. Then no CVE waits for its first NVD check. The count is `lookups=N` in the log line `msg="nvd sync"` of the run (`docker compose logs pipeline`). The Docker service of this Mac keeps running until you stop it in step 2.

1. **Install the tools** (one time): `brew install awscli zstd` (no harm when `zstd` is there).
2. **Stop the Docker service after a run has ended.** In the repo folder, run `docker compose logs --tail 20 pipeline` and look for "run ended". Then run `make docker-stop`. The copy must run with the service stopped, so that `pipeline.db`, `-wal` and `-shm` match.
3. **Check the config of the Docker copy.** The workflow must publish the same shards as the Docker service, or the drop check refuses the first run. Compare the three keys that decide the shards. The command names the config folder that `.env` sets in `FLARE_PIPELINE_CONFIG_DIR`, because the shell does not read `.env`; use your own folder if `.env` names another one:

   ```sh
   diff <(grep -E '^(osv_ecosystems|eol_products|legacy_signals):' "$HOME/Library/Application Support/flare-pipeline/docker/pipeline.yaml") \
        <(grep -E '^(osv_ecosystems|eol_products|legacy_signals):' deploy/ci/pipeline.yaml)
   ```

   It must print nothing. If it prints a difference, tell the agent, and do not go on.
4. **Copy the state out of the volume** into a new empty folder on the Mac. The folder must be empty, and outside the repo:

   ```sh
   mkdir ~/flare-state-export
   docker compose run --rm --no-deps -v "$HOME/flare-state-export:/export" --entrypoint flare-export pipeline
   ```

   The last lines show the last run of the copy. Check that `pipeline.db`, `feed/manifest.json` and `cache/` are in the folder. If `flare-export` is not found, build the image first with `make docker-build`.
5. **Send it to the bucket:**

   ```sh
   FLARE_STATE_CREDENTIALS="$HOME/Library/Application Support/flare-pipeline/state.credentials" \
   FLARE_STATE_ENDPOINT=https://927519f42875083d0eb4d3c8cbe4a1e1.r2.cloudflarestorage.com \
   deploy/ci/state.sh put ~/flare-state-export
   ```

   The first `put` is slow: the archive is large. It ends with exit code 0.
6. **Start one run by hand:** `gh workflow run feed`, or the Actions tab, workflow `feed`, "Run workflow" with `new_store` off. Open the run. It must publish the next seq after the one that Docker published, save the state, upload the feed, pass the "Check the bucket" step and save the state again. A failed step sends you GitHub's email; section 5 says what to do.
7. **Check the time.** The first runs show the real time of the restore and the two saves. A state archive holds all three parts: `pipeline.db` is the big one (about 1.1 GB on 2026-11-09), then the cache (about 125 MB) and the feed folder (about 40 MB). The rules: each save must stay well under its limit of 10 minutes, and the steps before the run step (the tests, the build and the restore) must stay well under 20 minutes. Read the times in the run log. If a save is near 10 minutes, or the steps before the run are near 20, tell the agent, and do not turn the schedule on.
8. **Delete the copy** when the run passed: `rm -rf ~/flare-state-export`. It holds the same data as the volume; it holds no key.
9. **Check the key.** After the run, sync an engine or the app (`flare-engine sync` or "Scan now"). There must be no key error: the key of CI is the trusted key.
10. **Then Task 5.** After the hand-started run passes and the Actions minutes fit (next section), tell the agent to prepare the commit that adds the schedule (05:17 and 17:17 UTC). You make that commit yourself. Leave the Docker service stopped from then on.

No writer runs between the hand-started run and Task 5: Docker is stopped, the workflow has no schedule, and the feed expires 48 hours after its last publish. Commit Task 5 within about 36 hours of the hand-started run, or start one hand run every 12 hours until then.

`docs/QA.md` section 4i has the checks of this handover as a list.

The first publish that carries the shard `apps` (the app guidance of `mapping/apps.yaml`) needs a pipeline that knows the shard. The workflow builds the pipeline from the commit that it runs, so it needs no rebuild. The Docker service does: before the handover, or before you use the fallback in section 6, run `make docker-rebuild`, or an older Docker pipeline either keeps publishing the stored `apps` rows unchanged or, on a store without them, publishes a manifest without the shard. The feed then loses the app steps with no warning (the shard is too small for the drop check), and engines fall back to the general steps. The app must also be rebuilt and installed (`make app`, `make install`), so that its engine reads the shard.

## 4. Check the Actions minutes

The repo is private. All the private repos of the account share 2,000 free Actions minutes a month. The spec expects 2 runs a day at 20 to 25 minutes each, about 1,200 to 1,500 minutes a month. A run that publishes saves the state twice, so add the time of one save to each run.

- Before Task 5: read the minutes of the hand-started run (the run page shows its time). Multiply by 60 runs a month. The result must stay well under 2,000, with room for other repos of the account.
- Each month after: open GitHub, Settings, Billing and plans, Usage, and look at the Actions minutes.
- When the minutes run out, the scheduled runs stop with no error. The feed then goes outdated 48 hours after the last publish (the signed `expires`). If you see the minutes near the limit, switch to the fallback (section 6) or pay for more minutes.

## 5. What a failure email means

GitHub sends an email when a run fails. Open the run and read the "Result" step.

- **Exit code 1 (of the run or of the upload):** a fatal error, the deadline or a stop. Read the log above it. A run that cannot read the bucket `flare-feed` (`the bucket could not be read`) also ends with exit code 1, before it downloads anything and before it uses a seq, so nothing is published and the state is as before. Check the bucket, the token of `FLARE_R2_CREDENTIALS` and `deploy/ci/pipeline.yaml`.
- **"The run ended with exit code 2":** one or more sources failed. The feed was published, and the steps after it ran as usual: the Result step names any of them that failed. A source that fails again and again needs a look.
- **Exit code 3:** another run held the lock. It cannot happen on a fresh runner. Tell the agent.
- **Exit code 4 (of the run or of the upload):** shards lost many records that OSV withdrawals do not explain, and the publish or the upload was refused. A loss that withdrawals explain passes by itself, and the summary names it with an `accepted:` line. Do not accept it without a look: the log names each shard (`refused: shard X has N records`), and the source lines show which source deleted the records. Check upstream that the records are really gone (for an OSV shard, the ecosystem on osv.dev). When the loss is real, start one run by hand with the input `accept_drops` on (below). Each scheduled run is refused until then, or until the counts come back upstream. A reset is a `new_store` run (below).
- **"The upload ended with exit code 5":** the feed was published in the local folder, but the upload failed. Both saves keep that state, and the next run publishes the next seq and uploads what is missing. No action unless it repeats.
- **"The state was not saved after the publish, so the feed was not uploaded":** the first save failed, so the upload did not run. The bucket keeps the older feed, and the last save tries again. The next run publishes and uploads again. Look at the "Save the state after the publish" step if it repeats.
- **"The upload step has no exit code":** the run was cancelled, or the runner stopped the step. (A slow upload ends with exit code 1 or 124 before its step limit.) The first save holds the published state, and the next run uploads what is missing.
- **"No state in flare-state":** the bucket has no `current` object. Run the handover again (section 3), or, if the state is lost, a `new_store` run.
- **"The upload ended with exit code 6":** the bucket holds a newer feed than the one this run published, or other bytes at the same seq. The run read the seq of the bucket before it used its own seq, so a second writer published during the run (for example, the Docker service of section 6, or `flare-pipeline upload` run by hand). The first save already moved `current` to the state of this run, and the last save did not run. Do this: (1) Disable the workflow: `gh workflow disable feed.yml`. (2) Find and stop the second writer. (3) If the newer feed came from Docker, do the handover of section 3 again. Else repair the state as for exit code 6 of the run (below). (4) Enable the workflow again. If a scheduled run comes before you act, it does no harm: it sees the other feed in the bucket, stops with exit code 6 before it uses a seq, and saves nothing.
- **"The run ended with exit code 6":** the bucket holds a newer feed than the restored state (the message says "the bucket holds a newer feed than this Mac"), or other bytes at the seq of the restored feed (the message says "another writer published that seq": stop that writer first, as for exit code 6 of the upload, above). The state that this run restored is behind the public feed, so the workflow did not save it. But `current` may still name that stale state, if an earlier failed run saved it. Do this: (1) Disable the workflow: `gh workflow disable feed.yml`. (2) Find the archive with the newest seq. The archive names are `states/<time>-<run id>-<attempt>.tar.zst` (the last save) and `states/<time>-<run id>-<attempt>-publish.tar.zst` (the first save), and hold no seq. For each of the newest archives, run `gh run view <run id> --log | grep "manifest seq="`: it prints the seq that run published (a run that published nothing prints none). The log of the failed run says the seq of the bucket. Take the archive of the run that published that seq: its last save, or its `-publish` archive when the last save is missing. (3) Extract it into a new empty folder: `zstd -dc <archive> | tar -xf - -C <empty folder>`. Check that `feed/manifest.json` is there. (4) Upload it with `state.sh put <empty folder>` and the environment of section 3, step 5 (`FLARE_STATE_CREDENTIALS` and `FLARE_STATE_ENDPOINT`). (5) Enable the workflow again: `gh workflow enable feed.yml`. If no kept archive has that seq, start a `new_store` run (below).
- **"the bucket holds a newer feed than this Mac" with another exit code (an older workflow):** the state is behind the public feed, for example after a state upload failed. First tell the agent: a newer good archive may still be among the newest 6 in `flare-state`, and pointing `current` at it recovers with no reset. The kept archives roll off after about 1.5 days at 2 runs a day. Only then start a `new_store` run.
- **"The state was not saved":** the last save failed. The run is fine. After a publish, the first save holds the published state, so the next run starts from it; it only lacks the rows of the files that the upload sent. The next upload finds in the bucket each of those files that the next feed still names. A file that only the lost seq named has no row, so no later upload deletes it; it stays in the bucket, unlisted and harmless. Without a publish, the next run starts from an older state. Look at the "Save the state" step. If a later run says the bucket holds a newer feed, first tell the agent: a newer good archive may still be among the newest 6 in `flare-state`, and pointing `current` at it recovers with no reset. The kept archives roll off after about 1.5 days at 2 runs a day. If the next run says the bucket holds a newer feed and no archive helps, start a `new_store` run.
- **"The old states were not pruned" (a warning):** the new state is saved. Old archives stay a little longer. No action.
- **"The check of the bucket ended with exit code 1 (exit 1: a file is missing, holds other bytes, or the bucket cannot be read)":** the feed was uploaded, but `upload --check` found a problem. Open the "Check the bucket" step. If the file is still missing after the next run, tell the agent.
- **Exit code 124:** the run passed its hard time limit (66 minutes, 126 for a `new_store` run), or the upload passed its hard time limit (22 minutes), and `timeout` stopped it. The state is still saved. Tell the agent.
- **"The run step has no exit code: it did not start, or it was cancelled or hit its time limit; see the steps above":** the limit of the run step (70 minutes) or a cancel stopped the step, or an earlier step failed. Read the steps above it. The state is still saved when the restore worked. A timeout means the run needs more than 60 minutes: tell the agent.
- **The tests failed:** the job stopped before it downloaded the state and before it signed anything. The public feed stays as it was. Fix the tests.

The `new_store` run: start it by hand with the input `new_store` on. It starts a new store after the seq of the bucket and makes a full run. It passes `--accept-drops`, because a new store has no NVD severities and its `severity` shard can lose more than 10%. A scheduled run never passes `--accept-drops`. Use it only when the state is lost or behind. It has 120 minutes of `--timeout` and a job limit of 200.

The `accept_drops` run: start it by hand with the input `accept_drops` on (`gh workflow run feed.yml -f accept_drops=true`). It is a normal run that passes `--accept-drops`, so it publishes and uploads the feed with the new counts. Use it only after you checked that the loss is real upstream, and that the `refused:` lines of the last failed run name only the shards you checked: `--accept-drops` accepts every drop of that run. Example: on 2026-11-24 OSV withdrew about 1,500 Debian records in one batch, almost all of `Debian:11`; the run deleted 1,542 Debian records, and the shard `debian-11` fell from 2,643 to 1,530 records. A pipeline with R785 lets a later loss of this kind pass by itself, because OSV marks those records as withdrawn: the run prints `accepted: shard <s> lost ... records, ... withdrawn upstream`, and an `accept_drops` run is needed only for a loss with no withdrawn mark. This does not cover the deletes that a pipeline from before R785 already stored: they are plain deletes.

## 6. The fallback to Docker

Use it when the workflow cannot run (for example, the Actions minutes ran out). Do not start the old Docker volume as it is: after CI moved the bucket ahead, every Docker run stops with "the bucket holds a newer feed", and `upload --accept-drops` refuses for the same reason. Bring the state back first.

1. Turn the workflow off: the Actions tab, workflow `feed`, "Disable workflow". Wait until no run goes.
2. Work in the repo folder. Run `git pull` and `make docker-build` first: the CI state was written by the code at the head of `main`, so the image must hold that code. The restore needs `aws` and `zstd` (`brew install awscli zstd`). Restore the current state into a new empty folder, with the same `FLARE_STATE_*` settings as the handover `put` (section 3, step 5):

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
5. Start the service: `make docker-start`. Its first run continues the feed at the next seq. Then `rm -rf ~/flare-state-restore`. `flare-import` does not copy the cache, so the first Docker run downloads every source again; that run is long.

Only when the state cannot be read (the bucket is lost): `make docker-start NEW_FEED=1` on an empty volume starts a new store after the seq of the bucket. Its first run is refused at the upload by the drop check, so run once `docker compose exec pipeline flare-pipeline upload --accept-drops`. This publishes a `severity` shard without NVD data until the NVD gap closes again.

Back to CI later: the same handover again (section 3): stop Docker, export, `put`, and start one run by hand.

Never let the workflow and the Docker service run together: two writers make two feeds.
