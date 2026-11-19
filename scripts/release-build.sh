#!/bin/bash
# Builds a release of Flare (spec 6, steps 5 to 7, R682): the notarized app,
# its .dmg, signed, notarized and stapled, the Sparkle signature of the .dmg,
# and then the record and the appcast of the release with
# bin/flare-release prepare. It uploads the app and the .dmg to Apple's notary
# service and uses the Developer ID identity and the Sparkle key of the
# keychain, so only the owner's /release runs it.
#
#   scripts/release-build.sh <x.y.z>
#
# Every file of the release goes into build/release/<x.y.z>/, which git
# ignores, so a failed release leaves the tree clean (R679): Flare-<x.y.z>.dmg,
# certificate.der (the leaf Developer ID certificate) and, from prepare,
# releases.json, notes.html and appcast.xml. notes.txt is the input that the
# skill writes there first.
#
# BUILD_APP, FLARE_RELEASE and SIGN_UPDATE replace scripts/build-app.sh,
# bin/flare-release and Sparkle's sign_update, for tests only.
# FLARE_TEAM_ID and FLARE_NOTARY_PROFILE are those of scripts/build-app.sh.
set -euo pipefail

if [ "$#" -ne 1 ] || [ -z "$1" ]; then
	echo "usage: scripts/release-build.sh <x.y.z>" >&2
	exit 2
fi

cd "$(dirname "$0")/.."
repo="$PWD"

team="${FLARE_TEAM_ID:-9NH9RD9DM5}"
profile="${FLARE_NOTARY_PROFILE:-flare-notary}"
if [ "$team" = "X836BQV3KR" ]; then
	echo "error: team X836BQV3KR is a company identity; Flare never uses it" >&2
	exit 1
fi

# The refusals come before any tool, so a wrong call costs nothing. The same
# check as the build, so the version of the folder is the version of the app.
version="$(scripts/app-version.sh --release "$1")" || exit 1

# A changed tree would build an app whose FlareCommit ends in -dirty, which
# prepare refuses only after the notarization; untracked files count too,
# because the tag of the release names a commit that must hold the whole build.
if [ -n "$(git status --porcelain)" ]; then
	echo "error: the tree has changes; commit or remove them first" >&2
	exit 1
fi

rel="build/release/$version"
dir="$repo/$rel"
# appcast.xml is the last file that prepare writes, so it marks a release that
# is ready to upload. Building it again would make a new .dmg with other bytes
# under a version that may be in the bucket already; a rerun goes to the upload.
if [ -e "$dir/appcast.xml" ]; then
	echo "error: $rel/appcast.xml exists, so this release is prepared; run bin/flare-release upload --version $version" >&2
	exit 1
fi

# prepare refuses a version that is not higher than the last one of the
# record (ErrNotNewer), but only after two notarizations; so the same rule runs
# here first. The record of a checkout is release/releases.json.
if [ -f release/releases.json ]; then
	last="$(grep -o '"version": *"[0-9.]*"' release/releases.json | tail -n 1 | sed 's/.*"\([0-9.]*\)"$/\1/')" || last=""
	if [ -n "$last" ]; then
		top="$(printf '%s\n%s\n' "$last" "$version" | sort -t . -k1,1n -k2,2n -k3,3n | tail -n 1)"
		if [ "$last" = "$version" ] || [ "$top" != "$version" ]; then
			echo "error: version $version is not higher than $last, the last release of release/releases.json" >&2
			exit 1
		fi
	fi
fi

# Everything that the steps after the notarization need is checked here, so a
# missing part never wastes an upload to Apple.
notes="$rel/notes.txt"
if [ ! -s "$notes" ]; then
	echo "error: $notes is missing or empty; the release skill writes the notes there" >&2
	exit 1
fi

flare_release="${FLARE_RELEASE:-$repo/bin/flare-release}"
if [ ! -x "$flare_release" ]; then
	echo "error: $flare_release is missing; run make release-tool" >&2
	exit 1
fi

# Sparkle's package holds an old DSA sign_update in old_dsa_scripts/ too;
# only the one in bin/ makes EdDSA signatures.
sign_update="${SIGN_UPDATE:-}"
if [ -z "$sign_update" ]; then
	sign_update="$(find "$repo/app/.build/artifacts" -path '*/bin/sign_update' -type f -perm -u+x 2>/dev/null | head -n 1)" || sign_update=""
fi
if [ -z "$sign_update" ] || [ ! -x "$sign_update" ]; then
	echo "error: Sparkle's sign_update is not under app/.build/artifacts; run swift build --package-path app" >&2
	exit 1
fi

# The account of the Sparkle key in the login keychain. After a key rotation
# it is not Sparkle's default, so sign_update must be told which key to use.
account="$(plutil -extract ed_account raw -expect string -o - release/config.json 2>/dev/null)" || account=""
if [ -z "$account" ]; then
	echo "error: release/config.json has no ed_account" >&2
	exit 1
fi

# make-dmg.sh installs dmgbuild with uv (R743); without uv it would stop only
# after the notarization of the app. These checks run uv, so they come after
# the refusals that run no tool.
if ! command -v uv >/dev/null 2>&1; then
	echo "error: uv is not installed; scripts/make-dmg.sh needs it to install dmgbuild: brew install uv" >&2
	exit 1
