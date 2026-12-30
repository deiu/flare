#!/bin/bash
# Builds build/Flare.app: the Swift app with the Go engine and
# Sparkle.framework inside it, and build/Flare.mcpb, the Claude Desktop
# Extension (scripts/build-mcpb.sh), which it also puts in the app. It never
# installs, copies to /Applications, launches or runs anything.
#
#   scripts/build-app.sh             local build: Apple Development identity,
#                                    else ad hoc, with the empty state
#                                    preview (FLARE_PREVIEW)
#   scripts/build-app.sh --notarize  Developer ID build, notarized by Apple
#                                    and stapled; it uploads the app to
#                                    Apple's notary service
#   scripts/build-app.sh --release <x.y.z>
#                                    the build of a release: --notarize, with
#                                    the version x.y.z and the update keys of
#                                    release/config.json (R677); only
#                                    scripts/release-build.sh and the owner's
#                                    /release run it
#
# The version of any other build is that of the newest tag v<x.y.z>, else
# 0.0.0 (scripts/app-version.sh), and the build gets no update key, so a local
# build never checks for updates (spec 5). The engine is built with -s -w, which
# drops its symbol table and debug info (owner decision, 2026-11-16); Go keeps
# the function table, so stack traces stay.
#
# An ad hoc build (no Apple Development identity) signs the app with the one
# entitlement com.apple.security.cs.disable-library-validation, so that the
# app, under the hardened runtime, can load Sparkle.framework, which has no
# team either (R741). Such a build fails the team check of the engine (R189,
# R236) and never ships; a build with an identity never gets the entitlement.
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
#
# The feed URL of the engine (feed hosting design 5.1, rulings R310, R311 and
# R397) comes from FLARE_FEED_URL, else from the first line of the git-ignored
# file feed-url.local at the repo root, else from feed_url of the committed
# internal/feedtrust/trust.json. The first two are embedded in the engine; the
# engine reads trust.json itself. With no URL in any of them, the engine uses
# the local feed folder of the pipeline (the development fallback).
# --notarize needs an https:// URL.
set -euo pipefail

notarize=0
release=""
case "${1-}" in
"") ;;
--notarize) notarize=1 ;;
--release)
	release="${2-}"
	notarize=1
	# An empty value would pass as no release and run a notarized build with
	# the version of the last tag and no update keys, so it is refused here,
	# before any other check or tool.
	if [ "$#" -ne 2 ] || [ -z "$release" ]; then
		echo "usage: scripts/build-app.sh [--notarize | --release <x.y.z>]" >&2
		exit 2
	fi
	;;
*)
	echo "usage: scripts/build-app.sh [--notarize | --release <x.y.z>]" >&2
	exit 2
	;;
esac

team="${FLARE_TEAM_ID:-9NH9RD9DM5}"
profile="${FLARE_NOTARY_PROFILE:-flare-notary}"
network=0
# Missing both profiles selects the scan-only build. Never silently downgrade
# an intended filter build, or sign a restricted app without both profiles.
if [ -n "${FLARE_APP_PROFILE+x}${FLARE_FILTER_PROFILE+x}" ]; then
	if [ ! -f "${FLARE_APP_PROFILE:-}" ] || [ ! -f "${FLARE_FILTER_PROFILE:-}" ]; then
		echo "error: set FLARE_APP_PROFILE and FLARE_FILTER_PROFILE to matching provisioning profiles" >&2
		exit 1
	fi
	network=1
fi
# Check the team before any build or upload, so a wrong team costs nothing.
if [ "$notarize" = 1 ] && [ "$team" = "X836BQV3KR" ]; then
	echo "error: team X836BQV3KR is a company identity; Flare never uses it" >&2
	exit 1
fi

cd "$(dirname "$0")/.."
repo="$PWD"
output="$repo/build/Flare.app"

# The version is checked before the identity search and any build, so a bad
# version or a tag that exists costs nothing.
if [ -n "$release" ]; then
	version="$(scripts/app-version.sh --release "$release")" || exit 1
	# The same refusal as app-plist.sh, here too so that it comes before the
	# slow builds and the upload to Apple.
	if [ -z "$(plutil -extract ed_public_key raw -expect string -o - release/config.json 2>/dev/null)" ]; then
		echo "error: ed_public_key of release/config.json is empty; a release build needs the Sparkle public key" >&2
		exit 1
	fi
else
	version="$(scripts/app-version.sh)"
fi

