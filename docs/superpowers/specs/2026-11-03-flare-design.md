# Flare: design

Date: 2026-11-03
Status: approved by the owner on 2026-11-03 (builder check done)

"Flare" is the name of the repository. It is the working name of the product.

Marks used in this document:

- **(owner)**: the owner decided this.
- **(my call)**: the author decided this during the design talk. The owner can change it.
- **(builder)**: the builder decides this.

## 1. Intent

Developers on macOS run many tools: VS Code and its extensions, Homebrew packages, language runtimes, Docker, and local services. They also work on many codebases that have dependencies. Today the owner learns about important CVEs from Twitter, Dependabot and `npm audit`. **(owner)**

Flare tells a developer which known vulnerabilities affect the software that runs on their Mac and the code that they work on. For each one, it tells them how urgent it is and what to do.

The product is **a short list of actions, each with a reason**. It is not a CVE feed. **(my call, from the feasibility talk)**

Why this has value when most software updates itself:

- Browsers and macOS download fixes but wait for a relaunch or an install. An exploited bug needs "relaunch now".
- Many developer tools have no updater (Homebrew packages, runtimes, directly downloaded apps).
- Some software has no fix. The correct action is "remove it". An updater cannot tell you this.
- Tools that listen on a network port are more dangerous when they have a CVE.
- KEV and EPSS tell "do it now" from "do it when you can". Updaters do not.

## 2. Users

Developers on macOS. **(owner)**

## 3. Goals

1. **Three scans in the first version** **(owner)**:
   1. Tools on the Mac (apps, Homebrew, VS Code and browser extensions, runtimes, macOS and Safari, local services).
   2. Dependencies in the developer's codebases (lock files).
   3. Docker (Docker Desktop, Dockerfiles, local images).
2. **Correct findings on the owner's Mac and repos, with no false positives.** This is the success test. **(owner)**
3. Each finding has a severity, an urgency, a reason, an action and proof (section 8).
4. Notifications only for urgent findings (section 7). **(owner)**
5. A very polished native UI. The UI design is a separate step that occurs when the pipeline work starts. **(owner)**
6. The pipeline can move to external infrastructure later. The only change is the address that the engine downloads from. **(owner, my call for the detail)**

## 4. Non-goals (first version)

- No external infrastructure, no CDN. All parts run on the owner's Mac. **(owner)**
- Flare does not change the system. It shows the action and the command, with a copy button. It does not run `brew upgrade` or edit lock files. **(my call)** The builder can add a "Relaunch" button for apps, because it is low risk.
- Not a malware scanner and not an EDR.
- macOS only.
- No accounts, no team features, no telemetry. **(my call)**

## 5. Anti-goals

The project fails, even if it works technically, if:

- It shows false positives that make the developer stop trusting it.
- The inventory of the Mac goes out of the Mac. **(my call, from the privacy talk)**
- It sends so many notifications that the developer turns them off.
- A developer cannot examine a finding and see why it is there.

## 6. Architecture

Three parts. **(owner for the split, my call for the details)**

```
 Sources                        (1) PIPELINE (Go program)
 OSV, CVE List v5, CISA KEV,    collect, normalize, map products,
 EPSS, SOFA, NVD, endoflife --> add urgency and actions,
                                publish signed snapshot + deltas
                                      |
                                      |  local folder or http://localhost (now)
                                      |  CDN (later, not in scope)
                                      v
                                (2) ENGINE (Go program, inside the app)
                                download + verify, scan the Mac,
                                match on the Mac, write findings
                                      |
                                      |  JSON
                                      v
                                (3) APP (Swift, SwiftUI)
                                menu bar UI, background agent,
                                notifications
```

Repository: one Go module that contains the pipeline and the engine as two programs. They share the record format and the signature check. The Swift app is in the same repository. **(my call)**

### 6.1 Pipeline

A separate Go program. It is a server component. For now it runs on the owner's Mac. **(owner)**

#### Sources

