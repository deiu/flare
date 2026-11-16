---
name: release
description: Make a release of Flare, the /release command. Builds and notarizes the app, uploads the .dmg and the appcast to the bucket flare-downloads, updates the homepage line, then commits and tags. Only the owner starts it. "/release rotate" makes a new Sparkle key first.
disable-model-invocation: true
---

# /release: make a release of Flare

Only the owner starts this skill. It is the one exception to the landmines
"Notarizing uploads the app to Apple" and "Cloudflare is the owner's" of
`AGENTS.md` (R683). Before the owner's "go" (step 4) it runs local checks
only. After the "go" it may run `scripts/release-build.sh` (uploads to
Apple) and `bin/flare-release upload` (sends the release files to the bucket
`flare-downloads` and HEAD requests to `downloads.flarescan.dev`). It never
touches the feed bucket, the feed domain, Wrangler or the feed key. The
facts and the owner's one-time steps are in `docs/RELEASES.md`.

Write to the owner as `CLAUDE.md` says: BLUF, simplified technical English,
no em dashes. Tell the owner which step runs.

## Rules for a failed step

- `scripts/release-build.sh` prints no step name. When it fails, show the last
  15 lines of its output and say which step stopped (the build, the
  certificate, the `.dmg`, the notarization, the staple, the `spctl` check,
  `sign_update` or `prepare`), from the last lines.
- When `bin/flare-release upload` fails, say from its output which files are
  in the bucket and which are not (the order is `Flare-<version>.dmg`,
  `notes/<version>.html`, `Flare.dmg`, `appcast.xml`). A release is live only
  when `appcast.xml` is in the bucket.
- Then stop. Do not retry by yourself. Tell the owner to run `/release` again:
  a rerun is safe (see "Rerun").

## Step 1: check this Mac (no request is sent)

Stop at the end of this step, with one line for each part that is missing.

- `git status --porcelain` prints nothing, and `git branch --show-current`
  is `main`.
- `make check` passes.
- `make release-tool`, then `bin/flare-release check` (config, key file and
  its mode, the record; it sends no request).
- `security find-identity -v -p codesigning` lists a "Developer ID
  Application" identity of team `9NH9RD9DM5`.
- The notary profile `flare-notary` is in the keychain. No local command is
  confirmed for this; `xcrun notarytool history --keychain-profile
  flare-notary` proves it but sends a request to Apple, so use it only when
  the owner agrees. Else say that the profile is not checked here and that the
  build checks it at the notarization.
- The Sparkle key: `app/.build/artifacts/sparkle/Sparkle/bin/generate_keys
  --account <ed_account> -p` prints the `ed_public_key` of
  `release/config.json` (read both from `release/config.json`). Run
  `swift build --package-path app` first when that tool is missing. A
  different key, or no key, stops the release.

## Step 2: the version

Read the last tag: `git describe --tags --abbrev=0 --match
'v[0-9]*.[0-9]*.[0-9]*'`. Propose the next version (a patch for fixes only,
a minor for a new feature). The owner confirms the number. With no tag, the
version is `0.1.0`, and its notes say what Flare does.

## Step 3: the notes

Read `git log v<last>..HEAD`. Write one line for each feature or other
important change, and all fixes in one line, "Bug fixes". Leave out commits
that only touch tests, docs, `internal/source`, the pipeline, `deploy/` or
`.github/`. Write for a person who uses Flare, in simplified technical
English, one idea per line. For `0.1.0` write a short text that says what
Flare does, not a list of commits. Write the notes to
`build/release/<version>/notes.txt` (Git ignores `build/`, so the tree stays
clean).

## Step 4: the owner's "go"

Show the version and the notes. Ask one question: go, or change something.
Nothing leaves the Mac before the "go".

## Steps 5 to 7: build

Run `scripts/release-build.sh <version>`. It builds and notarizes the app,
makes, signs, notarizes and staples the `.dmg`, signs it for Sparkle with the
account of `release/config.json`, and runs `flare-release prepare`. It ends
with `prepared: build/release/<version>` and `next: bin/flare-release upload
--version <version>`. It can run for 30 minutes or more.

## Steps 8 and 9: upload and check

Run `bin/flare-release upload --version <version>`. It sends the four files in
the order above and then a HEAD request to each public address. Show its
output to the owner.

## Step 10: the homepage, the commit and the tag

1. Copy `build/release/<version>/releases.json` to `release/releases.json`
   and `build/release/<version>/notes.txt` to `release/notes/<version>.txt`
   (make the folder).
2. `bin/flare-release site --version <version>`.
3. `git add release/releases.json release/notes/<version>.txt
   site/index.html`, then commit with the message "Release Flare
   <version>". Add no co-author line.
4. Tag the built commit, not this commit: take `commit` of the last entry of
   `release/releases.json`, then `git tag -a v<version> <that commit> -m
   "Flare <version>"`.
5. Push the commit and the tag. When `git push` over SSH fails with
   "Permission denied (publickey)", use the HTTPS fallback of `AGENTS.md`:
   `git -c credential.helper= -c credential.helper='!gh auth git-credential'
   push https://github.com/deiu/flare.git main v<version>`.
6. After the first release only: tell the owner to create the Pages project
   now (`docs/QA.md` section 4ae, Part B, step 2). A push to `main` before
   the first `.dmg` exists would deploy a button that points to a missing
   file.

## Rerun

When `build/release/<version>/appcast.xml` exists, the release is prepared:
skip steps 5 to 7 and go to step 8. Never build a prepared version again
(`scripts/release-build.sh` refuses it). A folder without `appcast.xml` is
built again, and `notes.txt` stays. `bin/flare-release upload` skips a
versioned file that has the same bytes in the bucket, and stops when the
bytes differ. Step 10 is safe to repeat when it did not finish: check
`git status` and `git tag` first.

## Key rotation: `/release rotate`

Use this only when the owner asks for a new Sparkle key. Sparkle allows a
change of the Developer ID certificate or of the EdDSA key in one update,
never both (`docs/RELEASES.md`).

1. Stop when the Developer ID certificate also changed since the last
   release (compare the `certificate_sha256` of the last entry of
   `release/releases.json` with the certificate of the identity). `prepare`
   refuses such a release anyway.
2. Make the new key with `generate_keys --account flare-<n>`, where `<n>` is
   the next number (the first key is the account `ed25519`). It prints the
   public key.
3. Put the new public key and account in `release/config.json`
   (`ed_public_key`, `ed_account`) and commit it ("Rotate the Sparkle key")
   before step 5, because the build refuses a tree with changes.
4. Remind the owner to export the new key once with `generate_keys --account
   flare-<n> -x <file>`, keep the file in the password manager, delete the
   file, and import it on the backup Mac with `generate_keys --account flare-<n> -f <file>`.
5. Continue with the normal release. This release is built with the new key
   and signed with it.

A renewal of the Developer ID certificate is a release of its own, with the
same key.
