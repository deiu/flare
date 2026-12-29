# internal/things: things, fix plans and progress

A thing is one unit of update (app design D), built from the active findings in `things.go`: an app, macOS, Safari, Homebrew, a runtime, an extension, a repo, a `docker_entry`, or an `image` (an image package with no Docker use). This package never changes a finding. Reason and effort sentences are in `texts.go`.

## Rules that are not plain in the code

- A repo thing ID is `repo|<Location.Group>` when the scan set a group, else `repo|<Location.Repo>`. A repo thing keeps only code packages, so a repo with only Dockerfiles leaves the list.
- The reason comes from the findings of the highest tier. An exposed finding is reachable only at `top` or `notify`. `critical_dev` replaces `critical` when every certain critical flaw is in a dev dependency; a package with no dependency data counts as runtime.
- `IsAdvisory` takes a `check_advisory` finding out of updates and plans (unverified, or confirmed with no upgrade target), except a certain Docker finding that still names work (move to a supported tag, or remove an unused image). A `remove_or_mitigate` finding still makes an update. The engine keeps all active keys for the done check.
- A repo is `one_command` only when its whole plan is one command; a folded worktree counts its folder's commands again. An `update_app` of a copy with an App Store receipt is `app_store` whatever the entry says.
- The main action is the group of the most urgent finding (`MoreUrgent`, which the MCP server uses too). A repo or Homebrew leads with its combined action when that finding has a fix. Advisories of the same place link from the update through `thing_id`. `Advisories` makes one item for each app, repo or Docker entry, and one for each Homebrew formula (the formula name is in its key, since all formulas share one thing ID); each item lists its flaws, with a reason for each. In `Order` a thing with no active finding keeps its given place.
- `Thing.Version` is the installed version, set only when every finding gives one version (`thingVersion`). The engine finding of a host browser gives `AppInfo.HostVersion`, the version of its app, not its own; an older stored one has none, so the version stays empty. A repo, Docker, image and Homebrew thing has none, because each holds many products under one fixed ID. `Flaw.NotSure` is true when no finding of the flaw is certain.
- A new build stamps the things again by itself, so a thing that leaves at its first recording scan gets no done row; a rule change here needs no version raise.
- `Done` has `not_recorded` when a dry scan found it done. `IgnoredThings` gives the things of the marked findings that have no thing.

## The fix plan of a repo (`plan.go`, `manifest.go`, `cooldown.go`)

`Thing.Plan` has one folder for each lock file, main tree first, named relative to the group or repo folder (absolute when outside).

- With `scan_worktrees` on, a linked worktree folder with the same steps folds into the main folder as `same_in`; one that does not fold gets a `worktree_note` in words, with no command.
- A package with fixes in its own major and in another one is in an update or refresh step and in a major step.
- Lockstep: a holder that pins a held package to its own version is lifted to a version that fixes it (`liftLockstep`), with the override row as the fallback. `LockstepLifts` gives the same lifts to the engine, which refuses a lift whose version has a record.
- Overrides: the snippet key is `<name>@>=<from> <<to>`; pnpm uses `overrides:` in `pnpm-workspace.yaml` for a workspace, else `"pnpm": {"overrides"}` in `package.json`. `OverrideBlocked` packages are in no snippet.
- `note_packages` is set from the `noteList` names, never from the words of a note, so that the short plan of `internal/agent` can drop the notes of left-out packages.
- Checks: `npm test`, `npm run build` (or the pnpm ones) only when package.json has that script (`scriptChecks`).
- Cooldown: an npm step in a repo whose Dependabot file asks for a cooldown that `.npmrc` does not set gets `cooldown_commands` with `--before=<date>` (the scan date of `BuildAt` minus the days, a whole number of 1 to 365, never text of the file).
- The combined `brew upgrade` leaves out a name that fails `ValidFormulaName` or `ValidCaskToken`, and a step says so.

## The Docker images group (`docker.go`, `compose.go`)

- `IDOf` gives the entry ID of a finding. Entries are `docker_entry` things; the folder is never in a command. `Compose` puts them into the one group thing `docker`; `Flatten` gives the entries in its place for every reader by ID; `EntryActions` gives one action group per entry.
- No command loads a Compose base file of `extends` for a service that another file extends: each extending project file gets its own command, else a step.
- `docker.go` holds the reason codes `unused` and `build_only` and the effort codes `pull`, `remove`, `move_tag` and `wait_rebuild`.
- Pull advice has no command. An entry takes the rule 2 action only when all its findings have rule 2. A `from_pull` entry of rule 1 loses its `docker compose build --pull` command.
