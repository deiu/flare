# internal/dryrun: the agent dry run

`flare-harness dryrun prepare|finish|clean` (plan `docs/superpowers/plans/2026-11-11-dry-run-harness.md`). It copies the owner's repos and engine database into a run folder, where a real agent then works. Only the owner, or an agent that the owner asked for a run, starts it (root Landmines).

## The run folder

- It lives under the root (`~/.flare-dry-run`, or `--root`). A root where the engine walk of a chosen code folder would enter is refused.
- `work/` is the run agent's (`repos/`, `.cache/`, `report.md`, `problems.json`). Outside it: `bin/`, `data/`, `tmp/`, `gocache/`, `baseline.json`, `sources.json`, `settings.json`, `mcp.json`, `prompt.md`, `gitconfig`, `summary.json`.

## `Prepare`

- Makes the run with `os.Mkdir`; an existing one is refused.
- Copies the real engine database with `VACUUM INTO` through `openReal` (`immutable=1`, `mode=ro`, or a scratch copy in the run for a leftover WAL), so no read writes the real folder.
- Empties the scan state in the copy by `TableClasses` (`tables.go`). A test fails when `edb` has a table that it does not name. It rewrites the repo paths of `marks` and `thing_marks` to the copies.
- Picks the repos of the chosen updates (`--when`, default `today`, or `--repo`). None picked is exit 1.
- Snapshots every entry of each source repo into `sources.json`. Copies each repo with `cp -cR`, moves the worktree pointers into the copy, rewrites absolute links into the source, keeps other links and alternates, and blocks pushes. No git runs in a source repo.
- Fills the run's Go module cache from the owner's download cache, with no network.
- Writes `mcp.json` with the one sandbox server, `mcp --frozen-feed`, with the run's `TMPDIR`, `GOCACHE` and `GOMODCACHE`.
- Runs a recording baseline scan with `--frozen-feed --notify`. Not `--no-sync`: nothing would be covered. And a scan with neither `--notify` nor `--keep-state` saves no things, so no update could be done.

## `Finish` and `Clean`

- `Finish` runs the recording scan after and writes `summary.json` (each update before and after, the done rows, and the diff of each copy, made in Go with no git). It proves isolation: a new snapshot of each source equals `sources.json`, and no table of the real database names the run. Else exit 2.
- `Clean` keeps the reports and removes the rest; `--all` removes the run.
