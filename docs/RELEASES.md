# Releases: how Flare is released

Each decision has a mark: **(owner)**, **(my call)** or **(builder)**. A
number such as R677 names an agent ruling.

## 1. What a release is

- The owner builds and notarizes on their own Mac, and starts it with the
  Claude Code skill `/release` (`.claude/skills/release/SKILL.md`) **(owner)**.
- The homepage is `https://flarescan.dev/`, built from the folder `site/` by
  Cloudflare Pages **(my call)**.
- The files of a release are in the R2 bucket `flare-downloads`, behind
  `https://downloads.flarescan.dev/` **(my call)**:
  - `Flare-<version>.dmg`, the `.dmg` of one version, kept for ever.
  - `Flare.dmg`, the newest `.dmg`. The homepage button links to it.
  - `appcast.xml`, Sparkle's release file. The app reads it.
  - `notes/<version>.html`, the notes of one version.
- The `.dmg` opens as a laid-out Finder window: the app and a link to
  `/Applications`, with a light violet picture and an arrow from the app to
  the link. `scripts/make-dmg.sh` makes it with dmgbuild from
  `app/Resources/dmg/`. uv installs dmgbuild and its two packages from PyPI
  in each release build, each file pinned by its SHA-256 **(builder, R743)**.
- Only a release build checks for updates. A local build (`make app`) has no
  `SUFeedURL` and no `SUPublicEDKey`, so it shows no update line and no update
  controls **(my call, R677)**.
- Sparkle sends nothing about the Mac. Its system profile is off, and the
  check carries only what any HTTP client sends **(my call)**.

## 2. The owner's one-time steps

The owner does them once **(owner)**:

1. Make the R2 bucket `flare-downloads`, connect the domain
   `downloads.flarescan.dev`, and make an API token for that bucket only. Put
   it in `~/Library/Application Support/flare-release/r2.credentials` with the
   mode 600 (the format of `internal/upload/credentials.go`). The release never
   uses the feed's key file.
2. Add a Cache Rule for `downloads.flarescan.dev` that respects the cache
   headers of the bucket (like the rule for `feed.`). Without it the zone's
   browser cache of 4 hours replaces the short times below.
3. Make the Sparkle key with `generate_keys`, give the public key to the agent
   for `release/config.json`, then export it once with `generate_keys --account
   <account> -x ~/Desktop/flare-sparkle-<account>.key` (never in the repo
   folder), keep the file in the password manager, import it on the backup Mac
   with `generate_keys --account <account> -f <file>`, and then delete the file.
4. Check that "Developer ID Application" of team `9NH9RD9DM5` is in the
   keychain, and make the notary profile once: `xcrun notarytool
   store-credentials flare-notary`.
5. Check the account ID in `release/config.json`.
6. Make the Pages project (folder `site/`, branch `main`, domain
   `flarescan.dev`) only after the first update is proven. The project is
   `flarescan` (connected to `deiu/flare` on 2026-12-11), framework None, no
   build command, build output directory `site`. In the dashboard, "Create" opens a Worker, whose
   form has a deploy command and no output directory; use the link "Looking
   to deploy Pages?" on that screen instead. Release 0.1.0,
   install it from `Flare.dmg`, release 0.1.1 at once, and update the installed
   0.1.0 with "Check for updates" in About. If the updater of 0.1.0 were broken,
   no later release could reach its users. The `.dmg` files are public in the
   bucket from the first upload, but nothing links to them until the Pages
   project exists.
7. Turn off Email Address Obfuscation for the zone `flarescan.dev`; it would
   add a script from `/cdn-cgi/` to the page that has a `mailto:` link.
8. Install uv with `brew install uv`, and a Python 3.10 or later once with
   `uv python install 3.12` when `uv python find '>=3.10'` finds none. The
   release build makes the `.dmg` with dmgbuild, which uv installs; it never
   downloads a Python (R743).

## 3. The release procedure

Run `/release` in Claude Code. It does the steps below **(owner)**:

1. Check this Mac: clean tree, branch `main`, `make check`, the
   tools, the identity, the notary profile and the Sparkle key. One line for
   each missing part, then stop.
2. Read the last tag `v<x.y.z>` and propose the next version. The owner
   confirms the number. The first release is `0.1.0`.
3. Write the notes from `git log` to `build/release/<version>/notes.txt`: one
   line for each feature or important change, one line "Bug fixes".
