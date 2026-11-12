#!/bin/sh
# Writes app/Tests/FlareKitTests/Fixtures/output.json: the JSON of a real
# flare-engine scan, so the app's decode tests read what the engine writes and
# not what someone thinks it writes. Then it writes the Docker fixture,
# docker-output.json, through a Go test (see the end). Run it from anywhere;
# run it again when the engine output changes, and commit the new fixtures.
#
# The scan reads only golden layer 1 inputs and the frozen test feed, never
# this Mac and never ~/Library/Application Support/Flare/:
#   - mac-runtimes gives --root and --home (things on this Mac, with the time
#     word later; the Command Line Tools Python is later since R667),
#   - code-npm and code-malicious give --folders (things in the code, with the
#     time words today and this_week; the tools repo of code-npm is this_week
#     since R668, because its one critical flaw is in a dev dependency).
# No single case has both places, so the scan takes the root and home of one
# case and the code folders of two others. That is one engine run, so no
# merge of two outputs is needed.
#
# The scan syncs from the local test feed folder. --no-sync would leave the
# temp database without the npm shard, and a scan without a sync marks every
# thing scan_incomplete, which is not what the app sees.
set -eu

repo=$(cd "$(dirname "$0")/.." && pwd -P)
layer1="$repo/testdata/golden/layer1"
out="$repo/app/Tests/FlareKitTests/Fixtures/output.json"

# pwd -P gives the real path (/private/var/...), which is the form the engine
# writes, so the path rewrite below finds every path.
tmp=$(cd "$(mktemp -d)" && pwd -P)
trap 'rm -rf "$tmp"' EXIT

(cd "$repo" && go build -o "$tmp/flare-engine" ./cmd/flare-engine && go run ./scripts/build-test-feed "$tmp/feed")

# A copy, because a case commits a .git folder as dot-git (Git cannot commit a
# folder named .git) and the repo of a lock file starts at its .git folder.
# This is what internal/harness/golden.go does in goldenCopyInput.
cp -R "$layer1/mac-runtimes/input" "$tmp/mac"
mkdir -p "$tmp/mac/root" "$tmp/mac/home"
cp -R "$layer1/code-npm/input/code" "$tmp/code-npm"
cp -R "$layer1/code-malicious/input/code" "$tmp/code-malicious"
# The list is complete before the first rename, so the walk never sees a
# folder that the loop is moving.
find "$tmp/code-npm" "$tmp/code-malicious" -type d -name dot-git -prune -print >"$tmp/dot-gits"
while read -r g; do
	mv "$g" "$(dirname "$g")/.git"
done <"$tmp/dot-gits"

# --areas leaves out docker, so the scan never asks the Docker of this Mac.
# Exit 2 means that the output has error lines; it is still a result.
status=0
"$tmp/flare-engine" scan --format json \
	--areas mac,code \
	--data "$tmp/data" \
	--feed "$tmp/feed" \
	--pubkey "$repo/testdata/golden/feed/test.key.pub" \
	--root "$tmp/mac/root" \
	--home "$tmp/mac/home" \
	--folders "$tmp/code-npm,$tmp/code-malicious" \
	>"$tmp/output.json" || status=$?
if [ "$status" -ne 0 ] && [ "$status" -ne 2 ]; then
	echo "app-fixture: flare-engine scan exited $status" >&2
	exit 1
fi

# The temp folder changes on every run; a fixed folder name keeps the diff of
# a new fixture to what the engine changed.
mkdir -p "$(dirname "$out")"
sed "s|$tmp|/tmp/flare-fixture|g" "$tmp/output.json" >"$out"

# The fixture goes into Git, so it must not name this Mac
# (inventory-stays-on-the-mac). A path that the rewrite above missed stops
# the script and leaves no fixture behind.
if grep -q -e '/Users/' -e '/private/' -e '/var/folders' -e "$HOME" "$out"; then
	echo "app-fixture: the output still names this Mac; no fixture written" >&2
	rm -f "$out"
	exit 1
fi
echo "wrote $out"

# The Docker fixture needs a fake Docker, which the CLI never uses, so a Go
# test of the engine writes it with the same path rewrite and guard (ruling
# R572). -count=1 keeps go test from giving a cached pass that writes no file.
(cd "$repo" && FLARE_WRITE_FIXTURE=1 go test -count=1 ./internal/engine/ -run '^TestWriteTheAppDockerFixture$')
echo "wrote $repo/app/Tests/FlareKitTests/Fixtures/docker-output.json"
