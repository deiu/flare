#!/bin/bash
# Builds build/Flare.app: the Swift app with the Go engine inside it.
# It never installs, copies to /Applications, launches or runs anything.
#
#   scripts/build-app.sh             local build: Apple Development identity,
#                                    else ad hoc
#   scripts/build-app.sh --notarize  Developer ID build, notarized by Apple
#                                    and stapled; it uploads the app to
#                                    Apple's notary service
#
# Notarized mode (owner decision, 2026-11-06) signs only with a "Developer ID
# Application" identity of the team in FLARE_TEAM_ID (default 9NH9RD9DM5, the
# owner's personal team). It refuses team X836BQV3KR, a company identity that
# Flare never uses. It never falls back to ad hoc or Apple Development.
#
# One-time step before the first notarized build. It asks for an app-specific
# password and stores it in the keychain; this script never sees it:
#   xcrun notarytool store-credentials flare-notary \
#       --apple-id <apple id> --team-id 9NH9RD9DM5
# FLARE_NOTARY_PROFILE names another profile (default flare-notary).
set -euo pipefail

notarize=0
case "${1-}" in
"") ;;
--notarize) notarize=1 ;;
*)
	echo "usage: scripts/build-app.sh [--notarize]" >&2
	exit 2
	;;
esac

team="${FLARE_TEAM_ID:-9NH9RD9DM5}"
profile="${FLARE_NOTARY_PROFILE:-flare-notary}"
# Check the team before any build or upload, so a wrong team costs nothing.
if [ "$notarize" = 1 ] && [ "$team" = "X836BQV3KR" ]; then
	echo "error: team X836BQV3KR is a company identity; Flare never uses it" >&2
	exit 1
fi

cd "$(dirname "$0")/.."
repo="$PWD"
app="$repo/build/Flare.app"

# Find the identity first, so a missing one stops before the slow builds.
# Every build signs with the hardened runtime, so no program can load its
# own code into Flare or the engine with DYLD_INSERT_LIBRARIES. The engine
# trusts its parent only by the parent's signature (ruling R236). Neither
# program needs an entitlement: no JIT, no plug-ins, no Apple Events.
codesign_flags=(--options runtime)
if [ "$notarize" = 1 ]; then
	# Match the team inside the name, so another team's identity is never used.
	identity="$(security find-identity -v -p codesigning |
		sed -n "s/^ *[0-9]*) \([0-9A-F]\{40\}\) \"Developer ID Application: .*(${team})\".*/\1/p" | head -n 1)"
	if [ -z "$identity" ]; then
		echo "error: no \"Developer ID Application\" identity for team $team" >&2
		exit 1
	fi
	label="$(security find-identity -v -p codesigning |
		sed -n "s/^.*\"\(Developer ID Application: [^\"]*(${team})\)\".*/\1/p" | head -n 1)"
	# Notarization also needs a secure timestamp.
	codesign_flags+=(--timestamp)
else
	# First "Apple Development:" identity, else ad hoc. Never "Developer ID".
	identity="$(security find-identity -v -p codesigning |
		sed -n 's/^ *[0-9]*) \([0-9A-F]\{40\}\) "Apple Development:.*/\1/p' | head -n 1)"
	label="ad hoc"
	if [ -n "$identity" ]; then
		label="$(security find-identity -v -p codesigning |
			sed -n 's/^.*"\(Apple Development:[^"]*\)".*/\1/p' | head -n 1)"
	else
		identity="-"
	fi
fi

go build -o bin/flare-engine ./cmd/flare-engine
swift build -c release --package-path app
bin_dir="$(swift build -c release --package-path app --show-bin-path)"

# A local build must never leave a stale notarized zip beside it.
rm -rf "$app" "$repo/build/Flare.zip"
mkdir -p "$app/Contents/MacOS"
cp "$bin_dir/Flare" "$app/Contents/MacOS/Flare"
# The app finds the engine with Bundle.main.url(forAuxiliaryExecutable:).
cp bin/flare-engine "$app/Contents/MacOS/flare-engine"

# The committed plist is the template; only the bundle copy gets the version.
# macOS expects dotted numbers in both version keys, so the commit goes in a
# key of its own; --dirty marks a build from a changed tree (ruling R134).
cp app/Info.plist "$app/Contents/Info.plist"
version="0.1.0"
build="$(git rev-list --count HEAD)"
commit="$(git describe --always --dirty)"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$build" "$app/Contents/Info.plist"
plutil -replace FlareCommit -string "$commit" "$app/Contents/Info.plist"

# The icon goes in before the signing, because the signature seals every
# file under Resources; scripts/make-app-icon.sh makes the committed file.
mkdir -p "$app/Contents/Resources"
cp app/Resources/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"

# Sign the inner engine first, then the bundle. No --deep, so each
# signature stays its own.
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$app/Contents/MacOS/flare-engine"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$app"
codesign --verify --deep --strict "$app"

result="not notarized"
if [ "$notarize" = 1 ]; then
	zip="$repo/build/Flare.zip"
	rm -f "$zip"
	ditto -c -k --keepParent "$app" "$zip"
	# The credentials stay in the keychain profile; the script never sees them.
	# Only stdout is captured, so the progress of --wait shows on the terminal.
	out="$(xcrun notarytool submit "$zip" --keychain-profile "$profile" \
		--output-format json --timeout 30m --wait)" || {
		echo "$out" >&2
		echo "error: notarytool submit failed" >&2
		exit 1
	}
	echo "$out"
	id="$(echo "$out" | plutil -extract id raw -o - - 2>/dev/null)" || true
	status="$(echo "$out" | plutil -extract status raw -o - - 2>/dev/null)" || true
	if [ "$status" != "Accepted" ]; then
		echo "error: notarization status is \"$status\", not Accepted" >&2
		if [ -n "$id" ]; then
			echo "see why: xcrun notarytool log $id --keychain-profile $profile" >&2
		fi
		echo "recent submissions: xcrun notarytool history --keychain-profile $profile" >&2
		exit 1
	fi
	xcrun stapler staple "$app"
	xcrun stapler validate "$app"
	codesign --verify --deep --strict "$app"
	details="$(codesign -dvv "$app" 2>&1)"
	echo "$details" | grep -q "^TeamIdentifier=$team\$" || {
		echo "error: the signed app does not carry team $team" >&2
		exit 1
	}
	echo "$details" | grep -q "^Authority=Developer ID Application" || {
		echo "error: the signed app is not signed with a Developer ID Application identity" >&2
		exit 1
	}
	assessment="$(spctl --assess --type execute -vv "$app" 2>&1)" || true
	echo "$assessment"
	echo "$assessment" | grep -q "source=Notarized Developer ID" || {
		echo "error: Gatekeeper does not report source=Notarized Developer ID" >&2
		exit 1
	}
	# Zip again from the stapled app, so the zip carries the ticket too.
	rm -f "$zip"
	ditto -c -k --keepParent "$app" "$zip"
	result="Accepted and stapled ($zip)"
fi

echo "bundle: $app"
echo "version: $version"
echo "build: $build"
echo "commit: $commit"
echo "identity: $label"
echo "notarization: $result"