| Source | Use | Full data | Changes only |
|---|---|---|---|
| OSV (`storage.googleapis.com/osv-vulnerabilities/<ecosystem>/`) | Packages: npm, PyPI, Go (also `stdlib` and `toolchain`), crates.io, Maven, RubyGems, Packagist, VSCode, Debian, Ubuntu, Alpine, GIT | `all.zip` for each ecosystem | `modified_id.csv` (all IDs, newest change first), then `<id>.json` for each changed record |
| Homebrew advisory database (`github.com/Homebrew/advisory-database`) | Homebrew formulae, also fixes that Homebrew backported without a version change | OSV-format records (CC0) | Git pull |
| CVE List v5 (`github.com/CVEProject/cvelistV5`) | Closed source Mac apps that OSV does not cover. Includes CISA ADP (Vulnrichment) data | Daily baseline zip | Hourly delta zips, `deltaLog.json` |
| CISA KEV | "Attackers use this now" flag, date added, required action | One JSON file | None. Compare with the last copy. |
| FIRST EPSS | Probability of exploitation in 30 days | Daily CSV | None |
| SOFA (macadmins) | macOS and Safari releases and the CVEs each one fixes | JSON feeds | None. Compare with the last copy. |
| NVD API 2.0 | Optional extra CVSS and CPE data | Paged queries | `lastModStartDate`. API key optional. |
| endoflife.date | Support status of base images and runtimes (for Dockerfile `FROM` and runtimes) | JSON API | None | **(my call, not yet verified)** |

Sizes measured on 2026-11-03 (compressed OSV `all.zip`): npm 220 MB, PyPI 38 MB, Go 13 MB, Maven 10 MB, crates.io 4 MB, Debian 80 MB, Ubuntu 803 MB, Alpine 9 MB, all ecosystems 2.86 GB.

Notes from research:

- Since April 2026, NIST enriches only priority CVEs. About 29,000 older CVEs are "Not Scheduled". Thus NVD is optional enrichment, not a main source.
- Most npm records in OSV are malicious package reports (`MAL-` IDs). Flare uses them: a malicious package in a lock file is a finding. **(my call)** Rules for these findings are in section 7.4.
- OSV has no "Homebrew" ecosystem (checked against `ecosystems.txt` on 2026-11-03). For formulae, use the Homebrew advisory database first. Then use the OSV `GIT` ecosystem with the source repository and tag of the formula, as `brew vulns` does. **(my call)** Casks are Mac apps and go in the mapping file.
- Language runtimes are not packages. Sources for each runtime **(my call)**:
  - Go: OSV `Go` ecosystem, packages `stdlib` and `toolchain`.
  - Node.js: the Node.js security data (`github.com/nodejs/security-wg`, folder `vuln/core`). The builder must confirm the format.
  - Python: CVE List v5 records for CPython, through the mapping file.
  - Other runtimes: through the mapping file, when they are added.

#### Steps

1. **Ingest.** Get full data on the first run, then only changes. Keep the raw data in a local cache.
2. **Normalize.** Change all records to the OSV schema. Flare fields go in `database_specific`. CVE List v5 records for Mac apps become OSV records with a Flare ecosystem name for Mac apps. **(my call)**
3. **Map products (Mac apps and runtimes).** A mapping file in the repository connects an app ID to the product names and CPEs in CVE records. App IDs: bundle ID, Homebrew cask, browser extension ID, runtime name (for example `python`). VS Code extensions use the OSV `VSCode` ecosystem first, and the mapping file only when OSV has no data. Each entry also gives the version scheme. The pipeline processes CVE List v5 records only for products in this file. This limit keeps the work at a size we can maintain. Start with the most-used developer apps (for example VS Code, Cursor, Docker Desktop, Chrome, Firefox, JetBrains IDEs, iTerm2, Postman, Slack, Zoom). The exact first list is **(builder)**.
4. **Enrich.** Add the KEV flag, EPSS score and percentile, and CVSS. CVSS order of preference: the CNA score, then CISA ADP, then NVD. **(my call)**
5. **Add actions.** Each record gets a structured action, not free text:
   - `relaunch` (browsers and apps that have a downloaded update)
   - `update_app` (to version X or later)
   - `update_os` (macOS or Safari, from SOFA)
   - `brew_upgrade` (formula or cask)
   - `bump_dependency` (package, fixed version, lock file)
   - `rebuild_image` (newer base image tag)
   - `remove_or_mitigate` (no fix exists)
   - `remove_package` (malicious package: remove it, rotate secrets, see section 7.4)

   Rules for each product class make the actions. Use of an LLM to read free text fix notes is an open decision for the owner. It is not in the first version. **(my call)**