# resolve_feed_url sets feed_url, engine_flags (the go build flags that embed
# it) and feed_line (the "feed:" line that the script prints). A URL of
# FLARE_FEED_URL or feed-url.local goes in with -ldflags, so the owner can
# point one build at a host without a commit. The summary names where the URL
# came from, because three places can hold one (R310, R397). A set but empty
# FLARE_FEED_URL wins over the file (R338), so it builds without the URL of
# feed-url.local even when that file exists.
resolve_feed_url() {
	feed_url=""
	feed_from=""
	if [ -n "${FLARE_FEED_URL+set}" ]; then
		feed_url="$FLARE_FEED_URL"
		feed_from="FLARE_FEED_URL"
	elif [ -f feed-url.local ]; then
		# An editor may leave spaces or a Windows line end around the URL.
		# Only those at the ends go; a space inside stays, so that the check
		# below refuses it.
		feed_url="$(head -n 1 feed-url.local | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
		feed_from="feed-url.local"
	fi
	# With no URL from the two overrides, the engine reads feed_url of
	# trust.json (feedtrust.URL). The script reads it too, only so that the
	# "feed:" line and the --notarize check tell the truth about the build
	# (R340, R397); a set but empty FLARE_FEED_URL also gets here, because no
	# flag of the build can hide trust.json from the engine. plutil reads JSON
	# on macOS. Without -expect string it prints a number or a boolean too,
	# which the engine does not take as a URL. With it, plutil exits 1 when the
	# key is missing, null or not a string, and prints nothing for an empty
	# string; each of these counts as no URL, as it does in the engine.
	if [ -z "$feed_url" ]; then
		trust_url="$(plutil -extract feed_url raw -expect string -o - internal/feedtrust/trust.json 2>/dev/null)" || trust_url=""
		if [ -n "$trust_url" ]; then
			feed_url="$trust_url"
			feed_from="trust.json"
		fi
	fi
	# go build splits the -ldflags value at whitespace, so a space in the URL
	# would break the link or add a linker flag of its own (for example a
	# second -X). A URL never has whitespace, so refuse it before any build.
	case "$feed_url" in
	*[[:space:]]*)
		echo "error: the feed URL from $feed_from has whitespace in it: \"$feed_url\"" >&2
		exit 1
		;;
	esac
	# A notarized build is for other people. The fallback would read a
	# folder that exists only on the pipeline Mac, and plain http lets anyone
	# on the network see and hold back the feed. The check runs before the
	# identity search and the builds, so a missing URL costs nothing. A
	# notarized build may rely on the URL of trust.json with no override
	# (R340, R397).
	if [ "$notarize" = 1 ]; then
		case "$feed_url" in
		https://?*) ;;
		*)
			echo "error: --notarize needs an https:// feed URL in FLARE_FEED_URL, feed-url.local or trust.json (now: \"$feed_url\")" >&2
			exit 1
			;;
		esac
	fi
	# go build takes one -ldflags; a second one would replace the first.
	ldflags="-s -w"
	if [ -z "$feed_url" ]; then
		feed_line="development fallback: the local feed folder"
	else
		feed_line="$feed_url (from $feed_from)"
		# The engine embeds trust.json already, so its URL needs no flag.
		if [ "$feed_from" != "trust.json" ]; then
			ldflags="$ldflags -X github.com/deiu/flare/internal/feedtrust.buildURL=$feed_url"
		fi
	fi
	engine_flags=(-ldflags "$ldflags")
}
resolve_feed_url
# Print it now as well as in the summary, so a build that fails later still
# shows which URL it used.
echo "feed: $feed_line"

# Find the identity first, so a missing one stops before the slow builds.
# Every build signs with the hardened runtime, so no program can load its
# own code into Flare or the engine with DYLD_INSERT_LIBRARIES. The engine
# trusts its parent only by the parent's signature (ruling R236). Only a
# provisioned build gets the Network capabilities. An ad hoc build needs
# one entitlement to load Sparkle (R741, at the signing below).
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

# The build number and the commit are read before the builds, so that they
# name the files that the builds read. A commit that lands during the minutes
# of the build would otherwise leave a binary of the old files under the
# number of the new commit (checked again after the signing, for a release).
build="$(git rev-list --count HEAD)"
commit="$(git describe --always --dirty)"
head_at_start="$(git rev-parse HEAD)"

