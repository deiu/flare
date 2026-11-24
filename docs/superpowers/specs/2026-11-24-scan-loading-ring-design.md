# Scan loading ring: design

Date: 2026-11-24. Size: a small change.

## Intent

The owner wants a better loading widget while Flare scans the Mac. Today the
app shows the small system spinner in two places and nothing that moves in
the first-scan block. The owner chose option A of the mockups: a thin ring in
the accent color, which turns ("Accent ring").

## Where it shows

1. The "Scan now" arrow in the popover header (`ScanNowIconButton`): the
   ring takes the place of the system spinner.
2. The "Scan Now" button of the Health tab (`ScanNowButton`): the ring takes
   the place of the system spinner, next to "Scanning…".
3. The first-scan block of the popover (`MessageBlock` for `.firstScan`):
   while the scan runs, the ring takes the place of the magnifying glass in
   the tile. After a failed scan ("Flare could not finish its first scan.")
   the tile keeps the still magnifying glass, because no work runs.

`IconButton` draws the spinner for the header and also for the card's
"Check again". Both get the ring, so the app has one loading look (my call).

## The ring

- One SwiftUI view, drawn with shapes, as `UrgentProgressLine` is: a full
  circle in `Theme.softFill` (the track) and an arc of about a quarter in
  `Theme.accent` with round ends, which turns once in about 0.8 seconds.
- Sizes: about 13 points in a button, about 18 points in the 36 point tile.
  The line is about 2 points thick in a button, 2.5 in the tile.
- It follows the light and dark colors of `Theme`, as the system spinner did.

## Reduce motion

- Header arrow and "Check again": as today, the glyph stands still and the
  button says "Scanning…" or "Checking…" in words (R674).
- Health tab button: the ring stands still next to "Scanning…".
- First-scan block: the tile keeps the still magnifying glass.

## Approaches

- A. Accent ring (chosen by the owner): calm, close to macOS, reads as
  loading at once.
- B. Twinkling spark, C. radar sweep, D. comet with a trail: shown in the
  mockups and not chosen. The owner said "option A for now", so another
  style may come later; one ring view keeps that change in one place.

## Non-goals

- No change to the menu bar icon, the welcome window (it has words only) or
  the progress of the scan (Flare does not know how far a scan is).
- No change to when a scan shows as running (`ResultSteps.showsScanning`).

## Left to the builder

- The exact arc length, speed and line widths, within the numbers above.
- The file of the ring view (`app/Sources/FlareKit/Views/`), and the rulings
  and `app/AGENTS.md` lines that the change makes false.
