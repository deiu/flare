# Flare: engine and test harness design

Date: 2026-11-04
Status: approved by the owner on 2026-11-04 (builder check done)

This document adds to the main design, `docs/superpowers/specs/2026-11-03-flare-design.md`. The main design stays valid. Read its sections 6.2 (engine), 7 (alert rules), 8 (finding record), 9 (verification) and 11.1 (resource use) first. This document states only what is new or what changes.

Marks used in this document (same as the main design):

- **(owner)**: the owner decided this.
- **(my call)**: the author decided this during the design talk. The owner can change it.
- **(builder)**: the builder decides this.
- **(pipeline ruling)**: a rule that came from the pipeline build (`docs/DECISIONS.md` section 5). The engine must follow it.

## 1. Intent

The engine finds which known vulnerabilities affect the owner's Mac, code and Docker images, and how urgent each one is. The test harness measures how correct the engine is, so that the owner can trust it.

The owner's words: the worst outcome is a false positive that makes someone "take action if there's no actual threat. Panicking and losing time must be avoided." **(owner)** Thus the harness exists mainly to find false alarms before the owner sees them in the app.

## 2. Goals, non-goals and anti-goals

### Goals

1. All three scans of the main design in the first version: tools on the Mac, code dependencies, Docker. **(owner)**
2. A test harness with a golden set in three layers (section 4). It runs before the engine is called done, and it guards against regressions after that. **(owner for the golden set, my call for the layers)**
3. Each finding shows its blast radius (how far the problem reaches), so that the developer can judge it. **(owner)**
4. The user can mark a finding as irrelevant, with a reason. **(owner)**
5. The user's local agent can read Flare's findings and notifications, help the user understand them, and help the user act on them (section 12). **(owner, added 2026-11-04)**

### Non-goals

- A polished command line output. The engine command line is for the harness and for debugging only. The UI comes soon after the engine. **(owner)**
- A call check (does the code call the vulnerable function) for npm, Python and images in the first version. **(my call)** See section 5.3 for Go.
- Sync of private test results between the owner's Macs. **(owner)**

### Anti-goals

The engine fails, even if it works technically, if:

