#!/bin/bash
# Builds build/Flare.app: the Swift app with the Go engine inside it.
# It never installs, copies to /Applications, launches or runs anything.
set -euo pipefail

cd "$(dirname "$0")/.."
repo="$PWD"
app="$repo/build/Flare.app"

go build -o bin/flare-engine ./cmd/flare-engine
swift build -c release --package-path app
bin_dir="$(swift build -c release --package-path app --show-bin-path)"

rm -rf "$app"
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

# Sign the inner engine first, then the bundle. No --deep, so each
# signature stays its own. No hardened runtime: it is for notarized builds.
codesign --force --sign "$identity" "$app/Contents/MacOS/flare-engine"
codesign --force --sign "$identity" "$app"
codesign --verify --deep --strict "$app"

echo "bundle: $app"
echo "version: $version"
echo "build: $build"
echo "commit: $commit"
echo "identity: $label"
