# Contributing to Flare

Thank you for your help. Flare is maintained by one person, so a small, clear change gets a fast review.

## Before you start

- For a bug, open an issue. Give the version (Settings, About), the steps, and what you expected.
- For a new feature or a large change, open an issue first. Then we agree on the design before you write the code.
- For a vulnerability in Flare, do not open an issue. Read `SECURITY.md`.

## The repo

`README.md` tells how to build and run each part. `AGENTS.md` is the map of the repo: the sub-systems, the rules and the checks. Each sub-system folder has its own `AGENTS.md`. Read the one of each folder that you change.

The rules for code, tests and docs are in `docs/conventions/`, one rule per file. The most important ones:

- A match is `certain` only on evidence. Missing data makes it `not_sure` (`docs/conventions/doubt-means-not-sure.md`).
- No data about the Mac of the user leaves the Mac. The one exception is agent access: the person turns it on, and the MCP server gives the findings to the agent on the same Mac (`docs/conventions/inventory-stays-on-the-mac.md`).
- Text from the feed never goes into a command. The few exceptions are names that pass strict checks (`AGENTS.md`, "Commands are never data").
- One change at a time: no refactor folded into a feature (`docs/conventions/one-change-at-a-time.md`).

## Checks

Run `make check` before you open a pull request. It runs the Go tests with the race detector, the Swift tests and the docs check. All three must pass.

A test that downloads a source runs only with `FLARE_LIVE=1`. Run it only for the source that you changed.

Do not run `make feed`, `flare-pipeline run` or the Docker service with a key that a release build trusts. Your own feed needs your own key (`README.md`, "Run your own feed").

## Pull requests

- One topic for each pull request.
- A commit message is one plain sentence that says what changed. The body says why, when that is not obvious.
- Add a test for a bug fix or a new rule.

## License

Flare is under the MIT License (`LICENSE`). Your contribution is under the same license.

The name Flare, the app icon, the homepage `flarescan.dev`, the public feed and its signing key, and the signed releases are those of the maintainer. A fork must use its own name, icon, feed key and update key.
