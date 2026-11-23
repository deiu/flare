# cmd/flare-harness: the harness CLI

Run it from the repo root. Reports go to `~/Library/Application Support/flare-harness/layer<N>/runs/` and dry runs to `~/.flare-dry-run/runs/`, never into the repo.

- `run`, `review`, `report` for layers 2 and 3. `review --who owner` needs a typed `yes` in a terminal. A layer 3 review writes the real engine database. A layer 2 or 3 run reads the owner's feed domain unless the build carries another URL (root Landmines).
- `dryrun prepare|finish|clean`: the agent dry run of `internal/dryrun`. `prepare --root` and `clean --root` take another root. `finish` exits 2 when the isolation proof fails, 1 for another error, 64 for usage. Only the owner, or an agent the owner asked, runs `prepare` against the real database.
- `gocall`: the hidden child of the Go call check.
