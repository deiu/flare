# Scans that follow events: design

Date: 2026-11-10. Status: approved by the owner on 2026-11-10 ("looks good").

Marks: **(owner)** the owner decided it; **(my call)** the author chose it, and the owner can change it; **(builder)** left to the builder.

## 1. Why

Today the app scans at launch, every 4 hours, and on "Scan now" (`app/Sources/FlareKit/Engine/Scheduler.swift`). The owner (2026-11-10): "What's the point of triggering the scan manually? It should be triggered when new data is available (from the pipeline) or when new apps or repos are added, no?" and "we should be able to index new repos being cloned under a dir we watch" **(owner)**.

A timer is slow (a new feed or a new app waits up to 4 hours) and wasteful (most timed scans find nothing new). The engine already re-reads only the inputs that changed, so a scan after one event is cheap.

## 2. Goals, non-goals, anti-goals

Goals:

- **New feed data:** the app checks the feed's manifest every 30 minutes **(my call)** with the stored validators (`If-None-Match`, R316), and starts a scan when the feed has a new seq. A `304` costs no data and starts no scan.
- **New apps and tools:** macOS file events (FSEvents) on `/Applications`, `~/Applications` and the Homebrew Cellar and Caskroom start a scan.
- **Code:** file events on the chosen code folders start a scan when a lock file, a Dockerfile or a Compose file is added, changed or removed, and when a new repo appears in a chosen folder (a clone): the scan then finds and checks the new repo's lock files **(owner)**.
- **Docker:** when Docker runs, its event stream starts a scan when an image is pulled, built or removed, or a container is created or removed **(my call)**.
- **One scan per burst:** events start a scan only after 60 seconds with no new event **(my call)**, so an install, a `git clone` or an `npm install` gives one scan, not hundreds.
- **Kept:** "Scan now", and a safety scan once a day **(my call)** for an event that was missed (for example while the Mac slept).

Non-goals:

- No change to what a scan reads or how it matches. Only when it starts.
- No watch outside the chosen code folders and the app and Homebrew folders.

Anti-goals:

- A scan storm: a scan that starts while another runs (the engine lock already refuses it; the app queues at most one more), or a loop where a scan's own writes start the next scan (the engine's data folder is never watched).
- A request that says more than "is there a new feed": the manifest check sends only the stored validators, to the feed host only (`docs/conventions/inventory-stays-on-the-mac.md`).
- Battery drain: no polling of folders; FSEvents only, with the 60 second quiet time.

## 3. Details

- **What counts as a code event:** a path that ends in a lock file name that the lock file scan knows, `Dockerfile` (and its variants that the Docker scan reads), a Compose file name, or a new folder that holds `.git` directly below a chosen folder or below a project folder there. Events inside the folders that the walker skips (`node_modules`, `.cargo`, `.rustup`, `.pnpm-store`, `managed_components`, `<home>/Library`, `.Trash`, cloud folders, R293 and R434) are ignored **(builder: one list shared with the walker)**.
- **Notifications:** an event scan notifies like any other scan (R69), so a new KEV flaw in a freshly cloned repo can alert at once.
- **Where it runs:** in the app (the scheduler), not in the engine; the engine stays a command that does one scan. The manifest check is a new engine command (for example `flare-engine feed-check`, exit 0 when the feed is newer, 2 when not) **(builder: the name and codes)**, so the app never speaks HTTP itself.
- **Settings:** the General tab gets one switch, "Scan when something changes" (on by default) **(my call)**; with it off, the app keeps the daily safety scan and "Scan now".
- **Health tab:** the time and the reason of the last scan ("new feed data", "an app changed", "a repo changed", "Docker", "daily", "Scan now").

## 4. Left to the builder

- The FSEvents wrapper and its tests with a fake event source.
- How the scheduler merges a burst and queues at most one scan.
- The engine command for the manifest check.