go build "${engine_flags[@]+"${engine_flags[@]}"}" -o bin/flare-engine ./cmd/flare-engine
# Only a local build compiles the empty state preview of the app
# (app/Sources/Flare/LaunchPreview.swift): it hides things from the panel on
# the owner's launch argument, so a notarized or released binary must not
# hold that code. Every swift build call gets the same flags, or
# --show-bin-path could name the folder of another build.
swift_flags=()
preview_line="off"
if [ "$notarize" = 0 ]; then
	swift_flags=(-Xswiftc -DFLARE_PREVIEW)
	preview_line="on (launch argument -FlarePreview all-clear, all-clear-ignored or empty-tab)"
fi
swift build -c release --package-path app "${swift_flags[@]+"${swift_flags[@]}"}"
bin_dir="$(swift build -c release --package-path app "${swift_flags[@]+"${swift_flags[@]}"}" --show-bin-path)"

# Finder can cache a generic icon if it sees Flare.app before its resources.
# Stage on the same volume so the final move is a rename, not a copy.
mkdir -p "$repo/build"
stage="$(mktemp -d "$repo/build/.flare-build.XXXXXX")"
cleanup() {
	# If the final rename failed or was interrupted, restore the old build.
	# Keep the staging folder if the restore itself fails.
	if [ ! -e "$output" ] && [ -e "$stage/previous.app" ]; then
		mv "$stage/previous.app" "$output" || return 1
	fi
	rm -rf "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
app="$stage/Flare.app"
entitlements="$stage/Flare-adhoc.entitlements"
mkdir -p "$app/Contents/MacOS"
cp "$bin_dir/Flare" "$app/Contents/MacOS/Flare"
# The app finds the engine with Bundle.main.url(forAuxiliaryExecutable:).
cp bin/flare-engine "$app/Contents/MacOS/flare-engine"
# Every build embeds Sparkle, because the binary links it; a local build
# just never starts the updater (R678). ditto keeps the symbolic links of the
# versioned framework, which cp -R does not promise.
mkdir -p "$app/Contents/Frameworks"
ditto "$bin_dir/Sparkle.framework" "$app/Contents/Frameworks/Sparkle.framework"
# The binary finds the framework only through the rpath of the target's
# linker setting. Without it the app would build and sign and then fail at
# launch, so stop here.
if ! otool -l "$app/Contents/MacOS/Flare" | grep -q "path @executable_path/../Frameworks "; then
	echo "error: the Flare binary has no rpath @executable_path/../Frameworks; it could not load Sparkle" >&2
	exit 1
fi

# The committed plist is the template; only the bundle copy gets the version.
# macOS expects dotted numbers in both version keys, so the commit goes in a
# key of its own; --dirty marks a build from a changed tree (ruling R134).
cp app/Info.plist "$app/Contents/Info.plist"
if [ -n "$release" ]; then
	scripts/app-plist.sh "$app/Contents/Info.plist" "$version" "$build" "$commit" --release release/config.json
	updates="on ($(plutil -extract SUFeedURL raw -o - "$app/Contents/Info.plist"))"
else
	scripts/app-plist.sh "$app/Contents/Info.plist" "$version" "$build" "$commit"
	updates="off"
fi

# The icon goes in before the signing, because the signature seals every
# file under Resources; scripts/make-app-icon.sh makes the committed file.
mkdir -p "$app/Contents/Resources"
cp app/Resources/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"

# The MIT License asks that its notice go with every copy, and the signed
# app is a copy. It goes in before the signing, so the signature covers it.
cp LICENSE "$app/Contents/Resources/LICENSE"
# The same holds for the code of others in the bundle: the modules of the
# engine, the Go runtime and Sparkle (scripts/third-party-notices).
cp app/Resources/THIRD_PARTY_NOTICES.txt "$app/Contents/Resources/THIRD_PARTY_NOTICES.txt"

# The Claude Desktop Extension (build/Flare.mcpb) goes into the app as well,
# so that the app can offer it to Claude Desktop. It also goes in before the
# signing, so the signature covers it. It carries the version of this build.
scripts/build-mcpb.sh "$version"
cp build/Flare.mcpb "$app/Contents/Resources/Flare.mcpb"

# Sign from the inside out: Sparkle's inner parts, then the framework, then
# the engine, then the bundle. No --deep, so each signature stays its own
# (R678). Sparkle ships its helpers with an ad hoc signature, which
# notarization refuses, so each one gets the identity and the flags of this
# build. The list and its order are those of Sparkle's "Sandboxing and code
# signing" page for Sparkle 2.6 and later, which matches the parts of the
# pinned 2.6.4; the Downloader keeps the entitlements that Sparkle gave it
# (--preserve-metadata=entitlements).
sparkle="$app/Contents/Frameworks/Sparkle.framework"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$sparkle/Versions/B/XPCServices/Installer.xpc"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --preserve-metadata=entitlements --sign "$identity" "$sparkle/Versions/B/XPCServices/Downloader.xpc"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$sparkle/Versions/B/Autoupdate"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$sparkle/Versions/B/Updater.app"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$sparkle"
codesign --force "${codesign_flags[@]+"${codesign_flags[@]}"}" --sign "$identity" "$app/Contents/MacOS/flare-engine"
# The hardened runtime makes macOS load only code of the app's own team.
# Sparkle signed ad hoc has no team, so an ad hoc app could not load it and
# would not launch. Only an ad hoc build turns that check off, for the app
# alone (R741); the engine and the Sparkle parts load no other code.
app_flags=("${codesign_flags[@]+"${codesign_flags[@]}"}")
validation_line=""
if [ "$network" = 1 ]; then
	python3 -I scripts/network-bundle.py "$app" "$bin_dir" "$team" "$identity" "$notarize"
	filter="$app/Contents/Library/SystemExtensions/dev.deiu.flare.filter.systemextension"
	codesign --force "${codesign_flags[@]}" --entitlements "$stage/FlareFilter.entitlements" --sign "$identity" "$filter"
	codesign --verify --strict "$filter"
	app_flags+=(--entitlements "$stage/Flare.entitlements")
elif [ "$identity" = "-" ]; then
	cat >"$entitlements" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.cs.disable-library-validation</key>
	<true/>
</dict>
</plist>
PLIST
	app_flags+=(--entitlements "$entitlements")
	validation_line="library validation: off (ad hoc build, R741; it never ships)"
fi
codesign --force "${app_flags[@]+"${app_flags[@]}"}" --sign "$identity" "$app"
codesign --verify --deep --strict "$app"
# A check of the signed result, not only of the branch above: a build that
# has an identity, and so may be notarized or given to someone, must never
# carry the entitlement, whatever led to it.
if [ "$identity" != "-" ] || [ "$notarize" = 1 ]; then
	# The entitlements go into a variable first, so that a codesign that
	# cannot read them stops the build; in a pipe, its failure would only
	# make the search miss, and the build would go on (fail closed).
	ents="$(codesign -d --entitlements - --xml "$app" 2>/dev/null)" || {
		echo "error: cannot read the entitlements of the signed app" >&2
		exit 1
	}
	case "$ents" in
	*disable-library-validation*)
		echo "error: a build signed with an identity carries com.apple.security.cs.disable-library-validation" >&2
		exit 1
		;;
	esac