- It makes the developer act now when there is no real threat. **(owner)**
- It hides a real finding because of the blast radius. Blast radius changes the urgency. It never removes a finding. **(my call)**
- Private inventory (the names of the owner's repos, apps or packages) goes into the Flare Git repo. **(owner, from the main design anti-goal)**
- The user's agent can hide a KEV or malicious-package finding. **(my call)**

## 3. What counts as an error

### 3.1 Error levels

Errors count by how urgent Flare made them look. From worst to least bad **(owner for "false alarm is worst", my call for the levels)**:

| Level | Error | Example |
|---|---|---|
| E1 | A wrong notification | Flare notifies for a CVE that does not affect the installed version |
| E2 | A wrong item at the top of the list (KEV, exposed or critical) | A `certain` critical finding for a version that has the fix |
| E3 | A wrong urgency on a real finding | A test-only dependency shown with the urgency of a runtime one |
| E4 | A wrong low item in the list | A `certain` medium finding that does not apply |
| M | A missed finding | A reference tool finds it, Flare does not |

E1 to E4 are false positives in the sense of main design section 9, plus E3, which is new. M is the missed finding of main design section 9.

### 3.2 A real finding that is not urgent

A package version in the vulnerable range that the code does not call, or that is only a development or test tool, is a real finding. It is a potential risk, because the code can call the function later. It is not a false positive. Flare shows it with a lower urgency. **(owner)**

If Flare gives such a finding a high urgency, that is an E3 error.

### 3.3 Urgency as a value

The main design gives urgency only as "notify or not", "in the list or not" and a sort order. The harness and the marks need one value that they can compare. Each finding gets one urgency tier **(my call)**:

| Tier | Meaning | From main design 7.2 and 7.4 |
|---|---|---|
| `notify` | Notify, and put at the top of the list | KEV, malicious package, critical and exposed (with the rules for code dependencies in main design 7.2 and for images in section 5.4) |
| `top` | No notification, near the top of the list | Critical, not exposed; or `not_sure` high or critical (with the "not sure" label) |
| `list` | In the list | High, medium, unknown; or a finding that the blast radius lowers (for example a development dependency) |
| `hidden` | Not in the list | Low; `not_sure` medium, low or unknown |

Order: `notify` > `top` > `list` > `hidden`. Inside a tier, the sort order of main design 7.3 applies (KEV, exposed, severity, EPSS).

- A finding that the blast radius lowers (a development dependency, or a Go function that is not called) drops from `notify` or `top` to `list`. KEV and malicious packages never drop. **(my call)**
- E3 means: the tier is wrong for a real finding.
- "More urgent" (section 6.3) means: a higher tier, or a new KEV entry, or a higher severity, or a change from not exposed to exposed.

## 4. Test harness

### 4.1 Golden set

Three layers. **(owner for the golden set and for layer 3 content, my call for the split)**

**Layer 1: made-up test inputs (in Git)**

- Small hand-written inputs, each aimed at one rule: lock files, `Info.plist` files, a Homebrew Cellar tree, VS Code and browser extension folders, Dockerfiles, a small image or an extracted image file system, a listening port list.
- Cases that layer 1 must cover at minimum:
  - A version in the range, a version just out of the range, the exact fixed version, a `last_affected` boundary.
  - A fix only in another major (the engine must say "upgrade to a supported major", never a lower major).
  - A possible backport (`not_sure`). Section 5.5 says when a backport makes a match `not_sure`.
  - A malicious package (`MAL-` record).
  - A development dependency and a runtime dependency of the same package.
  - A direct and a transitive dependency.
  - Each confidence hint: `partial_version_range`, `no_version_range`, `mapping_not_exact` and the Homebrew hints.
  - A version string that cannot be compared.
  - An app that the mapping does not know (it goes in the "not checked" list, not in the findings).
  - Firefox and Firefox ESR, Chrome Stable and Chrome Extended Stable.
  - A feed with a bad signature, a changed file, and a seq that goes backward.
- Each input has a file with the expected findings, including the confidence and the urgency.
- The inputs run against a small frozen feed in Git, not the live feed, because the live data changes every hour. **(my call)**
- The frozen feed is signed with a test key that is in Git. It is never signed with `feed.key`. **(my call)**
- How the frozen feed is made (written by hand, or cut from a live feed by a small tool) is **(builder)**.
- Layer 1 runs with every `go test ./...`. A finding that is new, missing, or at a different confidence or urgency fails the test. **(my call)**

**Layer 2: public projects with known problems (list in Git)**

- Public projects that are vulnerable on purpose, for npm, Python and Go, each at a fixed commit. Old Docker images, each by digest (at least one old Debian and one old Alpine). The choice of projects and images is **(builder)**.
- Git keeps only the list (URL and commit, or image and digest). The harness downloads them on each Mac.
- They run against the live feed.
- The review file for layer 2 is in Git. It holds only public names.

**Layer 3: the owner's Mac and repos (never in Git)**

- The real Mac and the owner's repos, personal and work. **(owner)**
- The results and the review file stay on each Mac. They are not synced between Macs. On a new Mac, the owner reviews the same findings again. **(owner)**
- The location of the layer 3 files on the Mac is **(builder)**, outside the repo.

### 4.2 Reference tools

Layers 2 and 3 compare Flare with these tools **(main design section 9, with changes by my call)**:

| Area | Tool | State on this Mac (2026-11-04) |
|---|---|---|
| npm | `npm audit` | installed (npm 11.17) |
| npm, PyPI, Go, images | `osv-scanner` | installed (2.7.0) |
| Go | `govulncheck` | not installed; the builder installs it with `go install` |
| Homebrew formulae | `brew vulns` | installed |
| Docker images | Docker Scout | installed (1.23.1); it can need a Docker login |

Dependabot cannot run on the Mac. It is a manual check only, for repos that have it on GitHub. **(my call)**

Tools that are not on the Mac are skipped, and the report says which tools were skipped.

### 4.3 Comparison

- Before the comparison, the harness joins IDs across tools. One vulnerability can have a CVE ID, a GHSA ID and an OSV ID. Two tools that report different IDs for the same vulnerability and component agree. **(my call)**
- The comparison key is the finding key (section 6.1) without the location detail that a tool does not give.
- Each difference has one of these types:
  - **Flare only, certain**: Flare says `certain`, and no reference tool agrees. This is a possible false alarm.
  - **Flare only, not sure**: Flare says `not_sure`, and no reference tool agrees.
  - **Missed**: a reference tool finds it, and Flare does not.
  - **Urgency differs**: all agree on the finding, but the severity or the fix differs.

### 4.4 Review

- The builder (the agent that builds Flare) reviews every difference. For each one, it writes the verdict and the reason, with links to the source records as proof. **(owner)**
- The owner checks only the "Flare only, certain" differences, because those are the possible false alarms. **(owner)**
- Verdicts: `flare_wrong` (then the rule or the mapping is fixed), `tool_wrong` (with the reason), `accepted` (both are right in their own terms, for example a backport that the tool does not know).
- A reviewed difference does not show again, until the finding changes (section 6.1). **(my call)**
- One verdict can cover many differences that have the same cause. A review can target one finding key, or a pattern: one vulnerability ID in all places, one component in all places, or one image digest. Example: one old image gives 300 differences because Docker Scout reads a different distro tracker; one pattern verdict covers them all. **(my call)**
- The builder's review is enough for every type of difference except "Flare only, certain". For those, the owner's check is required before a layer 2 or layer 3 run passes. Thus the engine plan has one owner checkpoint before the engine is called done. **(owner, from the review split)**
- When a false alarm is fixed, a layer 1 test case is added for it, so that it cannot come back. **(my call)**

### 4.5 Report

After each layer 2 or layer 3 run, the harness writes a report **(my call)**:

- The number of errors at each level (E1 to E4) among reviewed differences.
- The missed findings for each reference tool.
- The `not_sure` rate: `not_sure` findings divided by all findings.
- The list of differences that are not reviewed yet, "Flare only, certain" first.
- The reference tools that were skipped.

A run passes when it has no unreviewed "Flare only, certain" difference and no difference with the verdict `flare_wrong` that is still open. **(my call)** Zero missed findings is not a gate (main design section 9).

### 4.6 When it runs

- Layer 1: with every `go test ./...`. **(my call)**
- Layers 2 and 3: when the owner or the builder starts it with one command, and before each engine milestone is called done. **(my call)**

## 5. Blast radius

### 5.1 What it shows

For each finding, the engine records how far the problem reaches **(owner for the idea, my call for the first-version parts)**:

| Part | First version | Source |
|---|---|---|
| Direct dependency, or pulled in by another package (with the chain) | Yes | Lock file |
| Runtime, or development and test only | Yes | Lock file. If the lock file does not tell, runtime (main design 7.2) |
| How many repos, images or places have the same component | Yes | The scan results |
| Exposed, and why (port number, or "opens internet content") | Yes | Main design 6.2 |
| Go: does the code call the vulnerable function | Yes, after the pipeline change in 5.3 | Go records and the Go source |
| Is the package imported in the source code (npm, Python) | Later **(my call)** | Source files |
| Call check for npm, Python and images | Later **(my call)** | |

### 5.2 How it changes urgency

Blast radius uses the rules that exist. It does not add a new system **(my call)**:

- Main design 7.2 already says: a code dependency notifies only for KEV, or for a critical CVE in a runtime dependency. The blast radius gives the runtime or development value to that rule.
- A Go finding whose vulnerable function is not called gets the urgency of a development dependency: in the list, no notification, except for KEV and malicious packages. **(my call)**
- A finding is never hidden because of its blast radius (anti-goal).

### 5.3 Pipeline change for Go

The OSV Go records name the vulnerable functions (`ecosystem_specific.imports`, with the package path and the symbols). The feed format (`feed.Affected` in `internal/feed/types.go`) does not keep this data now. To check Go calls, the pipeline must keep the import paths and symbols for Go records. This is a feed format change. **(my call)**

The builder decides how to roll out the change (a new field that old engines ignore, then a full run to refill the Go shard). No engine uses the feed yet, so there is no old engine to protect.

If the change is not made, Go findings show the same blast radius as npm and Python (direct or transitive, runtime or development), and the call check moves to later.

How the engine checks Go calls **(my call)**:

- It uses the same method as `govulncheck` in source mode (the `golang.org/x/vuln` library or the same approach). This needs the Go toolchain on the Mac, because the code must be loaded and type checked.
- It runs only when the `go` command exists and the module's `go.mod` or `go.sum` changed since the last check (main design 11.1, "do only the work that changed"). The result is kept until the next change.
- An import-only check is not used to lower urgency. Reason: a wrong "not called" answer would lower the urgency of a real finding.
- If the check cannot run (no Go toolchain, a build error, memory limit), the finding has no call data and keeps its normal tier. Missing data never lowers urgency.

### 5.4 Packages in Docker images

Main design 7.2 has a rule for Mac tools and a rule for code dependencies. Packages inside a Docker image use this rule **(owner)**:

- A KEV finding or a malicious package in an image notifies (tier `notify`).
- An image is exposed only when a container from it runs now and publishes a port. Then a critical finding in that image also notifies, with the port as the reason.
- Any other critical finding in an image goes to tier `top`, with no notification. High, medium and unknown go to `list`, low to `hidden`, as in main design 7.2.
- An image that is only on disk, or a container that runs without a published port, is not exposed.

Reason: an old image can have many critical CVEs. This rule stops one old image from sending many alarms, and it uses the same "exposed" idea as the Mac tools.

The engine reads running containers and their published ports from the Docker API, only when Docker already runs (main design 11.1). **(my call)**

### 5.5 Backports

A backport is a fix that a packager adds without a change to the upstream version number. When a backport makes a match `not_sure` **(my call, from pipeline ruling Task 11)**:

- When the record has a confidence hint (section 8, rule 4). The Homebrew hints come from the pipeline.
- When a component that Homebrew installed is matched against upstream records that do not know Homebrew versions. Example: Homebrew `node` or `python` matched against the Node.js or CPython records (`Flare:runtime`).
- Not for every Homebrew or distro match. Homebrew advisory records and Debian and Alpine records already use the packager's own versions, which include the backports. A match against them is `certain` unless a hint says otherwise. Reason: the pipeline build found that marking all Homebrew records would make almost every Homebrew finding "not sure".

## 6. Marks and reviews

### 6.1 Finding key

Marks, reviews and "notify one time" (main design 7.2) all need a stable key for a finding. The key is **(my call)**:

- Component type (app, formula, cask, extension, package, image, OS).
- Component name, in the form of its ecosystem (bundle ID, formula name, package name, image name).
- Location (app path, lock file path relative to its repo plus the repo path, image digest).
- Installed version.
- The primary vulnerability ID, after the ID join (section 4.3). If a vulnerability has a CVE ID, use it; else the OSV ID.

A finding that has no vulnerability ID (for example a Dockerfile base image that is out of support) uses a second form: the same component parts, plus the type of the problem (for example `eol`) and the product cycle in place of the vulnerability ID. **(my call)**

The finding changes, and an old mark or review stops to apply, when the installed version changes or the vulnerability ID changes. The exact key format is **(builder)**.

### 6.2 One store for marks and reviews

The owner's "irrelevant" marks (from the app later) and the builder's layer 3 reviews (from the harness) are the same kind of record. They go in one local store that the engine owns, with these fields **(my call)**:

- The finding key.
- Who: `owner`, `agent` (the user's local agent, section 12) or `builder`.
- The verdict: `irrelevant` (owner or agent mark), `flare_wrong`, `tool_wrong`, `accepted`.
- The reason (free text).
- The date.
- The urgency of the finding at the time of the mark.

The harness reads and writes this store for layer 3. The layer 2 review file in Git has the same fields. The app reads and writes the owner's marks later.

### 6.3 What a mark does

- A finding marked `irrelevant` leaves the main list and goes to a "marked" list. It does not notify. **(owner for the mark, my call for the list)**
- It comes back to the main list when it becomes more urgent than at the time of the mark: for example, it is added to KEV, its severity goes up, it becomes exposed, or a Go function that was not called is now called. **(my call, from the main design rule "notify again only if it becomes more urgent")**
- A mark is also a reviewed answer for the harness. A finding the owner marked `irrelevant` is not an error at levels E1 to E4. **(my call)**

## 7. Engine command line

The command line is for the harness and for debugging. **(owner)**

- A `scan` command writes all findings as JSON (the finding record of main design section 8, plus the blast radius and the finding key). This is also the format that the app reads later. **(my call)**
- A short text summary for debugging: number of findings by action and urgency, the "not checked" list, sync state.
- A `sync` command for the feed, and options to give a feed location and selected folders.
- The command names and options are **(builder)**.

## 8. Engine rules from the pipeline build

These rules come from the pipeline build. The engine must follow them. **(pipeline ruling)**

1. Severity order: take the severity from `signals` first, then from the record.
2. Treat `kind: malicious` as critical (OSV gives no severity for malware), with the `remove_package` action (main design 7.4).
3. Choose a fixed version in the installed major version. If that major has no fix, say "upgrade to a supported major". Never suggest a lower major.
4. Support the confidence hints `partial_version_range`, `no_version_range`, `mapping_not_exact` and the Homebrew hints. A hint makes the match `not_sure`.
5. Show a "not checked" list of apps that the mapping does not know. No findings does not mean safe.
6. Find the update channel of Firefox (Firefox or ESR) and Chrome (Stable or Extended Stable).
7. Refuse a feed whose seq goes backward. Reset the local state when that occurs.
8. Set a memory limit on the zstd decoder.
9. Check every file against the signed manifest (Ed25519 key in `feed.key.pub`).

Note (2026-11-07, owner): from feed hosting phase 3, a lower seq of the same feed is not newer; see feed hosting design 5.11.

How the engine applies two of these rules **(my call)**:

- Rule 5 also covers inputs that the feed does not cover: a lock file of an ecosystem that is not in the feed (for example Cargo, Ruby or Maven, while the pipeline has only npm, PyPI and Go), and an image whose distro or release is not in the feed (for example Ubuntu). They go in the "not checked" list, with the reason. They are never skipped without a word.
- Rule 6: the feed has no separate data for Chrome Extended Stable. A Chrome finding on the Extended Stable channel is `not_sure`, with the reason.

Also from the pipeline: the pipeline never emits `relaunch`. The engine changes `update_app` to `relaunch` when the app has a downloaded update that waits for a relaunch.

## 9. Build order

All three scans are in the first version. **(owner)** The order inside the engine plan is **(my call)**:

1. Layer 1 test inputs and expected results, with the frozen feed and its test key.
2. Sync: download, verify, store.
3. Match: version compare, confidence, severity, actions, urgency, blast radius. Tested against layer 1.
4. Scan of code dependencies (lock files). First, because the reference tools are strongest there.
5. Scan of tools on the Mac (apps, Homebrew, extensions, runtimes, macOS and Safari, ports).
6. Scan of Docker (Docker Desktop, Dockerfiles, local images).
7. The marks and reviews store.
8. The layer 2 and layer 3 runner, the ID join and the report.
9. The pipeline change for Go symbols (section 5.3) and the Go call check. It can move earlier if the builder prefers.
10. Agent access (section 12), after the marks store.

The engine is done when all three scans work, layer 1 passes, and a layer 2 and a layer 3 run pass (section 4.5).

## 10. Constraints

- All constraints in main design sections 10 and 11.1 apply: no heavy commands for the inventory, `GOMEMLIMIT` 256 MB, at most 2 workers in background runs, Docker only if it is already running, no image pulls by the engine.
- The harness is different: it runs reference tools and it pulls the layer 2 images. It runs only when someone starts it, never on a schedule. **(my call)**
- The engine sends inventory out of the Mac only through agent access, after the user turns it on (section 12).
- The harness never sends inventory out of the Mac. The reference tools that query an online database (`osv-scanner`, `npm audit`, Docker Scout) are run only by the harness on the owner's command. **(my call)**

## 11. Left to the builder

- The choice of layer 2 projects and images.
- How the frozen feed for layer 1 is made.
- The location of the layer 3 files on the Mac.
- The finding key format.
- The engine SQLite schema (main design 13).
- Command names and options.
- How to use OSV-SCALIBR for each extractor, and what to write where it has none.
- How to connect a listening process to a scanned component (main design 13).
- Folders to skip in the code scan (main design 13).

## 12. Agent access

Added on 2026-11-04, after the design was approved.

### 12.1 Intent

Most developers already have a local agent (Claude Code, Cursor, Codex and others). The user gets a Flare notification or sees an action in the list, asks their agent what it means and whether it matters, and then asks the agent to apply the fix. **(owner)**

Flare stays read-only for the system (main design section 4). Flare never runs a fix. The agent runs the fix command in its own tool, where the user approves each command as they do today. **(my call)**

### 12.2 Privacy

- When the user connects an agent, the findings, and the names of the apps, packages and repos in them, go to the agent's model provider. This is an accepted exception to the main design anti-goal "the inventory goes out of the Mac". **(owner)**
- It occurs only after the user turns on agent access. Agent access is off by default. **(my call)**
- When the user turns it on, Flare shows a warning: the agent's model provider will receive the findings and the names in them. **(owner for the warning, my call for the text)**
- Each answer that Flare gives the agent also carries a short note: the data describes this Mac, it is private, and the agent must not send it to other services or write it into shared files. **(owner for the warning, my call for the note)**
- The agent gets the findings, the "not checked" list and the notifications. It does not get the full inventory (the list of every app and package that has no finding). **(my call)**

### 12.3 How the agent connects

- An MCP server (Model Context Protocol, the standard way for agents to call tools) built into the engine, over stdio: the agent starts `flare-engine` with an MCP subcommand. **(my call)** Reason: Claude Code, Cursor and Codex support it, and the engine already holds all the data in its database.
- The engine prints the configuration lines for the common agents, for the user to paste. Flare does not edit the agent's configuration files. **(my call)**
- The MCP server refuses to answer while agent access is off, and says how to turn it on. **(my call)**
- An agent without MCP can read the same data from the `scan` JSON output (section 7), when the user runs it or lets the agent run it. **(my call)**
- Before the app exists, the engine keeps a small settings store: agent access on or off, and the selected folders, so that a scan that the agent starts scans the same folders. The engine command line turns agent access on and off. The app takes over these settings later. **(my call)**
- Turning agent access on needs a person: the command shows the warning and asks for a typed confirmation in a terminal. It refuses when no terminal is attached. **(my call)**

### 12.4 What the agent can read

**(my call)**

- The action list, in the order of main design 7.3, with the findings below each action.
- Each finding: all fields of the finding record (main design section 8), the blast radius, the confidence and its reasons, the proof links, and the exact fix command or steps.
- The marked list, with who marked each finding and why.
- The "not checked" list, with the reasons.
- The notifications that Flare sent, with their date.
- The scan state: the time of the last scan, the feed seq and its age, stale shards, and errors.

### 12.5 What the agent can change

**(my call; the owner did not object)**

- Start a new scan, for example to check that a fix worked. If a scan already runs, the agent gets that answer and can wait for it.
- Mark a finding as irrelevant, with a reason. The mark is stored with who `agent` (section 6.2), and the app labels it "marked by your agent". The user can remove it. An agent mark follows the rules of section 6.3.
- The agent cannot mark a finding whose tier is `notify` because of KEV or a malicious package. The engine refuses the mark and says why.
- The agent cannot remove a mark that the owner made.
- Nothing else. The agent cannot change settings, selected folders or agent access.
- A scan that the agent starts does not record notifications as sent. Only scans that the app schedules (or that the owner starts) record them, so the agent cannot consume a notification before the user sees it. **(my call)**
- An agent mark is not a harness review. The harness ignores marks with who `agent`: they do not clear a difference and do not take a finding out of the error counts (section 4.4). **(my call)**

### 12.6 Trust model

The agent is a trusted client, not a security boundary. **(my call)** Every local agent has a shell and runs as the user, so it can read the engine files or run the command line. The limits in section 12.5 stop honest mistakes; they cannot stop an agent that works around them. For the same reason, the command line commands that act for the owner (turn on agent access, add an owner mark) ask for a typed confirmation in a terminal, so that an honest agent does not run them by accident.

### 12.7 Left to the builder

- The MCP library or a small own implementation of the protocol.
- The tool names, their parameters and their result shapes.
- The exact text of the warning and of the privacy note.

