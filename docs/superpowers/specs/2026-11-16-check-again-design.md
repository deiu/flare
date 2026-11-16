# Check again: check one thing after a fix

Date: 2026-11-16. State: approved by the owner on 2026-11-16 ("approved"). A builder check read it on 2026-11-16, and its points are written in.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

The owner fixes a thing that Flare shows, for example with `docker pull 'golang:1.25'`. Then the owner wants to know at once whether the fix worked. Today the only way is "Scan now" at the top of the popover. That runs a full scan, and after it the owner must look for the thing to see whether it left. The owner said: "I just want to be able to validate that a fix was applied and the finding is no longer there." **(owner)**

This work adds a "Check again" button to each thing. It checks that thing again and gives a clear answer: fixed, partly fixed, not fixed, or could not check.

## 2. Goals, non-goals and anti-goals

### Goals

- One button on the Next up card and in the detail view that checks one thing again **(owner)**.
- The check does not run a full scan **(owner)**. It scans only the area of the thing: `mac`, `code` or `docker` **(my call)**, with the engine's existing `--areas` flag.
- A clear answer for that thing, on the card and in the detail view (section 4) **(owner)**.
- When flaws remain, the answer names them **(owner)**.

### Non-goals

- The button does not run a fix. It only checks **(owner)**.
- No check on the rows of "Then" or of the whole list **(my call)**. The person opens the thing (card or detail view) to check it.
- No scan narrower than one area, for example one repo folder or one image **(my call)**. This can come later if a code area check is too slow.
- No change to "Scan now", to the event scans or to the daily safety scan.

### Anti-goals

- A thing must never show as fixed when Flare did not check it. A check that cannot read the place of the thing (Docker off, a code folder gone, an area failed) says "could not check" and changes nothing. This follows `docs/conventions/hide-only-on-evidence.md` and `docs/conventions/doubt-means-not-sure.md`.
- A check must not make the popover show less than before. The things of the areas that the check did not scan stay as the last full scan showed them.
- A check must not give the AI agent a partial picture. The saved output after a check still covers the whole Mac: the checked area is new, the other areas are from the last full scan (section 6).

## 3. The button row of the card

The owner looked at three mockups and chose this row **(owner)**:

| Place | Button | Look | Tooltip |
|---|---|---|---|
| 1 | Details | the main button, in the accent color, with the words "Details" (was "View finding") | "View finding" |
| 2 | Ignore | an icon button: an eye with a line through it (SF Symbol `eye.slash`) | "Ignore" |
| 3 | Check again | an icon button: a circular arrow (SF Symbol `arrow.clockwise`) | "Check again" |
| right | Copy prompt | as now | as now |

- Every button of the row has a tooltip **(owner)**.
- A card with no Ignore (the Docker group, R571) shows Details and Check again only **(my call)**.
- Each icon button has the same words as its tooltip for VoiceOver **(my call)**.
- The detail view gets a "Check again" button too **(owner)**. Where it sits in the detail view is for the builder, near the other buttons of the thing **(builder)**.

## 4. What the card and the detail view show

The owner looked at a mockup of the first four results and approved it **(owner)**. The fifth came from the builder check.

1. **Checking.** The circular arrow turns. The line "Checking <name>…" shows. The Check again button cannot be pressed again while it turns.
2. **Fixed.** A green line: "Fixed. <name> has no known flaws now." The progress line ("N of 10 fixed") counts it at once. A "Next thing" button takes the person to the next card. The fixed card stays until the person presses "Next thing" or leaves the card **(my call)**.
3. **Partly fixed or not fixed.** A red box above the fix steps. Partly fixed: "3 of 5 flaws fixed. 2 are still there:", then the flaws that remain, most urgent first, each with its ID, severity and "Exploited" when it is. Not fixed: "None of the 5 flaws is fixed yet." The buttons stay, so the person can fix more and check again.
4. **Could not check.** A grey line that says why, for example "Flare could not check this: Docker is not running. Start Docker, then check again." The card stays as it was.

