# Check again: "Updated" result

Date: 2026-11-23. Status: approved by the owner on 2026-11-23, with the
approach changed and approved again the same day.
Builds on `docs/superpowers/specs/2026-11-16-check-again-design.md` (ruling R674).

## Intent

The owner updated Cursor and pressed "Check again". The card said "None of
the 2 flaws is fixed yet." The update did work: Cursor went to 3.31.15. But
the two advisories give a "fixed" value that is not a version ("03/31/2026"
and "2025.09.17-25b418f"), so Flare cannot compare them, and no update can
clear them. The person sees a failure and has nothing to do (owner: "it's
frustrating to see something like this and not be able to do anything").

Flare must say that the update worked, that some flaws may still be open,
and give one tap to ignore them.

## Goals

- After an update, the card and the check result say "Updated to <version>"
  (owner).
- The flaws that stay are listed under a short line (owner: "more words does
  not always help").
- One tap ignores them (owner: "Go with one tap").

## Non-goals

- The date check (compare a date in "fixed" with the app's file dates). It is
  for later; a file date proves when the update was installed, not that the
  version holds the fix (my call, owner agreed by approving).
- Changes to the matcher, the tiers or the feed.
- The detail view does not show the update (my call).

## Anti-goals

- Flare never hides a flaw by itself after an update. Only the person's
  Ignore hides it (owner; convention `hide-only-on-evidence`).
- No long explanation (owner).

## Approaches

- First approach (approved, then dropped): the app compares the version of
  the thing at the press of "Check again" with the version after the check.
  It fails in the owner's own case: the event scan at 15:15 saw Cursor
  3.31.15 before the press at 15:16, so both versions were the same.
- Chosen approach (owner, 2026-11-23): the engine remembers the version
  change. A scan compares the version of each thing with the version of the
  same thing in the stored row, and records the old version and the time of
  the change. The card shows the update with no press, and the check result
  shows it too.
- Rejected: the update on the check result only, with the card as today
  (owner chose the card too).

## Design

Engine (`internal/things`, `internal/engine`):
- Each thing gets `version`: the one version of the thing itself, when all
  its findings agree on it. A finding of the app itself gives its component
  version. A finding of a browser engine inside an app (`App.HostProduct`
  set) gives the app's own version, which `match.Resolve` copies into the new
  field `App.HostVersion` (owner, 2026-11-23: "yes, add it"), so Zen and Arc
  get the update too. `componentID` leaves `HostVersion` out, as it leaves
  out `AppStore`, so no stored match is lost (my call). Repo, Docker,
  image and Homebrew things have none (my call).
- Each flaw of `flaw_list` gets `not_sure`: true when no finding of that flaw
  is `certain` (my call).
- When a scan builds a thing whose stored row has another non-empty
  `version`, the thing gets `updated_from` (the stored version) and
  `updated_at` (the time of this scan). When the version is the same, the
  thing keeps the `updated_from` and `updated_at` of the stored row. A thing
  with no stored row, or a stored row with no version, has neither (my call).
  So the first scan with the new build shows no update.
- Any change of version counts, also a lower version (my call; it is rare).

App:
- A card whose thing has `updated_at` and a `version` shows, under the title
  and with no press:

  ```
  ✓ Updated to 3.31.15 12 min ago
  2 flaws may still be open:
  ▪ CVE-2026-61613 High
  ▪ CVE-2025-64109 High
  [Details] [Ignore] [Check again]      [Open app]
  ```

- The time words are those of `checkedAgo` (my call).
- The second line says "may still be open" when any flaw in the list is
  `not_sure`, and "is still open" or "are still open" when none is (owner).
- A check result "partly" or "not fixed" of such a thing shows the same box.
  For "partly" the second line starts with the fixed count: "1 of 3 flaws
  fixed. 2 may still be open:" (owner).
- "Fixed", "no longer on the list" and "could not check" stay as today.
- "Ignore" is the button that the card has today, with its Undo note. The
  mark matches the thing, the flaw and the place whatever the version, so it
  lasts across later updates, and a new flaw brings the thing back (owner).
- The words go in `CheckWords`, like every other word of a check result.

## Left to the builder

- The exact Swift names, and the colors of the box within `Theme`.
- The tests, by the conventions under `docs/conventions/`.
