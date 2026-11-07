#!/bin/bash
# Makes app/Resources/AppIcon.icns and docs/design/ui/renders/app-icon.png
# from the drawing in app/Sources/FlareKit/Views/AppIcon.swift. The FlareIcon
# program draws the PNG files off screen; iconutil packs them. Run it only
# after a change to the drawing, and commit both files: a bundle build uses
# the committed .icns and does not run this script.
set -euo pipefail

cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
iconset="$work/AppIcon.iconset"

swift run -c release --package-path app FlareIcon "$iconset"
mkdir -p app/Resources
iconutil -c icns -o app/Resources/AppIcon.icns "$iconset"
cp "$iconset/icon_512x512@2x.png" docs/design/ui/renders/app-icon.png

echo "icon: app/Resources/AppIcon.icns"
echo "render: docs/design/ui/renders/app-icon.png"