fi
# make-dmg.sh never downloads a Python, so a Mac without a Python 3.10 or
# later would also stop only after the notarization of the app.
if ! uv python find --no-config '>=3.10' --no-python-downloads >/dev/null 2>&1; then
	echo "error: no Python 3.10 or later for dmgbuild; install one once with: uv python install 3.12" >&2
	exit 1
fi

# The identity of the build (scripts/build-app.sh): the .dmg is signed with
# the same Developer ID as the app, so the record names one certificate.
identity="$(security find-identity -v -p codesigning |
	sed -n "s/^ *[0-9]*) \([0-9A-F]\{40\}\) \"Developer ID Application: .*(${team})\".*/\1/p" | head -n 1)" || identity=""
if [ -z "$identity" ]; then
	echo "error: no \"Developer ID Application\" identity for team $team" >&2
	exit 1
fi

# A folder with no appcast.xml is from a build that stopped. Its .dmg and
# certificate go first, so make-dmg.sh never meets an old file and prepare
# never reads one; notes.txt stays, because the skill wrote it for this run.
dmg="$rel/Flare-$version.dmg"
cert="$rel/certificate.der"
rm -f "$dmg" "$cert" "$rel/certificate"[0-9]*
mkdir -p "$dir"

# Step 5: the app, notarized and stapled, with the version and the update
# keys of a release (R677).
"${BUILD_APP:-$repo/scripts/build-app.sh}" --release "$version"
app="build/Flare.app"

# The leaf certificate of the app is the one that Sparkle compares when it
# checks a new release, so the record keeps it (R679). Certificate 0 is the
# leaf; the others are the chain.
codesign -d --extract-certificates="$rel/certificate" "$app"
mv "$rel/certificate0" "$cert"
rm -f "$rel/certificate"[0-9]*

# Step 6: the .dmg, signed with a secure timestamp, notarized and stapled.
# The app inside it is notarized already; Gatekeeper checks the .dmg itself
# when the person opens it from a download, so it needs its own ticket.
scripts/make-dmg.sh "$app" "$dmg"
codesign --force --timestamp --sign "$identity" "$dmg"
# The credentials stay in the keychain profile; the script never sees them.
# Only stdout is captured, so the progress of --wait shows on the terminal.
out="$(xcrun notarytool submit "$dmg" --keychain-profile "$profile" \
	--output-format json --timeout 30m --wait)" || {
	echo "$out" >&2
	echo "error: notarytool submit failed" >&2
	exit 1
}
echo "$out"
id="$(echo "$out" | plutil -extract id raw -o - - 2>/dev/null)" || true
status="$(echo "$out" | plutil -extract status raw -o - - 2>/dev/null)" || true
if [ "$status" != "Accepted" ]; then
	echo "error: notarization status of the .dmg is \"$status\", not Accepted" >&2
	if [ -n "$id" ]; then
		echo "see why: xcrun notarytool log $id --keychain-profile $profile" >&2
	fi
	exit 1
fi
xcrun stapler staple "$dmg"
xcrun stapler validate "$dmg"
# A disk image is assessed as a document that opens, with the signature of
# the image itself, not as code that runs.
assessment="$(spctl --assess --type open --context context:primary-signature -vv "$dmg" 2>&1)" || true
echo "$assessment"
echo "$assessment" | grep -q "source=Notarized Developer ID" || {
	echo "error: Gatekeeper does not report source=Notarized Developer ID for the .dmg" >&2
	exit 1
}

# Step 7: the Sparkle signature, of the stapled file, because stapling changes
# the bytes and Sparkle checks the bytes that it downloads. The key stays in
# the login keychain, in the account that ed_account of release/config.json
# names (Sparkle 2.6.4 takes --account on sign_update).
signed="$("$sign_update" --account "$account" "$dmg")"
signature="$(echo "$signed" | sed -n 's/.*sparkle:edSignature="\([^"]*\)".*/\1/p' | head -n 1)"
length="$(echo "$signed" | sed -n 's/.*length="\([0-9]*\)".*/\1/p' | head -n 1)"
size="$(wc -c <"$dmg" | tr -d ' ')"
if [ -z "$signature" ] || [ -z "$length" ]; then
	echo "error: sign_update printed no signature and length: $signed" >&2
	exit 1
fi
# A length that is not the size of the file means that sign_update read
# another file, or that the file changed after it signed; Sparkle would refuse
# the download either way.
if [ "$length" != "$size" ]; then
	echo "error: sign_update gave the length $length, but $dmg has $size bytes" >&2
	exit 1
fi

# prepare checks the signature in Go and writes appcast.xml last.
"$flare_release" prepare --version "$version" --app "$app" --dmg "$dmg" \
	--signature "$signature" --cert "$cert" --notes "$notes"

echo "release: $version"
echo "dmg: $dir/Flare-$version.dmg ($size bytes)"
echo "sha256: $(shasum -a 256 "$dmg" | cut -d ' ' -f 1)"
echo "prepared: $dir"
echo "next: bin/flare-release upload --version $version"