4. Show the version and the notes. Wait for the owner's "go". Nothing leaves
   the Mac before it.
5. to 7. `scripts/release-build.sh <version>`: the notarized app, the `.dmg`
   (signed, notarized, stapled), the Sparkle signature of the stapled `.dmg`,
   then `bin/flare-release prepare`. The files are in the git-ignored
   `build/release/<version>/`, so a failed build leaves the tree clean.
8. and 9. `bin/flare-release upload --version <version>`: the four files in
   this order, `Flare-<version>.dmg`, `notes/<version>.html`, `Flare.dmg`,
   then `appcast.xml` last, so that no app sees a version whose file is
   missing. Then a HEAD request to each public address.
10. Copy the record and the notes into `release/`, update the "Release notes" link of
    `site/index.html` (`bin/flare-release site`; the page shows no version since
    2026-11-18), commit "Release Flare
    <version>", tag `v<version>` on the built commit (R679), push the commit
    and the tag. The push deploys the homepage.

The version is an argument of the build because the tag is made last (R677).
`CFBundleVersion` is the commit count of `main`, which Sparkle compares as the
build number.

No other session may commit or edit files in the checkout from the build
(step 5) to the end of step 7: `scripts/build-app.sh --release` refuses a build
whose HEAD moved or whose tree changed, but only after the signing.

`make clean` keeps `build/release/`: between the upload and step 10 that folder
holds the only record of a release that is live.

### A rerun

- When `build/release/<version>/appcast.xml` exists, the release is prepared.
  `scripts/release-build.sh` refuses it, and `/release` goes to step 8.
- A folder with no `appcast.xml` is from a build that stopped. It is built
  again; `notes.txt` stays.
- The upload skips a versioned file that has the same bytes in the bucket, and
  stops before any upload when the bytes differ (R680). It refuses a bucket
  whose `appcast.xml` names a higher build.
- A refusal by `prepare` (exit 2: not newer, both keys changed, another team,
  a signature that does not verify) comes after the notarizations and repeats on
  a rerun. `scripts/release-build.sh` refuses a version that is not higher than
  the last of `release/releases.json` before any tool runs.
- Before any upload, removing `build/release/<version>/` is safe and starts that
  version again. After any file went up, the way out is a new version.
- When step 10 stopped halfway, skip steps 1 to 9 on the rerun: check `git
  status`, `git log -1` and `git tag`, then continue step 10 from the first part
  that is not done.
- A failed upload leaves the bucket as it was after the last file that went up.
  A release is live only when `appcast.xml` is in the bucket.

## 4. Cache headers (R680, builder)

| File | Cache-Control | Content-Type |
|---|---|---|
| `Flare-<version>.dmg` | `public, max-age=31536000, immutable` | `application/x-apple-diskimage` |
| `notes/<version>.html` | `public, max-age=3600` | `text/html; charset=utf-8` |
| `Flare.dmg` | `public, max-age=300` | `application/x-apple-diskimage` |
| `appcast.xml` | `public, max-age=300` | `application/xml` |

After the upload, a versioned file needs the status 200 and its length (the
notes page needs the length only when the response has a `Content-Length`,
because Cloudflare may serve HTML with none).
`Flare.dmg` and `appcast.xml` need 200 only, because the edge may hold the copy
of the last release for up to 5 minutes. The requests carry the User-Agent
`flare-release`.

## 5. Keys and rotation

