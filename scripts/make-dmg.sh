#!/bin/bash
# Makes the disk image of a release (R682): a volume "Flare" that holds the app
# and a link to /Applications, so that the person installs Flare by dragging
# it onto the link. It only makes the file; scripts/release-build.sh signs,
# notarizes and staples it.
#
#   scripts/make-dmg.sh <app> <out.dmg>
#
# HFS+ and UDZO (zlib-compressed, read-only) open on every macOS that Flare
# supports. hdiutil makes the image from a staging folder, which this script
# removes on every exit, also after a failure.
set -euo pipefail

if [ "$#" -ne 2 ] || [ -z "$1" ] || [ -z "$2" ]; then
	echo "usage: scripts/make-dmg.sh <app> <out.dmg>" >&2
	exit 2
fi
app="$1"
out="$2"

if [ ! -d "$app" ]; then
	echo "error: $app is not an app folder" >&2
	exit 1
fi
# A .dmg of a release is never replaced in place: the caller removes an old
# one on purpose, so a file here is a mistake of the caller. -L also catches a
# link that points nowhere.
if [ -e "$out" ] || [ -L "$out" ]; then
	echo "error: $out exists" >&2
	exit 1
fi

staging="$(mktemp -d "${TMPDIR:-/tmp}/flare-dmg.XXXXXX")"
trap 'rm -rf "$staging"' EXIT

# ditto keeps the signature, the extended attributes and the links of the
# bundle, which cp may not.
ditto "$app" "$staging/$(basename "$app")"
ln -s /Applications "$staging/Applications"

hdiutil create -volname Flare -srcfolder "$staging" -fs HFS+ -format UDZO "$out"
