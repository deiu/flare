#!/bin/bash
# Writes the version keys, the notification style key, and for a release the update keys, into the bundle
# copy of Info.plist (R677).
#
#   scripts/app-plist.sh <plist> <version> <build> <commit> [--release <config.json>]
#
# Only a release build gets the Sparkle keys, so a local build never checks
# for updates and never offers to replace itself with the public release (spec
# 5). Every check runs before the first write, so a refusal leaves the file as
# it was.
set -euo pipefail

if [ "$#" -ne 4 ] && [ "$#" -ne 6 ]; then
	echo "usage: scripts/app-plist.sh <plist> <version> <build> <commit> [--release <config.json>]" >&2
	exit 2
fi
plist="$1"
version="$2"
build="$3"
commit="$4"
config=""
if [ "$#" -eq 6 ]; then
	if [ "$5" != "--release" ]; then
		echo "usage: scripts/app-plist.sh <plist> <version> <build> <commit> [--release <config.json>]" >&2
		exit 2
	fi
	config="$6"
fi

if [ -n "$config" ]; then
	# Without -expect string plutil would print a number too; a missing key
	# or an empty string both count as empty.
	feed_url="$(plutil -extract feed_url raw -expect string -o - "$config" 2>/dev/null)" || feed_url=""
	ed_key="$(plutil -extract ed_public_key raw -expect string -o - "$config" 2>/dev/null)" || ed_key=""
	if [ -z "$ed_key" ]; then
		echo "error: ed_public_key of $config is empty; a release build needs the Sparkle public key" >&2
		exit 1
	fi
	if [ -z "$feed_url" ]; then
		echo "error: feed_url of $config is empty" >&2
		exit 1
	fi
fi

# macOS expects dotted numbers in both version keys, so the commit goes in a
# key of its own (ruling R134).
plutil -replace CFBundleShortVersionString -string "$version" "$plist"
plutil -replace CFBundleVersion -string "$build" "$plist"
plutil -replace FlareCommit -string "$commit" "$plist"

# macOS reads this key when Flare first asks for notifications, and asks for
# banners that stay on screen. It has no effect for a Mac that already has a
# notification setting for Flare (R790). Every build gets it, not only a
# release.
plutil -replace NSUserNotificationAlertStyle -string alert "$plist"

if [ -n "$config" ]; then
	plutil -replace SUFeedURL -string "$feed_url" "$plist"
	plutil -replace SUPublicEDKey -string "$ed_key" "$plist"
	# The app runs its own hourly probe (R791), so Sparkle schedules no
	# check. The key stays, set to false, because with no key Sparkle asks the
	# person for permission to check.
	plutil -replace SUEnableAutomaticChecks -bool false "$plist"
	# Sparkle never installs without the person's "Install Update".
	plutil -replace SUAllowsAutomaticUpdates -bool false "$plist"
	# The check sends nothing about the Mac.
	plutil -replace SUEnableSystemProfiling -bool false "$plist"
fi