- The Sparkle private key is in the login keychain of the work Mac. It never
  goes in the repo. The public key and the account name are in the committed
  `release/config.json` (`ed_public_key`, `ed_account`; the first account is
  `ed25519`, Sparkle's default) **(my call, R677)**.
- The backup Mac holds the same key, imported with `generate_keys -f`. To make a
  release there it also needs the Developer ID identity, the notary profile and
  the R2 key file **(owner)**.
- The release record `release/releases.json` keeps, for each release, the
  certificate and the EdDSA key that it used. `prepare` refuses a release whose
  version or build is not higher, whose team is not the config team, or that
  changes both the certificate and the EdDSA key against the last release
  (R679) **(my call)**. The rule compares only with the last release. Sparkle
  offers the newest item to every installed version, so a person who skipped a
  release (key changed in N, certificate in N+1, app still on N-1) would see
  both changed against the app they have. Sparkle compares the designated
  requirement, which names the team, so a renewed certificate of the same team
  should still pass; to be safe, never change the key and the certificate in two
  consecutive releases.
- Rotation: `/release rotate`, for a lost or leaked key as much as for a planned
  change. It runs before step 1 of the release: it makes a new key
  (`generate_keys --account flare-<n>`), puts the public key and account in
  `release/config.json`, commits that as "Rotate the Sparkle key" (the first
  rotation uses the account `flare-2`, the next `flare-3`; `<n>` is one more than
  the number of distinct `ed_public_key` values in `release/releases.json`), and
  then makes a normal release signed with the new key; step 1 then checks the
  new account and key, and the tree is clean. `scripts/release-build.sh` passes the account of
  `release/config.json` to `sign_update`. Export the new key once and keep it
  (step 3 of section 2).
- A renewal of the Developer ID certificate is a release of its own, with the
  same EdDSA key.
- A change of the team is refused. The company identity (team `X836BQV3KR`) is
  never used.

### The Sparkle rule, as confirmed for 2.6.4 (builder)

Source: the 2.6.4 headers and checkout (`Sparkle/SUUpdateValidator.m`,
`Autoupdate/AppInstaller.m`) and sparkle-project.org.

- The documentation says that an app that is signed with a Developer ID and has
  an EdDSA key can rotate keys by an update that changes the Apple code signing
  certificate or the EdDSA key, but not both. It also says that a lost EdDSA key
  can be replaced this way.
- What 2.6.4 does with a full app update in a `.dmg`: it accepts the update when
  either the EdDSA signature verifies with the old app's public key, or the new
  app's code signature is valid and satisfies the designated requirement of the
  old app. One of the two may fail; that is the rotation.
- When the new app has another EdDSA key and the old key does not verify, the
  archive must verify with the new key, else Sparkle refuses it.
- An update that removes the EdDSA key is refused.
- A binary delta and a `.pkg` must verify the EdDSA signature before extraction,
  so they cannot rotate the key. Flare ships neither.
- The Sparkle site also describes `SUVerifyUpdateBeforeExtraction`. That key is
  not in the 2.6.4 source, so the condition does not apply to Flare.
- Sparkle compares the designated requirement of the old app, not "the same
  certificate". For a Developer ID app it normally names the identifier and the
  team, so a renewed certificate of the same team should pass. The release tool
  refuses "both changed" anyway; that is the safe side.

### Full Disk Access after a change of the signature (builder)

macOS keeps the Full Disk Access of Flare with the code requirement of the
build that got it. A local build signs with "Apple Development" (or ad hoc,
when the Mac has no such identity), a release with "Developer ID". When a
release replaces a local build (or the reverse), the row "Flare" in Full Disk
Access still shows its switch on, but macOS does not apply it to the new
signature, and the Chrome note stays. A turn of the switch on that row does
not replace the old requirement. An ad hoc build has a new requirement at
each build, so it loses the access at every build. The owner's Mac had this
after 0.4.0 (2026-11-25): `tccd` logged the code requirement of "Apple
Development" with status -67050 for `/Applications/Flare.app`. To fix it,
remove Flare from the list with "-", add it again, and turn it on. Or run
this command, then add Flare again:

```
tccutil reset SystemPolicyAllFiles dev.deiu.flare
```

A person who only installs releases does not see this, because every release
has the same designated requirement (identifier and team).

## 6. Sparkle 2.6.4 facts for the build (builder)

- The package is pinned with `exact: "2.6.4"` in `app/Package.swift` (revision
  `0ef1ee0220239b3776f433314515fd849025673f`). Only the `Flare` target links it;
  FlareKit and its tests do not.
- `SparkleUpdater` (in the `Flare` target) is made only when the bundle has both
  update keys. Sparkle schedules no check of its own: the app sets
  `automaticallyChecksForUpdates` to false at each start and runs a probe
  (`checkForUpdateInformation`) at launch and then each hour
  from the launch, while the About switch is on (R791). A probe that finds an
  update shows the "Update" button in the header of the panel and posts one
  notification for that version, and opens no window. That "Update" button,
  the item "Update to Flare <version>…" of the more menu, a click on the
  notification and "Check for updates" (in the more menu and in About) start a
  check that the person starts,
  which reads the appcast again and opens Sparkle's window, in front of other
  apps. There are no gentle reminders, because no scheduled check runs.
- Signing list, from the inside out, each with the flags of the build (hardened
  runtime; a secure timestamp when notarizing), and never `--deep`:
  1. `Sparkle.framework/Versions/B/XPCServices/Installer.xpc`
  2. `Sparkle.framework/Versions/B/XPCServices/Downloader.xpc`, with
     `--preserve-metadata=entitlements` (Sparkle 2.6 or later)
  3. `Sparkle.framework/Versions/B/Autoupdate`
  4. `Sparkle.framework/Versions/B/Updater.app`
  5. `Sparkle.framework`
  then the engine, the optional Network filter and the app.
- The tools are under `app/.build/artifacts/sparkle/Sparkle/bin/`:
  `sign_update`, `generate_keys`, `generate_appcast` and `BinaryDelta`. Never use
  `bin/old_dsa_scripts/sign_update`: it makes DSA signatures.
- `generate_keys`: `--account <name>` (default `ed25519`), `-p` prints the
  public key, `-x <file>` exports (refuses a file that exists), `-f <file>`
  imports. The public key is the base64 of 32 bytes (the `SUPublicEDKey` form).
  The exported file is the base64 text of the 32-byte seed, with no newline.
- `sign_update`: `--account <name>` reads the key from the login keychain;
  `--ed-key-file <file>` reads a base64 key (32 or 96 bytes). The output is one
  line, `sparkle:edSignature="<base64 of 64 bytes>" length="<bytes>"`.
- A release plist has `SUFeedURL`, `SUPublicEDKey`, `SUEnableAutomaticChecks`
  false, `SUAllowsAutomaticUpdates` false and `SUEnableSystemProfiling` false
  (R677). `SUEnableAutomaticChecks` is false and not absent, because with no
  key Sparkle asks the person for permission to check; there is no
  `SUScheduledCheckInterval`, because the app's probe sets the interval (R791). Flare returns no system profile key,
  so the appcast address gets no query.
- Every build embeds `Sparkle.framework` and needs the rpath
  `@executable_path/../Frameworks`; the build stops when the binary lacks it.
- Library validation: the hardened runtime refuses a framework with another
  team. An ad hoc build (no signing identity) therefore signs the app alone with
  `com.apple.security.cs.disable-library-validation`, so that it can load
  Sparkle (R741). A build with an identity or `--notarize` (also `--release`)
  refuses that entitlement and checks the signed result.

- The notary profile check of `/release` sends no request to Apple: `security
  find-generic-password -s com.apple.gke.notary.tool -a
  com.apple.gke.notary.tool.saved-creds.flare-notary`, with no `-g` and no `-w`,
  so it prints attributes only. The item name comes from strings in the local
  `notarytool` binary and is not in Apple's documentation, so it is inferred. A
  non-zero exit means "not proven here", not "missing": a profile stored with
  `--sync` or in another keychain file is not seen. The build checks the profile
  at the notarization.

### Real-time Network builds (builder)

Without profiles the build includes scan checks only. To include the filter,
register the host `dev.deiu.flare` and the system extension
`dev.deiu.flare.filter` on the same team. Enable Network Extensions on both
and System Extension installation on the host. Use the macOS app group
`<team>.dev.deiu.flare.filter` for the Mach service.

Set `FLARE_APP_PROFILE` and `FLARE_FILTER_PROFILE` to absolute paths outside
the checkout for the matching `.provisionprofile` files. For a local build
use Apple Development profiles with `content-filter-provider`. For direct
distribution use Developer ID profiles with
`content-filter-provider-systemextension`. Both profiles must include the
certificate the build selects. Never mix profile types. A missing half,
wrong identity or mismatched profile stops the build.

`scripts/network-bundle.py` stages the provider, plists and entitlements.
`scripts/build-app.sh` signs the nested bundle before the host. The owner
tests the app from Applications and approves both the extension and the
content filter. Check the live verdicts in `docs/NETWORK.md` before shipping.
Keep the filter in subsequent builds so users can still manage their rules.

## 7. The release files in the repo

- `release/config.json`: the feed address, the public address, the bucket, the
  account ID, the team, the minimum macOS, the Sparkle account and public key.
- `release/releases.json`: the record, oldest first. A lost record is rebuilt by
  hand from the tags.
- `release/notes/<version>.txt`: the notes of each release.
- `site/`: the homepage. `bin/flare-release sources` makes the sources page from
  `internal/publish/NOTICE.md`.
