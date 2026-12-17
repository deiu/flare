#!/bin/bash
# Builds build/Flare.mcpb: the Flare MCP server as a Claude Desktop Extension
# (an MCP Bundle, https://github.com/modelcontextprotocol/mcpb). Claude
# Desktop shows the icon of an extension, but not the icon that a server of
# claude_desktop_config.json announces, so the extension is how Claude
# Desktop shows the Flare icon. It installs, opens and runs nothing.
#
#   scripts/build-mcpb.sh            version 0.1.0
#   scripts/build-mcpb.sh <version>  that version (scripts/build-app.sh
#                                    passes the version of the app)
#
# The bundle holds no engine. Its entry point is claude-plugin/server/flare-mcp
# (the same launcher as the Claude directory plugin). It runs
# /Applications/Flare.app/Contents/MacOS/flare-engine mcp, so the extension
# always runs the engine of the installed app. The build needs no installed app.
#
# A .mcpb file is a zip with manifest.json at its root (MCPB README.md). A
# plain zip is enough, so the build needs no npm package; the official CLI
# can check the result: npx -y @anthropic-ai/mcpb@2.1.2 validate build/mcpb
set -euo pipefail

# The default is the version of scripts/build-app.sh. The committed
# app/Info.plist holds only "0", which is not a version that the manifest
# should carry.
version="${1:-0.1.0}"
case "$version" in
"" | *[!0-9.]* | .* | *. | *..*)
	echo "error: the version must be dotted numbers, for example 0.1.0 (now: \"$version\")" >&2
	exit 1
	;;
esac

cd "$(dirname "$0")/.."
repo="$PWD"
stage="$repo/build/mcpb"
out="$repo/build/Flare.mcpb"

# A new staging folder each time, so that no file of an older build gets
# into the zip.
rm -rf "$stage" "$out"
mkdir -p "$stage/server"
cp app/Resources/mcpb/manifest.json "$stage/manifest.json"
cp claude-plugin/server/flare-mcp "$stage/server/flare-mcp"
# Claude Desktop runs the entry point, and zip keeps the mode, so it must be
# executable here even when a checkout lost the bit.
chmod 755 "$stage/server/flare-mcp"

# The committed manifest has version 0.0.0; only the bundle copy gets the
# version, as with Info.plist in scripts/build-app.sh. plutil writes JSON
# back as JSON.
plutil -replace version -string "$version" "$stage/manifest.json"

# The MCPB validator recommends a 512 x 512 PNG icon at a path relative to
# the bundle root.
sips -z 512 512 app/Resources/AppIcon-1024.png --out "$stage/icon.png" >/dev/null

# The files are named one by one, so that nothing else (a .DS_Store) gets
# in. -X leaves out the owner and the times of each file, which the bundle
# does not need; the mode stays, and the unpack of the MCPB tools restores it.
(cd "$stage" && zip -q -X "$out" manifest.json icon.png server/flare-mcp)

echo "extension: $out"
echo "version: $version"
