# cmd/flare-engine: the engine CLI

The command that the app, an agent (`mcp`) and a person in a terminal run. The scan logic is in `internal/engine`. Without an override, `sync`, `scan`, `mcp` and `feed-check` read the owner's feed domain: read the root Landmines first.

## Feed flags

- `--feed` and `--pubkey` (on `sync`, `scan`, `mcp`) are overrides for tests and development. Empty, the engine uses the address and the keys of the build. With no key in the build it exits 1 and says to use `--pubkey`.
- A signed move of the feed that `sync` or `scan` stored goes before the build's address. `--feed` neither follows nor stores a move. `sync --reset` also clears a stored move.
- A manifest of the same feed with a lower seq is "not newer": `sync` prints a note and exits 0. `--reset` is only for a key that the feed does not accept, or to undo a move.
- `mcp --no-sync`: `flare_scan` scans with the stored feed data and sends no request. `--frozen-feed` (on `mcp` and `scan`) also sends no request but treats the stored feed as current, so coverage works and an update can be done. It is for the dry run only.

## Subcommands

- `sync`, `scan`, `mcp`, `mark`, `tomorrow` (puts one thing aside until a time, or `--clear`s it; no MCP tool), `summary` (`--record` records a due one), `folders set|exclude|show`, and `gocall` (the child process of the Go call check, not for people).
- Read-only, no lock, and no file made with no database: `last` (the saved output, for the app at launch; exit 6 when no scan has finished), `settings` (JSON for the app; the defaults with no database), `watchlist --format json` (the app keeps no copy of the lists), `feed-check`.
- `feed-check`: one `GET manifest.json` with the stored validator; writes nothing. Exit 0 for a verified newer seq of the stored feed, or any verified manifest while no feed is stored (with no database: 0 and no request); 8 for a 304 or a seq that is not higher; 4 for a bad signature or another key; 1 for another failure.
- `agent enable|disable|setup [--format text|json]`: the JSON gives the three setup texts apart, for the app's Agent Access tab.
- `worktrees on|off` sets `scan_worktrees` (off by default: the code scan skips linked Git worktrees). It takes the engine lock.
- `docker-events`: a long-lived stream for the app. It prints `{"type":"ready"}` once `GET /events` answers 200, then one line per event of the allow list (`docker.EventActions`), never `save`, `start`, `stop`, `die` or a name. No lock, no database. Exit 9 when Docker does not answer before `ready`; 0 at the end of the stream, of standard input or at SIGTERM.
- `scan --areas <one> --merge` with `--notify` or `--keep-state`: the app's Check again. It merges one area into the saved output and prints the block `check`. Exit 2 when `check.errors` is not empty, 6 when no saved output of this schema exists, 64 for a bad combination. It never counts for the blind alert.

## Marks and confirmations

- `mark --thing <id> --reason <text>` ignores a whole thing of the last saved scan; `--remove` shows it again. With `--app`, `--remove` also removes the agent's marks. `--app` works only with `--thing`.
- An ignore names the finding keys that the person saw with a repeated `--seen <key>` (required with `--app`; a usage error with `--remove` or `--key`). Exit 7: the saved thing holds a key that was not seen, and nothing was written.
- `mark`, `tomorrow`, `agent enable`, `folders set`, `folders exclude` and `worktrees` need a typed `yes` in a terminal. `tomorrow --app` skips it, for the Flare app only. `agent enable --app`, `folders set --app -- <folder> …`, `folders exclude --app -- <folder> …`, `worktrees on|off --app` and `mark --app --thing` skip it only when the parent process is the `Flare` binary next to the engine, with the app's identifier and signed by the engine's own team (`internal/agent/app.go`); else exit 5. So an ad hoc build such as `bin/flare-engine` refuses them.
- `folders set --app` and `folders exclude --app`: each argument is one folder, never split at commas; no folder clears the list. `folders exclude` stores the excluded folders (`excluded_folders`); the engine does not check that they lie in a code folder, the app does.

## Recording scans

- `scan --notify` records notifications as sent, and `summary --record` records the summary. The app runs them only when the switch "Notifications" is on, macOS allows Flare's notifications with a style other than None, and a display is awake.
- Every other scan of the app passes `--keep-state`. It saves the things, the done things, the progress, the follows of the marks and the end of a complete scan. It records no notified row, does not end the first scan or a Tomorrow mark, never records the blind alert, and gives no notification in the output.
- `--notify` with `--keep-state` is a usage error. A scan with neither (an agent, the harness, `flare_scan`) stays fully dry.
