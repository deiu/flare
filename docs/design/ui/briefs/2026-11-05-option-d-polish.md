# Brief: polish option D ("Focus")

The owner approved the structure of option D and now asks: "make the UI prettier (more polished)". This is a visual pass. The model, the words and the data stay. The look must go from "a correct wireframe in dark mode" to "a Mac app that a designer shipped".

Folder: `/private/tmp/claude-501/-Users-deiu-dev-deiu-flare/5e6c2eed-d309-4dc4-a9d5-b2db84514e35/scratchpad/flare-ui/`

Read first:
- `BRIEF-D.md`: the model of D (things not flaws, time words, one reason, one effort, two places, progress, Tomorrow, the quiet footer, notifications). Every rule there still holds.
- `BRIEF.md`, the sections "Design rules" and the skeleton with "Rules that fail silently if broken". Those rules still hold, with the one change below about shadows.
- `project/OptionD.dc.html`: the current board. Edit this file in place (a backup is in `render/OptionD-before-polish.dc.html`).
- `render/D-before.png`: how it looks now.

## What looks unfinished now (fix each)

1. **The menu bar icon floats in space** with a grey diamond as the caret. Draw a real slice of the macOS menu bar above each popover: a thin dark translucent strip across the column, a few neutral status glyphs (Wi-Fi, battery, the time "Wed 5 Nov 14:52"), and Flare's flame with its badge in its place. The popover hangs from it with a proper caret or none (modern macOS menu bar extras usually have no caret; a small gap under the bar is fine).
2. **The popover is flat.** Give it the depth of a macOS popover: a slightly lighter surface, a 1px inner top highlight (for example `box-shadow: inset 0 1px 0 rgba(255,255,255,0.04)`), and one soft, large, low-opacity drop shadow (for example `0 24px 48px -12px rgba(0,0,0,0.6)`). This is the only allowed shadow style; it replaces "no drop shadows" from BRIEF.md for the popovers and the notification banners only.
3. **Rows have no identity.** Every row is text plus a small square. Add a 28 px rounded-square icon tile at the start of each thing row: a pastel-tinted tile (the tint at about 14% on the surface) with one inline stroke SVG glyph inside. Use generic glyphs, never brand logos: a laptop or a chip for macOS, a globe for Chrome and Arc (different tints), a cursor or code bracket for Cursor, a folder or a branch for each repo. Keep the severity shape: put the filled square (certain) or the dashed square (not sure) as a small badge on the tile corner, or keep it as a small marker; the shape must still read without color.
4. **Chips look like form fields** (a 1px grey border on every chip). Make reason chips soft tinted pills with no border: the text in the pastel, the background the same pastel at about 12 to 16%. One hue per reason, all with the same lightness and chroma: peach `#f5b0a0` for "Used in real attacks", apricot or a warm pastel for "Critical flaw", sky for "Reachable from the internet", sand `#c9a79c` for "May be behind on security fixes" (keep a dashed outline on this one so "not sure" also reads by shape). Check that the pill text keeps contrast 4.5:1 on its tinted background.
5. **Too many hairlines.** Every row has a top border, and the section labels add more. Use space and grouping instead: inset rows (8 px margin from the popover edge, 8 to 10 px radius, a subtle hover fill shown on one row as the hover state), hairlines only between sections, section labels quieter (sentence case or small caps, muted).
6. **Progress is only words.** Under "Today", next to or under "1 of 4 done on this Mac", add a small 4-segment progress bar (one segment filled in the accent, three empty).
7. **The Next up card is plain.** Give it presence without shouting: its own icon tile (larger, 36 to 40 px), the reason pill, the title, the effort with a small clock glyph, the lavender primary button with a small glyph, the quiet "Tomorrow" button. A very subtle accent-tinted border or surface is fine. No gradient.
8. **"This week" and "Later" are two heavy rows.** Make them one compact footer-like strip with two quiet tappable halves (each at least 44 px high), or two calm rows without the empty circles. Your choice; keep the counts 24 and 40.
9. **The detail view is uneven.** "Relaunch, 1 min" sits alone on a line, and the fix text is a long paragraph. Lay it out as: header with the Chrome icon tile; a small stat line with two figures (583 flaws, 64 critical) set as numbers with labels; the reason with its globe glyph as one line; the effort with its clock glyph; then "How to fix" as 2 short numbered steps ("Open Chrome › About Google Chrome", "Relaunch when it asks"), then the command block with Copy, then the line "Flare never runs a command." small and muted; then "Show the 583 flaws" and "Not relevant…".
10. **The notifications look like cards, not macOS banners.** Draw them as macOS notification banners: translucent dark material look (solid color is fine, no blur needed), 14 to 16 px radius, the app icon tile on the left, app name and time on one line, title and body, the soft shadow from point 2.
11. **The third column is half empty** and the "Idea" note is a grey paragraph. Balance the board: you may move the pieces (for example two popovers side by side and a third column with the detail, or the notifications under the all-clear view) as long as all four pieces stay and the board stays 1440 x 960. Put the idea note in a small, calm caption block; keep its text.
12. **Type rhythm.** Use a clear scale: 11 / 12 / 13 / 15 / 18. Titles 600, row titles 500, meta 400. Numbers in `font-variant-numeric: tabular-nums`. Keep Inter plus JetBrains Mono for the command only.

## Keep exactly

- Every word and number from the current board (titles, versions, reasons, efforts, counts, "Tomorrow", "Not relevant…", the footer line, the Docker warning, the notification texts), except the new step text in point 9.
- Ground `#0f1115`, the lavender accent through `{{accent}}`, peach for urgent, the dashed square for not sure, contrast at least 4.5:1, 44 px targets, real `<button>` and `<a href>`, inline stroke SVG only, no emoji, no gradients, no left-border cards.
- The skeleton: `<script src="./support.js"></script>`, `<x-dc>`, `<helmet>`, the `data-dc-script` block with the same `data-props` (accent and `$preview` 1440 x 960), root fixed at 1440 x 960. Do not edit any other board or `canvas.json`. Do not publish.

## Check your work by rendering

Run `./render/render.sh project/OptionD.dc.html "$PWD/render/D-after.png"` from the folder (it fills in the accent, removes the dc wrappers and screenshots with headless Chrome at 1440 x 960), then read the PNG. Iterate until nothing is clipped, nothing overflows the board, and each of the 12 points above is visibly fixed. Render at least twice.

## Reply

Under 200 words: what you changed, any place where you chose between options, and the final PNG path.
