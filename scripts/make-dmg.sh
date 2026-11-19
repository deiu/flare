#!/bin/bash
# Makes the disk image of a release (R682, R743): a volume "Flare" that holds
# the app and a link to /Applications, in a laid-out Finder window with a
# background picture and an arrow from the app to the link, so that the person
# installs Flare by dragging it onto the link. It only makes the file;
# scripts/release-build.sh signs, notarizes and staples it.
#
#   scripts/make-dmg.sh <app> <out.dmg>
#
# dmgbuild makes the image from app/Resources/dmg/settings.py (HFS+, UDZO). It
# writes the window's .DS_Store itself, because Finder through AppleScript on
# macOS 26 drops the background and the icon size. It runs on the Mac that
# holds the signing keys, so uv installs it from
# app/Resources/dmg/requirements.txt only, with every version and every file's
# hash pinned, into a virtual environment under build/ (git-ignored) that is
# made for each run and removed on every exit, also after a failure.
set -euo pipefail

if [ "$#" -ne 2 ] || [ -z "$1" ] || [ -z "$2" ]; then
	echo "usage: scripts/make-dmg.sh <app> <out.dmg>" >&2
	exit 2
fi
# One trailing slash goes, as a shell completion adds it: settings.py takes
# the name with Python's os.path.basename, which gives an empty name for a
# path that ends in a slash, and the icon position would then name nothing.
app="${1%/}"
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
if ! command -v uv >/dev/null 2>&1; then
	echo "error: uv is not installed; it installs dmgbuild, which makes the .dmg: brew install uv" >&2
	exit 1
fi

# The layout files and the venv are found from this script, not from the
# working folder, so the script works from any folder.
root="$(cd "$(dirname "$0")/.." && pwd)"
layout="$root/app/Resources/dmg"
venv="$root/build/dmgbuild"
name="$(basename "$app")"

mount=""
spec=""
attached=0
started=0
made=0
# Each step of the cleanup ends in || true, so a step that fails never stops
# the steps after it.
cleanup() {
	# A detach just after a mount can be refused as busy while Spotlight looks
	# at the volume; forcing it then keeps a good image from failing the run.
	if [ "$attached" = 1 ]; then
		hdiutil detach -quiet "$mount" || hdiutil detach -quiet -force "$mount" || true
	fi
	# Only an image that this run started is removed, never the file of a
	# caller, and only when the check below did not pass, so the caller never
	# signs a partial image. It goes before the venv, the slowest step.
	if [ "$started" = 1 ] && [ "$made" != 1 ]; then
		rm -f "$out" || true
	fi
	if [ -n "$mount" ]; then
		rmdir "$mount" 2>/dev/null || true
	fi
	if [ -n "$spec" ]; then
		rm -f "$spec" || true
	fi
	rm -rf "$venv" || true
}
trap cleanup EXIT
# bash runs the EXIT trap after an INT or a TERM only when the signal itself
# is trapped.
trap 'exit 130' INT
trap 'exit 143' TERM

# No interpreter is downloaded in the middle of a release: a Mac without a
# Python 3.10 or later stops here, and gets one once, as a setup step.
rm -rf "$venv"
mkdir -p "$(dirname "$venv")"
# --no-config: no uv.toml or pyproject.toml of this Mac or of a parent folder
# changes the index, the cache or the Python of the run.
uv venv --no-config --quiet --no-python-downloads --python ">=3.10" "$venv" || {
	echo "error: no Python 3.10 or later for dmgbuild; install one once with: uv python install 3.12" >&2
	exit 1
}
# --require-hashes refuses a file or a package that requirements.txt does not
# list, whatever uv's cache holds, and --no-build runs no package's build code.
uv pip install --no-config --quiet --python "$venv/bin/python" \
	--require-hashes --no-build -r "$layout/requirements.txt"

started=1
"$venv/bin/dmgbuild" \
	-s "$layout/settings.py" \
	-D app="$app" \
	-D volicon="$root/app/Resources/AppIcon.icns" \
	-D background="$layout/background.png" \
	Flare "$out"

# dmgbuild copies the app in with ditto and ignores its exit status, so a copy
# that fails still leaves an image that holds only the background and the
# link (seen once in Foxy, and found only by a person who opened the image).
# So the image is opened read-only and must hold the whole app, the link and
# the window layout before the caller signs it or sends it to Apple.
#
# mtree and not diff -r: diff follows the links of Sparkle.framework, skips
# the real folders behind them as a "directory loop" and still exits 0.
# mtree reads links as links and fails on a missing or changed file.
spec="$(mktemp "${TMPDIR:-/tmp}/flare-dmg-spec.XXXXXX")"
mtree -c -k type,link,size,mode,sha256digest -p "$app" >"$spec"
mount="$(mktemp -d "${TMPDIR:-/tmp}/flare-dmg.XXXXXX")"
hdiutil attach -readonly -nobrowse -noautoopen -mountpoint "$mount" "$out" >/dev/null
attached=1
if ! mtree -p "$mount/$name" <"$spec" >&2; then
	echo "error: $out does not hold the whole $name; see the output of dmgbuild above" >&2
	exit 1
fi
if [ "$(readlink "$mount/Applications" || true)" != /Applications ]; then
	echo "error: $out has no link to /Applications" >&2
	exit 1
fi
if [ ! -f "$mount/.DS_Store" ]; then
	echo "error: $out has no window layout (.DS_Store)" >&2
	exit 1
fi
# --strict, as the engine's check of the installed app (R189) is strict: it
# also refuses Finder information on the copy, which settings.py must not
# add. Only for an app that verifies before the copy: an unsigned app says
# nothing about the copy.
if ! codesign --verify --strict "$app" 2>/dev/null; then
	echo "note: $app does not verify with --strict, so the signature of the copy is not checked" >&2
elif ! codesign --verify --strict "$mount/$name"; then
	echo "error: the signature of $name in $out does not verify with --strict" >&2
	exit 1
fi
made=1
