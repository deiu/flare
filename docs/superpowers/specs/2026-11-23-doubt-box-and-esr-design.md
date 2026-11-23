# The doubt box and ESR versions

Date: 2026-11-23. Status: approved by the owner on 2026-11-23 ("yes").
Follows `docs/superpowers/specs/2026-11-23-check-again-updated-design.md`.

## Intent

The Zen card says "Flare cannot tell which versions of Zen have this flaw"
and "May be behind on security fixes", and under it the check result says,
in red, "None of the 14 flaws is fixed yet." The owner: "I find there's a
contradiction there." The red box states as a fact what the engine only
suspects.

Of the 14 Zen flaws (Firefox 160.0.1 inside Zen), 7 have a second range
whose fixed value is written "ESR68.5" or "ESR68.6". Flare cannot read it, so
the match is `not_sure`, although the first range ("fixed 73" or "fixed 74")
proves that Firefox 160 is out of it. The other 7 have no version range.

## Goals

- A. A check result never states as a fact a flaw that Flare is not sure of
  (owner).
- B. Flare reads a range value "ESR<version>" as "<version>" (owner).

## Non-goals

- The advisories with no version range (option C). They need an owner
  decision on a new hiding rule (owner: "Let's try A and B").
- Feed or pipeline changes. B works with today's feed (my call).

## Design

A. The app (`app/Sources/FlareKit`):
- A check result "not fixed" or "partly" whose remaining flaws are not all
  sure (a flaw with `not_sure`, or no flaw list) shows the grey box of
  `UpdatedBox` with no "Updated" line, and the words "<n> flaw(s) may still
  be open:" or "<fixed> of <of> flaw(s) fixed. <n> may still be open:"
  (owner).
- When every remaining flaw is sure, the red box and its words of today stay
  ("None of the 2 flaws is fixed yet.", "1 of 3 flaws fixed. 2 are still
  there:") (owner).
- With an update, the "Updated to" line sits above, as today.
- A card with no check result and no update shows no box, as today (my call).

B. The engine (`internal/match`):
- In a range event, a value "ESR" followed by a digit is read without the
  "ESR" (my call on the exact form: only the upper-case prefix that the feed
  carries, followed by a digit).
- It is safe on both sides: Firefox 160 is above 68.6, so it is out of the
  range; an ESR copy at 68.5 is below 68.6, so it stays affected.
- The fix that the engine names for such a range is the version without
  "ESR" too (my call).
- `cacheVersion` goes up by one, so the stored matches are made again once.

## Left to the builder

- Where in `internal/match` the value is read (one place for both the range
  check and the fix).
- The Swift names, within the existing `UpdateNote` and `UpdatedBox`.