6. **Publish.** Split the output into shards (one for each ecosystem, plus Mac apps, macOS, and end of life data). For each shard, write a full snapshot and deltas. Write a manifest with the hash of each file, and sign it with Ed25519. Keep only the fields the engine needs. Target: files 5 to 10 times smaller than OSV `all.zip` (estimate, must be measured). The file format and compression are **(builder)**.
7. **Serve.** Write to a local folder, and serve it on `http://localhost`. **(my call)**

The pipeline runs on a schedule (hourly). How it is scheduled on the Mac is **(builder)**.

### 6.2 Engine

A Go program inside the app bundle. The app starts it. **(owner for Go, my call for the details)**

#### Sync

- Takes a base URL (local folder or localhost now, CDN later).
- Downloads the manifest and verifies the signature. If the signature is not valid, it rejects all files.
- Downloads only the shards that the scan needs. It gets a snapshot on the first run, then deltas.
- Stores the data and the findings in a local SQLite database. **(my call)** Schema is **(builder)**.

#### Scan

Use Google's OSV-SCALIBR library (Apache 2.0, active) where it has an extractor. **(owner agreed to Go engine; library choice is my call)**

| Area | Input | How |
|---|---|---|
| Mac apps | `/Applications`, `~/Applications` | SCALIBR `macapps` (bundle ID, version from `Info.plist`) |
| Homebrew | Formulae and casks | SCALIBR `homebrew` |
| VS Code extensions | `~/.vscode/extensions` (and Cursor's folder) | SCALIBR `vscodeextensions` |
| Browser extensions | Chrome, Firefox profiles | SCALIBR `browser` |
| Runtimes | nvm, pyenv, asdf, Homebrew runtimes | Find the versions with SCALIBR where it can, else **(builder)**. Match with the runtime sources in section 6.1. |
| macOS and Safari | OS and Safari version | Compare with SOFA data |
| Code dependencies | Lock files under folders that the user selects | SCALIBR language extractors |
| Dockerfiles | `FROM` lines in selected folders | Parse base image and tag, compare with end of life data, propose a newer tag |
| Docker images | Local images | SCALIBR container scan (OS packages: Debian, Ubuntu, Alpine) |
| Docker Desktop | The app | Same as Mac apps |
| Exposure | Listening ports | `lsof`, then connect each process to a scanned app or binary **(builder for the method)** |

The engine scans only folders that the user selects for code and Dockerfiles. It does not need Full Disk Access in the first version. **(my call)** Which folders to skip (for example `node_modules`, build output) is **(builder)**.

#### Match

- Compare versions with the OSV rules for each ecosystem. Use the OSV Go libraries for version comparison.
- Give each match a confidence: `certain` or `not_sure`, with the reason. Reasons for `not_sure`:
  - Homebrew or the distro can fix bugs without a change to the version number (backport).
  - The product mapping is not exact.
  - The record gives no version range.
  - The installed version string cannot be compared.
- Mark a component as **exposed** if one of these is true **(my call)**:
  - It listens on a network port.
  - It opens content from the internet: browsers, VS Code (it opens repos), Docker (it pulls images). This is a fixed list in the mapping file.
- Write the findings as JSON for the app.

### 6.3 App

- Swift and SwiftUI. Menu bar app with a background agent (`SMAppService`). **(owner for native Swift, my call for the menu bar form)**
- Starts the engine as a subprocess and reads JSON from its output. XPC can come later if necessary. **(my call)**
- Notifications with `UserNotifications`.
- Distribution outside the App Store (Developer ID and notarization), not sandboxed. Reason: Apple treats the list of installed apps as private data and the sandbox blocks the inventory. In the first version, a local development build is sufficient. **(my call)**
- The user selects the code folders in the app.
- Minimum macOS version: macOS 14 Sonoma. **(my call)**
- UI design: a separate step before the UI work. It must be very polished. **(owner)**

## 7. Alert rules

### 7.1 Severity

Use the CVSS base severity (order of preference in section 6.1, step 4). If a record has no score, the severity is `unknown`. An `unknown` finding goes in the list and does not cause a notification, except for KEV. **(my call)**

### 7.2 Notifications and the list

The owner's rule: "Notify for KEV or critical exposed tools; skip low severity." **(owner)** Thus, for `certain` matches:

| Finding | Notification | In the list |
|---|---|---|
| In CISA KEV (any severity) | Yes | Yes |
| Critical and exposed | Yes | Yes |
| Critical and not exposed | No | Yes |
| High or medium (exposed or not) | No | Yes |
| Unknown severity | No | Yes |
| Low | No | No |

For `not_sure` matches **(owner for the severity limit)**:

| Finding | Notification | In the list |
|---|---|---|
| High or critical (KEV included) | No **(my call)** | Yes, with a "not sure" label and the reason |
| Medium, low or unknown | No | No **(my call for unknown)** |

Other rules **(my call)**:

- Code dependencies are not exposed on the Mac. For them, a notification occurs only for KEV, or for a critical CVE in a runtime dependency (not a development dependency). If the lock file does not tell, treat the dependency as runtime.
- If one CVE affects many repos or many components, send one notification, not one for each.
- Notify a finding one time. Notify again only if it becomes more urgent (for example, it is added to KEV).

### 7.3 The list: actions, with findings below

The data model keeps one finding for each vulnerability and component (section 8). The list in the app shows **actions**. Each action groups the findings that it fixes. Example: one `rebuild_image` action for an image, with 140 CVEs below it. One `brew upgrade node` action, with 3 CVEs below it. **(my call)** This keeps the list short.

The most urgent finding in a group sets the urgency of the action.

Order of the actions: KEV first, then exposed, then severity, then EPSS score. **(my call)**

### 7.4 Malicious packages

A `MAL-` record means that the package contains malicious code. It is not a normal vulnerability. If a lock file contains a malicious package version **(my call)**:

- Treat it as KEV: notify, and put it at the top of the list.
- Action: `remove_package`. Tell the developer to remove the package, to change to a safe version if one exists, and to rotate secrets on the Mac, because install scripts can already have run.
- Show it as a separate type of finding in the UI.

## 8. Finding record

Each finding has:

- Component: type (app, formula, extension, package, image, OS), name, installed version, location (path, repo, image).
- Vulnerability IDs: CVE, GHSA, OSV ID, other aliases.
- Severity and CVSS vector.
- KEV: yes or no, date added, required action.
- EPSS score and percentile.
- Exposed: yes or no, and the reason (port number, or "opens internet content").
- Confidence: `certain` or `not_sure`, and the reason.
- Affected range and fixed version.
- Action: type (section 6.1, step 5) and the exact command or steps.
- Proof: links to the source records.
- First seen date.

The app shows the proof for each finding, so that the developer can examine it in less than one minute.

## 9. Verification

Success: correct findings on the owner's Mac and repos, with no false positives. **(owner)**

Definitions **(my call)**:

- A **false positive** is a `certain` finding for a component that the vulnerability does not affect. A `not_sure` finding with its label is not a false positive, but each one is reviewed.
- A **missed finding** is a finding that a reference tool shows and Flare does not.

Missed findings: the owner said "we can probably test the findings against the npm and other tool audit results once we can do that". **(owner)** Thus, the comparison with the reference tools occurs when the engine can produce findings. Each missed finding is reviewed. It is fixed, or the reason is recorded. Zero missed findings is not a gate for the first version. **(my call, from the owner's words)**

Method **(my call)**:

1. Run the reference tools on the same Mac and repos: `npm audit`, Dependabot, `brew vulns`, Docker Scout, `osv-scanner`.
2. Compare their results with Flare's findings.
3. Review each difference. If Flare is wrong, fix the rule or the mapping file. If the other tool is wrong, record why.
4. Keep test fixtures: vulnerable lock files, `Info.plist` files of old app versions, old images, signed and changed manifests.

## 10. Constraints

- All parts run on the owner's Mac for now.
- The inventory does not go out of the Mac. Only the engine reads it.
- NVD API key: optional. Without a key, 5 requests each 30 seconds.
- Data licenses: OSV records come from many databases, each with its own license. Before the pipeline publishes data to external infrastructure, examine the license of each source. This does not block local work.

## 11. Resource use

Flare must not use too much of the Mac's CPU, memory, disk, network or battery. **(owner)** The rules and limits below are **(my call)**. The numbers are targets. We measure them on the owner's Mac and change them if necessary.

### 11.1 Engine and app (they run on the developer's Mac all the time)

**When it runs**

- The app schedules scans with `NSBackgroundActivityScheduler`. macOS then selects a good time and takes care of energy use.
- The engine is not a daemon. It starts, does its work, and stops.
- Only one engine process runs at a time (lock file). If a run is not complete when the next run must start, the next run does not occur.
- The background agent is event driven. It does not poll. Target when idle: 0% CPU, less than 30 MB of memory.
- In Low Power Mode, or on battery below 20%, scheduled scans do not occur. A scan that the user starts always occurs.
- On an expensive or constrained network (Low Data Mode, phone hotspot), the sync does not occur.

**Priority and fan out**

- Scheduled runs use background QoS (`Process.qualityOfService = .background`). On Apple Silicon, macOS then uses the efficiency cores and slows disk I/O for the engine.
- In background runs, the engine uses at most 2 workers (`GOMAXPROCS=2` and a worker pool of 2). A scan that the user starts can use more (at most half of the cores).
- At most 4 network downloads at the same time.
- Memory: `GOMEMLIMIT` of 256 MB. Peak target: less than 300 MB. The match uses indexed SQLite queries. It does not load all data into memory.

**Do only the work that changed**

- The engine keeps a fingerprint of each input: the hash of each lock file, the modification time of each `Info.plist`, the digest of each image, the version of each extension.
- A scan reads again only the inputs that changed. The app uses FSEvents to tell the engine which selected folders changed.
- When new data arrives, the engine matches again only the components that the changed records affect. It does not match all components again.
- Target for a typical scan with few changes: less than 10 seconds.

**Do not start other heavy programs**

- Read files when files give the data. Do not run `brew`, `npm`, `pip` or `docker` commands for an inventory (for example, `brew info --json` starts Ruby and takes seconds). SCALIBR reads the Homebrew Cellar from disk.
- Docker: use the Docker API only if Docker is already running. Never start Docker Desktop. Never pull images. Scan an image only when its digest changes, and scan one image at a time.
- Ports: run one port query for each scan, not one for each process.

**File walk**

- Walk only the selected folders. Do not follow symbolic links out of them.
- Skip `node_modules`, `.git`, `vendor`, build output and other large folders that have no lock files (the full list is **(builder)**).

**Disk**

- Download only the shards that the scan needs. Example: the Ubuntu data (803 MB in OSV) is necessary only if a local image uses Ubuntu, and then only for that Ubuntu release. Thus, the pipeline must also split distro shards by release.
- Delete deltas after they are applied to the local database.
- Target: local data less than 500 MB for a typical developer.

### 11.2 Pipeline (now on the owner's Mac, later on a server)

- It runs at low priority (`nice`) while it is on the owner's Mac.
- A configuration file selects the ecosystems. On the Mac, the owner can include only the ecosystems that they use for tests.
- Process the large `all.zip` files as a stream, one ecosystem at a time. Memory must stay limited (target: less than 1 GB).
- Worker pool: the number of cores divided by 2, at most 4, by default. It can be changed in the configuration.
- Network: at most 8 downloads at the same time. Obey the limits of each source (NVD: 5 requests each 30 seconds without a key).
- CVE List v5: use the baseline zip and the hourly delta zips. Do not clone the Git repository (it is very large).
- Hourly runs use only the change lists (`modified_id.csv`, delta zips). The full download occurs only on the first run, or when the owner asks for it.

## 12. Order of the work

The owner said: "we will discuss UI once we get started on the pipeline work". **(owner)** Thus **(my call for the order)**:

1. **Pipeline.** All sources, normalize, map, enrich, add actions, publish signed files.
2. **Engine.** Sync, scan, match. It writes findings as JSON, and it has a command line output for the verification in section 9.
3. **UI design talk with the owner.** It starts when the pipeline work starts, and it must end before step 4.
4. **App.** Swift and SwiftUI, from the result of the UI talk.

The first version is done when all four steps are done and the verification in section 9 passes.

## 13. Left to the builder

- Snapshot and delta file format and compression.
- SQLite schema.
- Go package layout and Xcode project layout.
- How to connect a listening process to a scanned component.
- Schedules for the pipeline and the engine.
- The first content of the mapping file.
- Folders to skip during the code scan.

## 14. Open for later

- UI design (next step, before the UI work).
- Move of the pipeline to external infrastructure.
- LLM extraction of fix steps.
- Distribution and business model.