fi

# A release names its commit in the plist, the record and the tag. Refuse,
# before any upload to Apple, when the checkout moved or changed since the
# build began: the binary would not be the code of that commit.
if [ -n "$release" ]; then
	if [ "$(git rev-parse HEAD)" != "$head_at_start" ]; then
		echo "error: HEAD changed during the build; the app does not match its commit. Run the release again" >&2
		exit 1
	fi
	if [ -n "$(git status --porcelain)" ]; then
		echo "error: the tree changed during the build; the app does not match its commit. Run the release again" >&2
		exit 1
	fi
fi

result="not notarized"
if [ "$notarize" = 1 ]; then
	zip="$stage/Flare.zip"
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
fi

# Move the old bundle out whole so Finder never sees its icon disappear
# during cleanup. A local build must not leave an old notarized zip beside it.
if [ -e "$output" ] || [ -L "$output" ]; then
	mv "$output" "$stage/previous.app"
fi
mv "$app" "$repo/build/"
if [ "$notarize" = 1 ]; then
	mv -f "$zip" "$repo/build/Flare.zip"
	result="Accepted and stapled ($repo/build/Flare.zip)"
else
	rm -f "$repo/build/Flare.zip"
fi

echo "bundle: $output"
echo "extension: $repo/build/Flare.mcpb"
echo "version: $version"
echo "build: $build"
echo "commit: $commit"
echo "identity: $label"
echo "feed: $feed_line"
echo "updates: $updates"
if [ "$network" = 1 ]; then
	echo "network: filter bundled (opt-in)"
else
	echo "network: scan only (no profiles)"
fi
echo "empty state preview: $preview_line"
if [ -n "$validation_line" ]; then
	echo "$validation_line"
fi
echo "notarization: $result"
