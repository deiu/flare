# internal/match: match rules

Product resolve (`resolve.go`), whether an installed version is in an OSV range and with which confidence (`affects.go`, `match.go`), and which fixed version to recommend (`fix.go`).

- Inverted ranges: only the pairs that close above where they open count, and each can prove a hit. With no hit, an inverted range makes the match `not_sure` with `range_inverted`, also next to a range that misses. A fixed version that only an inverted pair names is not a fix.
- The finding sets `Fix.Unknown`, never `ChooseFix`. `LastAffectedBound` says when the interval that holds the version closes with `last_affected` and no holding interval is open; the finding then sets `Fix.Unknown` with `Fix.LastAffected`.
- `TrimCoveredVersions` (`trim.go`) drops each listed version that the ranges of the same entry already prove with no doubt, with the matcher's own range check, for the slim feed. It returns a Homebrew entry unchanged.
- `target.go`: `MatchAll` walks the fix of a code package past each version that a record of the package affects with proof, in the major line of the fix and at most 10 moves, into `Match.Target`. `Fix.WithTarget` makes it `Fix.Version` with `Fix.Lowest` and `Fix.StillHas`; `Fix.OwnVersion` gives the fix of the flaw itself. `Fix` holds a slice, so compare it with `reflect.DeepEqual`.
- `ProvenAt` checks one version: the IDs of the records that affect it with proof, and whether one is malicious. The engine uses it too.
- `Target.NeededBy` and `NeededByVersion`, and the same on `Fix`, are set only by the engine's go.mod require pass, never by `MatchAll`, and are never stored in a match row.
- A date value (`date.go`: `YYYY.MM.DD`, `YYYY-MM-DD`, `YYYY/MM/DD`, a suffix after a non-digit allowed, or `MM/DD/YYYY`, `DD/MM/YYYY`; two-digit month and day; year 1990 to 2099) in any event of a range makes the range a miss for an installed version that does not start with a year, before any compare. `ChooseFix` never names such a date as the fix. A calendar version (`2024.3.1`) compares a date as a version.
- A listed value of `Versions` that does not compare is a hit only when it is the installed version as text, a leading "v" removed from both; otherwise it is skipped with no error.
- `eventValue` (`affects.go`) reads a range value "ESR68.6" (a Firefox second range) as "68.6": only the upper-case "ESR" with a digit after it. Every read of an event value for a compare goes through it, and `ChooseFix` and the fix target walk (`nextTarget` in `target.go`) read each fixed version through it, so the named fix has no prefix.
