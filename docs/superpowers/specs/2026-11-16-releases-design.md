# Releases: a homepage, a download and updates in the app

Date: 2026-11-16. State: approved by the owner on 2026-11-16 ("design approved"). A builder check read it on 2026-11-16, and its points are written in.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

Flare runs only on the owner's Macs today. The repo is private, and there is no place to host a build. The owner wants other people to install Flare and to get new versions. The owner already uses Cloudflare for the feed (R2 and `feed.flarescan.dev`) and wants to use it for this too **(owner)**.

The flow that the owner described:

1. A person has the link to the Flare homepage. The page says what Flare does, shows a screenshot and has a download button **(owner)**.
2. The button downloads a `.dmg` of the newest release **(owner)**.
3. A release file next to the `.dmg` names the newest version. The app checks it from time to time **(owner)**.
4. When a newer version exists, the app shows it. After the person confirms, Flare downloads and installs the update by itself **(owner)**.
5. The owner builds and notarizes on their own Mac **(owner)**. The owner starts a release with a Claude Code skill of this repo, `/release` **(owner)**.

## 2. Goals, non-goals and anti-goals

### Goals

- A one-page homepage at `https://flarescan.dev/` **(my call)**.
- Every release as a notarized `.dmg`, kept at a fixed address for each version **(my call)**.
- Updates in the app with Sparkle **(owner)**, after the person confirms **(owner)**.
- One command for the owner: `/release` **(owner)**.

### Non-goals

- No build in GitHub Actions for now **(owner)**. The owner builds and notarizes locally.
- No Mac App Store, no Homebrew cask **(my call)**. They can come later.
- No paid tier, no accounts, no license keys **(my call)**.
- No change to the feed, the feed workflow or the engine.

### Anti-goals

- No analytics and no tracking on the homepage **(owner)**. The page loads no third-party script, font or image **(my call)**.
- The update check sends nothing about the Mac **(my call)**. Sparkle's system profile stays off. The request carries only what any HTTP client sends (the app version in the User-Agent). This keeps the promise of `docs/conventions/inventory-stays-on-the-mac.md`, which covers only the pipeline, the engine and the harness today; section 8 asks the owner to extend it to the app.
- An update that Flare cannot verify is never installed. Sparkle checks an EdDSA signature on each download, and macOS checks the Developer ID signature and the notarization.
- A release never uses the company identity (team `X836BQV3KR`). `scripts/build-app.sh --notarize` refuses it already.

## 3. Where the files live

| What | Where | Address |
|---|---|---|
| Homepage | Cloudflare Pages, built from the folder `site/` of this repo | `https://flarescan.dev/` |
| `.dmg` of each version | a new R2 bucket, `flare-downloads` | `https://downloads.flarescan.dev/Flare-<version>.dmg` |
| The newest `.dmg` | the same bucket | `https://downloads.flarescan.dev/Flare.dmg` |
| Sparkle release file (appcast) | the same bucket | `https://downloads.flarescan.dev/appcast.xml` |
| Release notes of each version | the same bucket | `https://downloads.flarescan.dev/notes/<version>.html` |

