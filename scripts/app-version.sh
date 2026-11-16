#!/bin/bash
# Prints the version of a build (R677). Run it inside the repo.
#
#   scripts/app-version.sh                    the newest tag v<x.y.z>, else 0.0.0
#   scripts/app-version.sh --release <x.y.z>  that version, if it is new
#
# The tag v<version> is made after the upload of a release, so a release build
# cannot read its version from it and takes it as an argument. Any other build
# takes the version of the last release, which the tag records.
set -euo pipefail

case "${1-}" in
"")
	tag="$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null)" || tag=""
	# A tag such as v1.2.3-rc1 also matches the glob; only three plain numbers
	# are a version.
	if [[ "$tag" =~ ^v([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
		echo "${BASH_REMATCH[1]}"
	else
		echo "0.0.0"
	fi
	;;
--release)
	version="${2-}"
	if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
		echo "error: the release version must be three dotted numbers, not \"$version\"" >&2
		exit 1
	fi
	if git rev-parse -q --verify "refs/tags/v$version" >/dev/null; then
		echo "error: the tag v$version exists already" >&2
		exit 1
	fi
	echo "$version"
	;;
*)
	echo "usage: scripts/app-version.sh [--release <x.y.z>]" >&2
	exit 2
	;;
esac
