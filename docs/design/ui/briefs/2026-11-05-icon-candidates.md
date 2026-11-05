# Brief: icon candidates for Flare

Flare is a small macOS menu bar app that tells a developer which security updates matter on their Mac and in their code. The owner does not like the current icon (a stroke flame, see `project/OptionD.dc.html`). Why: a flame reads as "hot" or "trending" (Tinder, Firebase), not as a security signal; at 16 px it becomes a blob; it has no clear idle and attention states.

The owner chose to see candidates. The lead direction is a **rising signal flare** (a flare is a signal you fire into the sky; the name says it).

Folder: `/private/tmp/claude-501/-Users-deiu-dev-deiu-flare/5e6c2eed-d309-4dc4-a9d5-b2db84514e35/scratchpad/flare-ui/`

Read first: `BRIEF.md` (sections "Design rules" and the skeleton with "Rules that fail silently if broken") and `project/OptionD.dc.html` (the approved app style: ground `#0f1115`, popover surface `#1a1e26`, text `#e8eaf0`, muted `#9aa3b2`, lavender accent `{{accent}}` default `#c4b5fd`, peach `#f5b0a0`, Inter, the menu bar slice it draws at the top of each column).

## Candidates (draw exactly these four)

1. **Arc flare** (recommended direction): a thin curved trail rising from lower left, ending in a small 4-point spark at upper right.
2. **Straight flare**: a short vertical trail (maybe two or three dashes, like a fired flare) with a spark or small burst on top.
3. **Burst**: a center dot with short rays. Risk to show honestly: it can look like the macOS brightness icon; draw it so the difference is as clear as you can make it (for example 4 long rays in a cross plus 4 short diagonal ones, not 8 equal rays).
4. **Shield with spark**: a simple shield outline with a small spark inside or on its top edge.

Each candidate must work as a macOS **template image**: one color, no fill tints, read at 16 px (draw the glyph in a 16 x 16 box with a stroke near 1.5 px at 1x). Each candidate has two states:
- **Idle** (nothing to do): the spark or key part hollow.
- **Attention** (something to do today): the spark filled, plus the count "4" to the right of the glyph, as in D.

## The board: ONE artboard, 1440 x 760, file `project/IconOptions.dc.html`

One row (or column card) per candidate, with a name and one line on the idea and its risk. For each candidate show:
- **Dark menu bar at real size**: a menu bar slice like D (Wi-Fi, battery, time), the glyph in its idle state, then the same slice with the attention state and "4". Real size: the glyph is 16 px.
- **Light menu bar at real size**: the same two states in black on a light menu bar (`#ececec`-ish), because template images invert in light mode.
- **Zoom**: the glyph at 64 px (4x) in both states, on the dark ground, so the owner can judge the drawing.
- **App icon**: a 128 px macOS app icon (rounded square, corner radius about 22.5% of the size, a quiet dark surface such as `#1a1e26` with a 1px lighter edge, the glyph in the lavender accent; peach only as a small second accent if it helps), plus the same icon at 32 px.

Add a small fifth reference entry, clearly labeled "Current", with the existing flame at real size and in the zoom only, so the owner can compare.

At the end, one short caption line with your pick and why.

## Rules

- All glyphs are inline SVG paths with `stroke` and `stroke-linecap="round"`; fills only for the filled spark state and the app icon surface. No emoji, no brand logos, no gradients except none. Contrast 4.5:1 for text.
- Same skeleton as the other boards: `<script src="./support.js"></script>` exactly, `<x-dc>`, `<helmet>` with the Google Fonts link, the `data-dc-script` block with `class Component extends DCLogic`, `renderVals()` returning `accent`, and `data-props='{"accent":{"editor":"color","default":"#c4b5fd"},"$preview":{"width":1440,"height":760}}'`. Root fixed at 1440 x 760.
- Edit only `project/IconOptions.dc.html` (new file). Do not edit other boards or `canvas.json`. Do not publish. Do not spawn subagents.

## Check by rendering

Run from the folder: `./render/render.sh project/IconOptions.dc.html "$PWD/render/icons.png"`. The script renders at 1440 x 960; the board is 760 high, so the bottom is empty ground. Read the PNG. Also crop and zoom on the real-size menu bar glyphs to check they read at 16 px (for example with `sips` or Python Pillow on the PNG). Render at least twice and fix what you see.

## Reply

Under 150 words: the four candidates in one line each, your pick, and the final PNG path.
