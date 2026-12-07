# Record values that are not versions, and the Homebrew main action

Date: 2026-12-07. Status: approved by the owner on 2026-12-07 (owner: "yes").

## Intent and why

Three cards on the owner's Mac say "May be behind on security fixes" with "Check the advisory", and none of them is a real problem the person can act on (scan of 2026-12-07):

- **Cursor 3.31.15.** CVE-2025-64109 names the fixed version `2025.09.17-25b418f`, a build date of the Cursor CLI. CVE-2026-61613 names `03/31/2026`, the date of a fix in Cursor's Cloud Agent, which runs on Cursor's servers. Both are `version_not_comparable`. The app's versions are never dates, so neither record is about the app.
- **The repo foxy-local-stt-research, torch 2.14.1.** PYSEC-2022-43015 and PYSEC-2024-251 have a clean range (fixed 1.13.1 and 2.2.0), but their `versions` lists hold Git names such as `ciflow/slow/a837609`. One value that does not compare makes `Affects` return an error, so a clear "not affected" becomes `version_not_comparable`.
- **Homebrew.** The most urgent finding is sqlite 3.54.1 with no known fix (`check_advisory`), so the card leads with "Check the advisory", although `brew upgrade python@3.14` fixes another urgent finding of the same card.

The owner asked for generic rules, not a fix per app (owner, 2026-12-07).

## Goals

1. A range with an event value that is a calendar date does not match an installed version that does not start with a year. It is about another version line of the product (a CLI build, a server fix). Cursor 3.31.15 matches neither record.
2. A listed exact version that is not a version in the ecosystem matches only when it is the installed version as text (a leading "v" removed). It never makes the result an error. torch 2.14.1 gets its answer from the ranges: not affected.
3. For a Homebrew thing, when the action of the most urgent finding is `check_advisory` and a combined `brew upgrade` exists, the combined action is the main action and the advisory action follows. The effort follows the main action ("One command").

## Non-goals

- The per-product mapping key `date_versions` of the first proposal (replaced by goal 1, owner, 2026-12-07).
- Repos: the combined "Update the dependencies" action keeps today's rule (`docs/conventions/one-change-at-a-time.md`).
- The reason of the Homebrew card stays "May be behind": both findings of its top tier are not sure, which is true.
- No change in the pipeline or the feed format.

## Anti-goals

- A real flaw hidden. Goal 1 applies only when the installed version does not start with a year, so a product with calendar versions (IntelliJ 2024.3.1) compares as today. Goal 2 never hides a listed value that equals the installed version as text.

## Approaches

1. A mapping key per product (`date_versions: false` on `cursor`). Rejected by the owner: it fixes one app at a time.
2. A list of CVEs to skip. Misses the next record of the same kind.
3. Generic rules in the engine's matcher, from the record's own values and the installed version (chosen, owner, 2026-12-07). Evidence: in goal 1, the record's version text is a date and the installed version is not; in goal 2, two different strings cannot be the same version.

## The rules (my calls, for the builder)

- **A date value** is a whole event value of one of these forms: `YYYY.MM.DD`, `YYYY-MM-DD` or `YYYY/MM/DD`, optionally followed by a non-digit and more text (`2025.09.17-25b418f`); or `MM/DD/YYYY` or `DD/MM/YYYY`. The year is 1990 to 2099, the month 1 to 12, the day 1 to 31.
- **An installed version starts with a year** when its first run of digits is a number from 1990 to 2099 (`2024.3.1` starts with a year; `20240101` does not, because its first run has more than 4 digits).
- With a date value in any event of a range and an installed version that does not start with a year, the range is a miss (`false, nil`), before any compare.
- A fixed version that is a date value is never named as a fix for such an installed version (`ChooseFix`, the fix target walk).
- Goal 2 is in the `Versions` loop of `Affects`: when `version.Compare` fails for a listed value, the value is a hit only when it equals the installed version with a leading "v" removed from both; otherwise it is skipped with no error.

## Docs

- `internal/match/AGENTS.md`: one line for each rule.
- `docs/conventions/hide-only-on-evidence.md`: the two facts that count as evidence (a date value against an installed version that does not start with a year; a listed value that is not a version and differs from the installed version as text).
- `docs/DECISIONS.md`: one line (owner, 2026-12-07).

## Left to the builder

- Where the date test lives (`internal/match` or `internal/version`).
- The tests: table rows in `internal/match/affects_test.go` for both rules (Cursor's two values, IntelliJ 2024.3.1 against a date, `v2.14.1` listed against 2.14.1, a Git name listed beside a clean miss and beside a hit), and a row in `internal/things/things_test.go` for the Homebrew main action. Golden layer 1 cases if the golden set has an app or a PyPI repo case that fits.
