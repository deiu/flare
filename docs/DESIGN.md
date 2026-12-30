# Flare: design

The design philosophy of Flare: what the product promises, how the app looks, moves and speaks, and the owner's product decisions that hold. It holds principles, not the detail of each element. The detail is in the code (`app/Sources/FlareKit/Views/Theme.swift` for every color and size) and in the render tests.

## 1. The promise

Flare tells a developer what to fix first on this Mac, why, and how much work it is. A person opens the panel, sees the one thing to do now, does it, and closes the panel. Flare is calm while nothing needs the person.

## 2. Principles

1. **Things to do, not vulnerabilities.** One row is one update: one app, macOS, one Homebrew command, one repo, the Docker images. Counts of flaws are detail. The urgency tabs count updates, not advisories.
2. **One reason, one effort, one next step.** Each update says its strongest reason in plain words ("Used in real attacks", "Critical flaw", "Not sure"), how much work the fix is ("1 min", "1 command", "Code change"), and what to do.
3. **Doubt is said.** Flare never claims more than it knows. A match that is not proven says "Not sure". What Flare did not check is shown, never left out without a word. A finding is hidden only on evidence.
4. **Interrupt only for what matters.** A notification is for a new urgent finding with a known fix. The rest waits for the daily summary. No sound.
5. **Flare never runs a fix.** It shows the command and copies it; the person or their agent runs it. No text of the feed becomes a command, but for two checked names (`AGENTS.md`, "Landmines").
6. **The inventory stays on the Mac.** The scan and the match run on the Mac. Only the signed feed comes in.
7. **Quiet when all is well.** While Flare works fine, it shows no status line and no badge. Color and motion are for a state that needs the person.

## 3. Layout

- **One panel with two parts.** The list is on the left. The right part, the pane, shows the detail of what is selected. The panel hangs under the menu bar icon, 780 by 580 points.
- **Updates and Network stay apart.** A mode switch in the list column switches between `Updates` (software updates and advisories) and `Network` (outgoing network events and passive leak-surface checks). Network uses flow rows and a flow detail pane so runtime and data-leak findings never blend into vulnerability updates. Network stays quiet while nothing is flagged.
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

## 8. Product decisions

The owner's decisions that hold. A change of one is the owner's decision, as for a principle.

- **Scope.** A native macOS app for developers, on macOS 15 and later. Three scans: the tools on the Mac, the lock-file dependencies of the code folders, and Docker. A release is for Apple silicon only until an Intel build exists.
- **The success test** is correct findings on the owner's Mac and repos, with no false positives. The worst error is a false alarm that makes someone act now with no real threat.
- **The feed** is static signed files (a manifest and shards) behind a CDN. It carries no data that a person cannot act on: the pipeline filters it from a fact of the source record, never from a guess. The guidance of an app (update steps, description, links) is data in the feed, so a change needs no new build.
- **Trust comes from the build.** The engine takes its trusted keys and its feed address from its build, never from the folder of the pipeline. A notarized build uses the owner's personal Developer ID only.
- **Shards.** The engine downloads only the shards that it needs. The CDN logs can show which shards an IP address downloads; Flare has no accounts. Public words say "no names or versions", never "nothing about your Mac".
- **Agents.** The person's local agent may read the findings through the MCP server, after a warning. The findings can then go to the model provider of the agent: an accepted exception. A prompt that the person copies or opens in an agent app may hold the findings of one update. The person sends it; the app never does.
- **Urgency.** A vulnerable package that the code does not call, or a test-only tool, is a real finding with a lower urgency. A certain critical flaw of a dev dependency is High, with no alert. A host browser (Arc, Zen) matches through the browser engine that it ships, and its findings stay "not sure". A match rule is generic, never a fix for one app.
- **Advisories.** If Flare cannot tell whether the installed version is affected, or the version is affected and the data names no upgrade target yet, it lists the finding in Advisories, under its app, repo or Homebrew formula, so one place is one row with its flaws. It does not count toward an update, set its urgency or send a reminder. Flare checks it again on each scan. A flaw with a known remove or limit action (`remove_or_mitigate`) stays an update. When only advisories remain, Flare says there is nothing to fix right now, not that everything is up to date.
- **Network.** Flare catches network and data-leak risks automatically during normal scans with no extra macOS privileges, no manual CLI wrappers, and no System Extensions, so it works on a managed Mac with zero daily friction. Checks run locally on every scan: sensitive local services listening on all network interfaces (`lsof`), sensitive host mounts, `--privileged` flags and LAN-exposed service ports on running Docker containers, high-signal install-script patterns in `package.json` hooks and `setup.py`, automatic `folderOpen` tasks in `.vscode/tasks.json`, and hardcoded auth tokens or plaintext HTTP registries in `.npmrc` (with literal tokens redacted before storage or display). The menu bar app stays read-only and never runs a command. Network findings stay local to the Mac with no external lookup.
- **An update is done** only when Flare looked again and did not find it. The person can put a whole update aside with "Ignore". The marks of the person survive every cleanup of stored data.
- **Alerts.** The first scan never interrupts. Flare alerts once when it has had no new feed or no finished scan for 3 days.
- **A publish that loses many records of a shard is refused.** A loss that OSV marks as withdrawn passes. The owner accepts another loss for one run, by hand; a scheduled run never does.
- **Updates of Flare** come through Sparkle, and only a release build checks for them. The app checks every hour with its own probe. A new version gives a normal notification and a sign in the app.
- **Notifications** all have the macOS style "Persistent", and none plays a sound.
- **Agent fixes.** A fix that an agent can do has "Open in <Agent>" for the installed desktop agent apps (Claude, Grok Build, Cursor, Codex / ChatGPT), with the other installed agents and "Copy prompt" in its menu. Picking an agent remembers it. With no supported agent installed, the button is "Copy prompt". An app has an open button in its place.
- **The preview.** A `make app` build can hide findings from the panel for one launch, on the owner's argument `-FlarePreview`, so that the owner can see the empty states. It is the one exception to `docs/conventions/hide-only-on-evidence.md`. A notarized or released build cannot do it, and the preview changes no data.
- **The homepage** is `site/`, dark only, with no version number.
- **License.** Flare is open source under the MIT License. The name, the icon, the feed key and the update key stay the owner's.

## 9. How to change the design

- Change a token in `Theme.swift`, not a value in a view.
- A new look or a new state gets a render test, dark and light. Read the PNG.
- A change of a principle or a product decision above is the owner's decision. Write it here in the same change, and replace the sentence that it makes false. Do not add a dated entry: this file says what is true now, and the history is `git log`.
- Do not record the look or the words of one element here. The code and its test are the record.
