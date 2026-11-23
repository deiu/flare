#!/bin/bash
# Makes app/Resources/AppIcon.icns, docs/design/ui/renders/app-icon.png and
# the two MCP icons in internal/agent/
# from the master app/Resources/AppIcon-1024.png, which
# scripts/extract-icons.py cuts out of the owner's design image (ruling
# R422). sips scales the master to each size of the iconset; iconutil packs
# them. Run it only after a new master, and commit both files: a bundle build
# uses the committed .icns and does not run this script.
set -euo pipefail

cd "$(dirname "$0")/.."
master=app/Resources/AppIcon-1024.png
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
iconset="$work/AppIcon.iconset"
mkdir -p "$iconset"

# iconutil accepts only these names. A 2x file has the pixels of the next
# size up, so icon_16x16@2x.png is the same picture as icon_32x32.png.
sizes=(
  "icon_16x16.png 16" "icon_16x16@2x.png 32"
  "icon_32x32.png 32" "icon_32x32@2x.png 64"
  "icon_128x128.png 128" "icon_128x128@2x.png 256"
  "icon_256x256.png 256" "icon_256x256@2x.png 512"
  "icon_512x512.png 512" "icon_512x512@2x.png 1024"
)
for entry in "${sizes[@]}"; do
  read -r name px <<<"$entry"
  # sips -z takes the height first, then the width; the icon is square.
  sips -z "$px" "$px" "$master" --out "$iconset/$name" >/dev/null
done

iconutil -c icns -o app/Resources/AppIcon.icns "$iconset"
cp "$master" docs/design/ui/renders/app-icon.png

# The homepage shows the icon at most 256 pixels wide.
mkdir -p site/images
sips -Z 256 "$master" --out site/images/icon.png >/dev/null

# The MCP server announces the icon to its clients as a data URI, so it
# embeds two small copies (internal/agent/mcp.go). They are made here so that
# a new master keeps them in step.
sips -z 64 64 "$master" --out internal/agent/icon-64.png >/dev/null
sips -z 256 256 "$master" --out internal/agent/icon-256.png >/dev/null

echo "icon: app/Resources/AppIcon.icns"
echo "mcp icons: internal/agent/icon-64.png internal/agent/icon-256.png"
echo "render: docs/design/ui/renders/app-icon.png"
echo "site icon: site/images/icon.png"
