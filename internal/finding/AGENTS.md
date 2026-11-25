# internal/finding: findings, tiers, alerts and actions

`Build` makes the finding records from the matches: the key (`key.go`), severity from the feed signals, the tier, the fix action, the end-of-life findings (`eol.go`) and the action groups (`actions.go`, `Group`). The package also has the alert rule, notifications, the daily summary, the 3-day reminder, the "Flare cannot see" alert, the banner (`banner.go`) and the output JSON (`output.go`). It never builds a command from feed text: see the landmine "Commands are never data" in the root `AGENTS.md`.

## Tiers (`tier.go`) and alerts (`alert.go`)

Tiers: `notify` (Today), `top`, `list`, `hidden`. These differ from the tier table of engine design 3.3 and the alert rule R69:

- `not_sure` high or critical with an unknown fix is `list`, unless the fix is unknown only because of `last_affected` (`Facts.FixLastAffected`): then `top`.
- `not_sure` on the Command Line Tools Python, not malicious or exploited, is `list` at most (owner decision).
- A certain critical flaw of a code dependency is `notify`, `list` when the Go call check proves no call, `top` when the lock file marks it dev (owner decision).
- An image package is `list` at most when the image is unused or has no fix, and an unused image does not alert, so a malicious package in a used image still alerts (R558). A flaw with `Facts.PullWaits` is `list` at most and does not alert.
- The engine of a host browser is due from `top`. No fix and an unknown fix count alike.

Alerts (R788, which changes R69): every new Urgent finding with a known fix alerts at once (`UrgentDue`: `Alerts`, or tier `notify` or `EngineDue` with no `lacksFix`), also when it is not a proven threat. An Urgent finding with no fix or an unknown fix does not alert (the convention `hide-only-on-evidence`); it alerts at the scan that sees its fix. It alerts once for each notify ID (R28), and again only when it is more urgent or its fix came, so a thing that is already in Urgent alerts only for a new flaw ID. The first scan does not alert; it records on channel `first`. `Alerts` is the proven threat (certain and malicious, or certain and exploited with a fix). Only a proven threat has the 3-day reminder, a new alert when its "Tomorrow" mark ends, and the sound.

The banner (`BannerFor`, R788) puts all alerts of a scan into one message. When every alert is new, it counts the cards of the Urgent tab, not the alerts: the engine gives it a map from finding key to card (the thing ID; for an entry of the Docker images group, the group ID `docker`), and an alert with no key in the map is a card of its own. One card gives the title and action of the most urgent alert; more give "<N> new urgent items" and "<top title>, and <N-1> more.". "<N> problems need action now" (the owner's words, R703) stays only for a banner with a 3-day reminder or the alert "Flare cannot see", and N then counts the alerts. `Banner.Threat` is true when an alert is malicious or exploited (a reminder too), because only such a banner plays a sound.

## Fix actions

- `FixOf(m)` is the one fix of a match; a moved target adds a step that names the records of the lower version.
- The fix is unknown (`check_advisory`) when the matched entry has no range (the hint `no_version_range` alone does not count), the version cannot be compared, or an inverted range leaves doubt. With a `last_affected` close and no open interval it sets `fix.last_affected` and says "No fixed version of <name> is known".
- Holders and overrides: a held npm or pnpm package names its holder first (`DepFix.TryFirst`), starts from the holder's next release when the holder pins its own version (`DepFix.Lockstep`), and keeps the override as the fallback. `ApplyLockstep` gives the moved holder's findings the plan's version, or `LockstepRefusedNote` when that version has a record. An override of `DepInfo.Overrides` that keeps out the fix gives no command and no hold, only a note (`DepFix.OverrideBlocked`). `OverrideKey` names `package.json` for a pnpm project that is not a workspace.
- Action groups: one per package copy, place and major line of fixes, one for a higher major; a line whose fixes cannot all be compared is split by fix version; each `last_affected` bound is its own action.
- `MarkPlace` of an image package is the image name with no tag and no digest. The action title of an image package follows the use of its image.

## Post-passes (the engine calls them)

- `ApplyRecordNotes` (`recordnotes.go`): `BundledNote` for an npm finding whose title names another npm package that the lock file does not list; `OtherOSNote` for a summary that names another system (the words of the cvelist `notMac` filter) and no macOS family word. Never for an image package or an end-of-life finding, and no tier or alert change.
- `ApplyAppGuides` (`apps.go`): the steps of the app's `apps` entry, else `BuiltInAppDefaults`. The one command is `brew upgrade --cask <token>`, never while an update waits for a relaunch. A copy with an App Store receipt gets App Store steps and no cask command.
- `brew.go` (`brew upgrade <name>` from `CellarFormula`), `gostd.go` (the Go version of a go.mod, `go mod edit -toolchain=goX`), `gopseudo.go` (`PseudoNote`), `gofiles.go` (the Dockerfiles with a golang base image in the go line note).
- `gotoolchain.go`: `ApplyGoToolchains` names the go.mod files whose `stdlib` uses a module cache toolchain; it says "no go.mod" only when the code area read every go.mod.
- `cltpython.go`: `ApplyCommandLineToolsPython` names another Python of this Mac (final, higher than Apple's, in support, with no shown flaw), else says to install one.
- `pulladvice.go`: `ApplyPullAdvice` sets `Finding.Pull`. Rule 1 `out_of_support`: the pull tag is a known product whose release the `eol` rows mark out of support. Rule 2 `rebuild_pending`: the tag was set after the first sight of the flaw on that tag (`Facts.PullWaits`, false for a malicious or exploited flaw of an image that a running container uses). The `rebuild_image` action then has no command, so an alert, the banner and `flare_finding` never say to pull.

The daily summary (`BuildSummary`, R789, which changes R69): it reads the findings of the Urgent and High tabs (tier `notify` or `top`, or `EngineDue`) and leaves a finding that alerts now to its alert (`alertDue`, R75). So its news are the new High findings, an Urgent finding with no fix (it never alerts) and an Urgent finding that only the first scan saw (a row on channel `first` does not count as told). A finding is new when its notify ID was never told or it is more urgent (R28). `NewUrgent` counts the news with an Urgent finding; the banner says "high" only when it is 0. `Open` counts the notify IDs of both tabs, so a High finding also keeps the weekly reminder going. A group alert records its High members too, so they are no news after it. `Summary.Top` (ordered by `SummaryRank`) is the title that the weekly reminder names. `Output.AreaScans` (`area_scans`): absent means each area at `generated`. `Output.Check` (`check`) is printed by a merge scan only and never saved.