5. **Left the list, not counted as fixed.** The thing is not in the list after the check, but the engine wrote no done row for it. The engine does this when the findings of the thing fell to hidden, when a mark covers them, or when the rules, the feed filter set or the worktree setting changed (`thingStep` in `internal/engine/things.go`). A grey line: "<name> is no longer on the list." It never says "Fixed" and the progress line does not count it **(my call)**.

- A flaw that the check finds and that the thing did not have before counts as a flaw that is still there **(my call)**. The red box then says how many flaws the thing has now.
- The Docker group card (R568) shows one entry at a time. Its check follows the entry that the card shows, and the result is the result of that entry; "Fixed" then shows the next entry of the group. In the detail view of an entry, the check follows that entry. The group itself never gets a result, because only entries get done rows **(my call)**. The check still scans every image of the Docker area. With the result of the entry, the card also says how many entries of the group still need action, for example "4 images still need action." **(owner, 2026-11-16)**
- The words of each result are in one place in the app, so that a test can check them **(my call)**.

## 5. How a check runs

- The area of a thing comes from its place: Mac things (apps, macOS, Safari, Homebrew, runtimes, extensions) scan `mac`, repo things scan `code`, Docker things (the group, an entry, an image) scan `docker` **(my call)**.
- A check is a real scan of that area with the stored code folders. The engine already keeps a thing of another area as "not checked" and never makes it done in such a scan (`internal/engine/things.go`, the `checked` rule), so a check cannot mark a thing of another area as fixed.
- A check records its result the same way as the other scans of the app: `--notify` when the switch "Notifications" is on and macOS allows it, else `--keep-state` (R669, R670) **(my call)**. So a fixed thing gets its done row and counts in the progress line.
- The answer for the thing comes from the scan output: the thing ID is in the done list (fixed), or the thing is still in the list with its flaws (partly or not fixed). A thing whose ID moved (R474) is found by its finding keys **(builder)**.
- A check and a full scan never run at once. When a scan runs, the check waits for it and then runs. When a full scan is pending, the builder may let the full scan answer the check **(builder)**.
- A check gets its own scan reason, "Check again", for the logs. The Health tab keeps the reason line of the last full scan (section 6) **(my call)**.

## 6. What the popover shows after a check

Today the engine saves its output (the one that `flare-engine last`, `mark --thing` and the MCP tools read) only after a scan of the whole Mac (engine design 12.4). The builder check found that this breaks a check: Ignore compares the seen keys with that saved output (R538), so after a check that is not "fixed" an Ignore fails with exit 7, and a restart shows a fixed thing again.

Decision **(owner, 2026-11-16)**: a check updates the saved output for the checked area only. This changes the rule of engine design 12.4 that only a scan of the whole Mac replaces the saved output; the owner chose it over a second store for checks.

- The engine writes the merged output in one step: the things, the findings, the not checked entries and the done things of the checked area come from the check; those of the other areas stay as the last full scan saved them **(owner)**.
- Only a check started by the app (a one-area scan with the stored code folders) merges. A scan with other folders, a harness run and a dry scan of an agent never write the saved output, as today **(my call)**.
- The header time "Checked …", the Health tab and its reason line stay those of the last full scan **(my call)**. The saved output records which areas each part came from and when, so that the agent can tell **(builder)**.
- After a restart, `last` gives the merged output, so a fixed thing stays fixed and Ignore works on the new keys **(owner)**.
- The merge goes in a ruling in `docs/superpowers/rulings.md` that names the change to engine design 12.4 **(my call)**.

## 7. What is left to the builder

- The look of the four results in the detail view.
- The exact layout of the result box on the card.
- How the engine merges the check's area into the saved output (section 6), and which other output fields (notifications, banner, progress) it must recompute.
- How long a check of the `code` area takes on the owner's Mac. If it is much longer than a few seconds, say so in the report; a narrower scan is a later change.

## 8. Verification

- Unit tests for the area of each place, the four results, the words, and the merge of section 6.
- `RenderTests` draw the card row and the four results.
- A new section in `docs/QA.md` with the owner's live check: fix a thing, press Check again, see "Fixed"; check a thing that is not fixed; check a Docker thing with Docker off; quit and start Flare and see that the fixed thing stays fixed.
