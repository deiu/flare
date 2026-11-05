# Brief D: "Focus", the style of A with the approach of B, and far less to read

The owner looked at options A (Queue), B (Next) and C (Console) in this folder (`project/Main.dc.html` is A, `project/OptionB.dc.html` is B). Owner's words: "I like the style of A but the approach of B. ... make it easier for users to better understand and navigate priorities, since now it's a lot of information and it feels overwhelming for most users."

Read `project/Main.dc.html` and `project/OptionB.dc.html` first. Keep A's visual language exactly: ground `#0f1115`, surface `#171a20`, borders `#262a33` / `#1f232b`, text `#e8eaf0`, muted `#9aa3b2`, labels `#8b94a3`, lavender accent `#c4b5fd`, peach `#f5b0a0` for urgent, dashed `#c9a79c` square for not sure, Inter plus JetBrains Mono, 14 px popover radius, 48 px rows. Keep B's approach: one "next up" card first, the rest waits.

## The model that removes the overwhelm (draw exactly this)

1. **Count things to do, not vulnerabilities.** The unit is one thing you update: one app, macOS, one Homebrew command, or one code repo. Vulnerability counts appear only inside a detail, never in the main view. Real numbers on the owner's Mac: 1,224 engine actions collapse to 79 things: 16 today, 24 this week, 40 later.
2. **Time words, not tiers.** Today (Flare would notify), This week (near the top), Later (the rest). Never show "notify", "top", "list", "hidden", "tier", "KEV", "CVE" in the main view.
3. **Plain reasons, one per thing, the strongest one only:** "Used in real attacks" (KEV), "Reachable from the internet" (exposed), "Critical flaw", "May be behind on security fixes" (not sure). Show at most one reason chip per row.
4. **Effort, so people can pick quick wins:** "Relaunch, 1 min" (app update), "Restart, about 20 min" (macOS), "One command" (Homebrew), "Code change" (dependency in a repo). Show it as a small muted label at the row end.
5. **Two places to act, never mixed:** "On this Mac" and "In your code". Code is grouped by repo: one row per repo, never one row per package.
6. **Progress, not a pile:** a small "1 of 4 done" line for Today on this Mac. A thing that the next scan no longer finds becomes done by itself, with a quiet check mark.
7. **Control without guilt:** next to the primary button, "Tomorrow" (moves the thing to tomorrow; never "Later", which is a section name) as the soft choice; "Not relevant…" lives in the detail only.
8. **Everything else is one quiet line or nowhere:** no tier counters, no 735 not checked, no MB. The footer is one line: "Checked 2 min ago · Feed this hour". Not checked inputs and errors live in a Health page in Settings; the footer shows a small warning only when it changes results (for example "Docker was not running: images not checked").
9. **Notifications:** one immediate notification only for "Used in real attacks" on something reachable; the rest arrive as one daily digest at a time the person chooses.

## Real data to use (literal; do not invent numbers or names)

Today, On this Mac (4):
- Update macOS to 26.7.2 · "Used in real attacks" · "Restart, about 20 min" (this is the Next up card)
- Update Chrome to 157.0.8103.38 · "Reachable from the internet" · "Relaunch, 1 min"
- Update Cursor to 3.1.2 · "Critical flaw" · "Relaunch, 1 min"
- Update Arc · dashed not-sure square · "May be behind on security fixes" · "Relaunch, 1 min"

Today, In your code: 12 repos. Show the first three as rows with placeholder names, each with its one known update, then "9 more repos" as a row:
- photo-tool · Upgrade Pillow to 13.0.0 · "Used in real attacks" · "Code change"
- web-app · Upgrade next to 15.5.24 · "Critical flaw" · "Code change"
- api · Update protobufjs to 7.5.5 · "Critical flaw" · "Code change"

This week: 24 things (one collapsed row with a chevron). Later: 40 things (one collapsed row).

Detail of Chrome (inside the detail only): "Fixes 583 security flaws, 64 critical", "Reachable from the internet: Chrome opens web pages", the fix "Update Chrome from its menu (Chrome › About Google Chrome), then relaunch", a copyable command `open -a "Google Chrome"` with Copy, "Show the 583 flaws" link, "Not relevant…" button. Flare never runs a command.

## What to draw: ONE artboard, 1440 x 900, file `project/OptionD.dc.html`

Four pieces side by side or in two rows on A's ground, each with a small uppercase label above it like A:
1. **Main state**: menu bar icon (the arc flare from project/IconOptions.dc.html, spark filled) and the number 4; the popover: header "Today" with "1 of 4 done on this Mac" (show Cursor as done, with a quiet check and struck text, so the progress line is true: then use "1 of 4 done"); the Next up card for macOS (B's card, A's style; primary button "How to update" in lavender, soft "Tomorrow"); then the remaining "On this Mac" rows; then the "In your code" section with 3 repo rows and "9 more repos"; then two collapsed rows "This week · 24" and "Later · 40"; the one-line footer.
2. **Detail**: Chrome, as described above, in A's detail layout.
3. **All clear for today**: the same popover after the Mac and code items are done or moved to tomorrow: a calm line "Nothing urgent today", a small summary "This week · 24, Later · 40", and nothing else loud.
4. **Notifications**: the daily digest ("Flare · 4 things on your Mac today. Quickest: Chrome, 1 min.") and one immediate alert ("macOS 26.7.2 fixes a flaw used in real attacks. Restart when you can.").

Design rules from the first brief still hold: dark, contrast at least 4.5:1, severity also by shape, 44 px targets, real `<button>` and `<a href>`, inline stroke SVG icons, no emoji, no gradients, no left-border cards.

## Files

Write only `project/OptionD.dc.html` in `/private/tmp/claude-501/-Users-deiu-dev-deiu-flare/5e6c2eed-d309-4dc4-a9d5-b2db84514e35/scratchpad/flare-ui/`, in the same skeleton and rules as the other artboards (keep `<script src="./support.js"></script>` exactly; root fixed at 1440 x 900; one `data-props` tweak for the accent; `$preview` 1440 x 900; classic JS `class Component extends DCLogic`). Do not edit canvas.json or the other artboards; do not publish; do not render.

## Reply

Under 250 words: what you drew, any place where the data forced a choice, and one risk.