- Two places, because Cloudflare Pages refuses a file over 25 MiB, and the app is 44 MB unpacked today **(my call)**.
- Every old `.dmg` stays in the bucket as an archive **(my call)**. Flare does not promise that an older version runs after a newer one: an older engine refuses a database with a newer schema (`ErrNewerSchema` in `internal/edb/edb.go`). The page and the notes never offer a way back **(my call)**.
- `Flare.dmg` and `appcast.xml` change with each release, so they get a short cache time; the versioned files never change and can be cached long **(builder)** sets the exact headers.
- Pages deploys `site/` from the GitHub repo on each push to `main` (Cloudflare's Git connection) **(my call)**. This needs no command and no key on the Mac. The owner sets up the connection once (section 7).
- The release file is Sparkle's appcast (XML), not a JSON file of our own **(owner)**: the owner chose Sparkle, and Sparkle reads only its appcast.

## 4. The homepage

The owner saw a draft on 2026-11-16 and said: "It's fine for now, but the page design needs a bit of spacing. It feels too crowded." **(owner)**

- Style references from the owner: `https://macsmith.app/` (a short, plain page) and `https://getnotchnook.com/`, "especially for layout and animations, as well as the FAQ section" **(owner)**. What the second page does: a text column of about 760 px and wide parts of about 1080 px, large gaps between sections, soft rounded panels, color changes on hover, parts that move in as the page scrolls, and a FAQ of about 10 questions that open one by one. It is a Next.js site with a motion library **(my call: we take the look, not the stack)**. Then the owner named a better reference: "Or better yet https://roomservices.pro/" **(owner)**. That page has a top bar (Features, Changelog, Download), a hero with a headline, one sub line and two buttons, a large product video in a rounded panel, then feature sections of one title, one line and one picture or short looping video each ("Turn scans into next actions"), a "Privacy First" section ("Your files stay on your machine."), and the download again at the end. Content is at most about 1,130 px wide, sections are 48 px apart or more, and each part fades in and moves up about 40 px when it scrolls into view. Flare follows this reference first **(my call)**. It is a Framer site that loads Framer's analytics and Google Fonts; Flare takes neither (anti-goals).
- The feature sections of Flare **(my call, a draft)**: "See what is urgent first" (the tabs and the Next up card), "A fix plan for each repo" (the plan view), "Check again after a fix" (the Check again result, when that work ships), and "Your AI agent can help" (agent access). Each picture is a render of the app with test data.
- Dark, like the app. Plain HTML and CSS, and at most one small script of our own for the scroll animations **(my call)**. No framework, no build step, no third-party script **(my call)**.
- Animations are short and quiet: parts fade and move in once as they scroll into view, buttons and panels change on hover. With "Reduce motion" on in macOS, nothing moves **(my call)**. With JavaScript off, the page shows everything at once **(my call)**.
- From top to bottom **(owner, from the draft)**: the app icon; a headline; one sub line that says what Flare does; the button "Download for macOS"; a line "Version <x> · macOS 15 or later · Signed and notarized by Apple · Free"; one screenshot of the popover; three short blocks (Your Mac, Your code, Your Docker images); one privacy line ("Your list of apps and packages never leaves your Mac…"); a FAQ **(owner)**; a footer with "Data sources and licenses", "Release notes" and "Contact".
- More white space than the draft: larger gaps between the parts, and a narrower text column **(owner)**. The owner looks at the page again before the first release **(my call)**.
- The button links to `https://downloads.flarescan.dev/Flare.dmg` **(my call)**. The version line is in the page; `/release` updates it **(my call)**.
- "Data sources and licenses" is a second page made from `internal/publish/NOTICE.md` **(my call)**, because the feed sources ask for attribution. "Release notes" links to the notes of the newest version.
- The screenshot is a render from the app's `RenderTests`, so it never shows the owner's real findings **(my call)**.
- The FAQ uses the HTML `details` element, so each answer opens with no script **(my call)**. The first questions **(my call, a draft for the owner)**: Is Flare free? What does Flare send off my Mac? Where does the vulnerability data come from? Which Macs does Flare run on? Does Flare change anything on my Mac by itself? How do updates work? Can my AI agent use Flare? How do I remove Flare? Each answer is two or three sentences and true for the build that ships.
- The first words are a draft by the agent; the owner may change them **(my call)**.

## 5. Updates in the app

- Sparkle 2, added to the app as a Swift package **(owner: Sparkle; builder: how it is embedded and signed in `scripts/build-app.sh`)**.
- Sparkle checks the appcast once a day **(my call)**, its default. Settings > About gets "Check for updates" and the switch "Check for updates automatically", on by default **(my call)**.
- When a newer version exists, the popover shows one line, for example "Flare 0.3.0 is ready. Update…" **(owner: the app shows it; my call: where)**. The line opens Sparkle's update window with the release notes. The person presses "Install Update"; Sparkle downloads, checks, replaces the app and starts it again **(owner)**.
- Flare is a menu bar app with no Dock icon, so the builder uses Sparkle's "gentle reminders" for background apps, so that no window jumps up on its own **(builder)**.
- Sparkle's system profile is off, and Flare sends no data with the check **(my call)**.
- Only a release build checks for updates **(my call)**. `scripts/build-app.sh` writes `SUFeedURL` and `SUPublicEDKey` into the bundle copy of `Info.plist` in release mode only; a local build (`make app`) has neither, shows no update line and no update controls, so the owner's own build never offers to replace itself with the public release. The private key is in the owner's login keychain, where Sparkle's `generate_keys` puts it **(my call)**; it never goes in the repo.
- The owner must be able to rotate the keys **(owner, 2026-11-16: "We need to be able to rotate keys")**. Sparkle's own rule (its documentation, "Rotating signing keys"): an update may change the Apple code signing certificate or the EdDSA key, "but not both", and an app that is signed with a Developer ID and has an EdDSA key can rotate to a new EdDSA key even when the old private key is lost. So **(my call)**:
  - Every release `.dmg` is signed with the Developer ID and notarized, which Sparkle needs to accept a new EdDSA key.
  - `/release` has a key rotation mode: it makes a new Sparkle key, puts the new public key in the release build, and signs the `.dmg` with the new key. The next releases use the new key.
  - The skill records, for each release, the Developer ID certificate and the EdDSA public key that it used (in a file next to the appcast, or in the tag message, **(builder)**). It refuses a release that changes both against the last release, and says why.
  - A renewal of the Developer ID certificate is its own release, with the same EdDSA key.
  - The builder confirms the exact Sparkle conditions in the Sparkle source or documentation of the version it adds, and writes them in the release doc **(builder)**.
- The Sparkle private key has a backup: after `generate_keys`, the owner exports it once with `generate_keys -x <file>`, stores the file in their password manager and deletes the file **(my call)**. With the backup, a second Mac can import it with `generate_keys -f <file>` and make releases.
- Releases are made on the owner's work Mac (this Mac) **(owner)**. The owner's backup Mac at home holds the same Sparkle key, imported with `generate_keys -f` **(owner)**, so it can take over when this Mac is lost. To make a release there, it also needs the Developer ID identity, the notary profile and the R2 key file **(my call)**.
- An update replaces the engine too, because the engine is inside the app. The engine database stays; a new engine reads it as today **(my call)**.

## 6. The release skill: `/release`

A Claude Code skill of this repo, `.claude/skills/release/SKILL.md` **(owner)**. The owner starts it; the skill may notarize and upload to Cloudflare when the owner runs it **(owner)**. This changes two landmines of `AGENTS.md` ("Notarizing uploads the app to Apple" and "Cloudflare is the owner's"), and the skill updates them to name `/release` as the one exception.

The steps:

1. Check that the tree is clean, on `main`, and that `make check` passes. Check that the Developer ID identity, the notary profile `flare-notary`, the Sparkle private key and the R2 key file are on this Mac, and stop with one line for each one that is missing **(my call)**.
2. Read the last release tag (`v<x.y.z>`) and propose the next version **(my call: the owner confirms the number)**. The repo has no tag yet. The first release is `v0.1.0` **(my call)**, and its notes are a short text that says what Flare does, not a list of commits **(my call)**.
3. Draft the release notes from the commits since the last tag **(owner)**: one line for each feature or other important change, and all fixes in one line, "Bug fixes" **(owner)**. Commits that only touch tests, docs, the pipeline or the feed workflow are left out **(my call)**. The words are for a person who uses Flare, in simplified technical English.
4. Show the version and the notes to the owner, and wait for the owner's "go" **(my call)**. Nothing leaves the Mac before it.
5. Build with `make notarize`, with the version from the tag. Today `scripts/build-app.sh` writes "0.1.0" on every build; it must take the version from the tag **(builder)**.
6. Make `Flare-<version>.dmg` with a link to `/Applications` for the drag-to-install, then sign, notarize and staple the `.dmg` **(builder)**.
7. Sign the `.dmg` for Sparkle (`sign_update`) and write the new `appcast.xml` entry with the notes **(builder)**.
8. Upload, in this order: `Flare-<version>.dmg`, `notes/<version>.html`, `Flare.dmg`, then `appcast.xml` last, so that no app sees a version whose file is missing **(my call)**.
9. Check each address with a HEAD request after the upload **(my call)**.
10. Update the version line of `site/index.html`, commit, tag `v<version>`, and push the commit and the tag. The push deploys the homepage **(my call)**.

- The upload uses a new key file `~/Library/Application Support/flare-release/r2.credentials`, for the `flare-downloads` bucket only, with the same format and mode check as the feed upload (`internal/upload/credentials.go`) **(my call)**. It never uses the feed's key file.
- The builder chooses the upload tool: the S3 client of `internal/upload` behind a small command, or another tool that does not need Wrangler **(builder)**.
- A failed step stops the skill and says what is published and what is not **(my call)**.

## 7. What the owner does once

- Create the R2 bucket `flare-downloads`, connect the domain `downloads.flarescan.dev`, and make an API token for that bucket only. Put it in the key file of section 6.
- Add a Cache Rule for `downloads.flarescan.dev` that keeps the cache headers of the bucket, like the rule for `feed.` (`docs/QA.md` section 4f, step 6). Without it, the zone's browser cache of 4 hours replaces the short cache time of `appcast.xml` and `Flare.dmg`.
- Create the Pages project from this repo, folder `site/`, branch `main`, with the domain `flarescan.dev`.
- Run Sparkle's `generate_keys` once, and give the public key to the agent for `app/Info.plist`.
- Check that "Developer ID Application" of team `9NH9RD9DM5` is in the keychain, and that `xcrun notarytool store-credentials flare-notary` was done (see `scripts/build-app.sh`). Today only the company identity is there.

## 8. Decisions that go to the owner with this design

- The privacy convention `docs/conventions/inventory-stays-on-the-mac.md` gets one more sentence: the app sends requests only to the feed (through the engine) and to the update address, and the update check sends nothing about the Mac. This needs the owner's approval, as every convention change does.

## 9. What is left to the builder

- How Sparkle is embedded, signed and tested in a Swift package with no Xcode project.
- The `.dmg` layout and the tool that makes it (`hdiutil` is on every Mac).
- The cache headers of section 3.
- The upload tool of section 6.
- The look of the popover line and of the Settings controls.

## 10. Verification

- `make check` passes.
- The agent tests what it can test without running the app: the appcast it writes, the Sparkle signature of a test `.dmg` with a test key, the `Info.plist` keys of a release build and of a local build, and the order of the uploads against a fake S3 server **(my call)**. An agent never runs the built app, because it would scan the owner's real engine database (AGENTS.md landmines).
- The owner runs the end-to-end update test (an older build sees a newer appcast and updates itself), as a step of the new `docs/QA.md` section **(my call)**.
- A new section in `docs/QA.md` with the owner's live check of the first real release: the homepage loads with no third-party request, the download opens and installs, and an older installed build updates itself after the person confirms.
