# Flare: design

The design philosophy of Flare: what the product promises, and how the app looks, moves and speaks. It holds principles, not the detail of each element. The detail is in the code (`app/Sources/FlareKit/Views/Theme.swift` for every color and size), in the render tests, and in the prototype `docs/design/ui/mockups-2026-11-28/` (open `index.html`), which is the reference of the look.

## 1. The promise

Flare tells a developer what to fix first on this Mac, why, and how much work it is. A person opens the panel, sees the one thing to do now, does it, and closes the panel. Flare is calm while nothing needs the person.

## 2. Principles

1. **Things to do, not vulnerabilities.** One row is one update: one app, macOS, one Homebrew command, one repo, the Docker images. Counts of flaws are detail.
2. **One reason, one effort, one next step.** Each update says its strongest reason in plain words ("Used in real attacks", "Critical flaw", "Not sure"), how much work the fix is ("1 min", "1 command", "Code change"), and what to do.
3. **Doubt is said.** Flare never claims more than it knows. A match that is not proven says "Not sure". What Flare did not check is shown, never left out without a word. A finding is hidden only on evidence.
4. **Interrupt only for what matters.** A notification is for a new urgent finding with a known fix. The rest waits for the daily summary. No sound.
5. **Flare never runs a fix.** It shows the command and copies it; the person or their agent runs it. No text of the feed becomes a command, but for two checked names (`AGENTS.md`, "Landmines").
6. **The inventory stays on the Mac.** The scan and the match run on the Mac. Only the signed feed comes in.
7. **Quiet when all is well.** While Flare works fine, it shows no status line and no badge. Color and motion are for a state that needs the person.

## 3. Layout

- **One panel with two parts.** The list of updates is on the left. The right part, the pane, shows the detail of what is selected. The panel hangs under the menu bar icon, 780 by 580 points.
- **The pane is the one place for detail.** An update, the status of Flare and Settings all show in the pane. Flare opens no extra window for them. The only windows are the welcome of the first launch and "Keep open in a window", which holds the same panel.
- **A pane starts at its top.** A scroll by code happens only when the person asks for a place (a click on a notification, a row that they open).
- **One main action.** The bar at the bottom of the pane has one main button at its right. Other actions are quiet.
- **The tabs are urgency:** Urgent, High, Low. The most urgent update is first.

## 4. Look

- **Two schemes, one set of tokens.** Each token of `Theme.swift` has a dark form and a light form. A view never holds a color value of its own.
- **Grounds and text:** four ink levels for the grounds (`ink0` to `ink3`) and four text levels (`t1` to `t4`). `t4` is for marks and lines only, never for words.
- **One accent:** lavender (`accent`), for the main button, links and focus.
- **Color carries meaning, so it is rare.** Warm red only for what must take the person's attention: a proven threat (`attack`: a flaw used in real attacks, or a malicious package) and a critical flaw (`critical`, the same red; owner, 2026-12-10). The words and the glyph of the reason tell them apart. Green (`ok`) for fixed. Yellow (`aging`) for a warning about Flare itself. The ember light of the corner is the mark of the app, not a state.
- **Contrast is tested.** Words keep 4.5 to 1 and marks 3 to 1 on each ground where they show, in both schemes (`ThemeTests`).
- **Icons are real.** A row shows the icon of the app from this Mac. A thing with no icon gets a pastel glyph tile of its kind.
- **Text draws with no font smoothing**, as the prototype does, so the type is not heavy.
- **Edges fade.** A scroll view fades its content at an edge only where the content continues.

## 5. Motion

Little. A turning ring says that a scan or a check runs. The list glides only from one selected row to another. A first selection, a new pane and a new look show at once. Reduce motion stops the ring and the glides.

## 6. Words

- Plain, short words. Say what the person can do, not how Flare works.
- The list never shows scanner words ("CVE", "KEV", "notify", "hidden"). They are detail of one flaw.
- Say only what Flare knows. "Not sure" and "not checked" are honest words, not errors.
- Buttons are verbs with one meaning in the whole app: "Ignore", "Check again", "Next", "Done", "Copy".
- Docs, reports and commit messages are in simplified technical English (`docs/conventions/docs-in-simple-english.md`).

## 7. Platform

- A macOS menu bar app with its own status item and panel. Public AppKit calls only.
- It follows the appearance of the Mac, or the person's choice in Settings.
- Every action of the panel has a key, and each key is shown in a tooltip or a menu. Escape goes one step back, then closes the panel.
- VoiceOver reads each control by its role and its state. The drawn controls say what a native control says.

## 8. How to change the design

- Change a token in `Theme.swift`, not a value in a view.
- A new look or a new state gets a render test, dark and light. Read the PNG.
- A change of a principle above is the owner's decision. Write it here in the same change, and replace the sentence that it makes false. Do not add a dated entry: this file says what is true now, and the history is `git log`.
- Do not record the look or the words of one element here or in `docs/DECISIONS.md`. The code and its test are the record.
