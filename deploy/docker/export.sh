#!/bin/sh
# flare-export copies the state of the /data volume into an empty folder, one
# time, for the handover to the feed workflow: pipeline.db with its -wal and
# -shm files, the feed folder and the cache. "deploy/ci/state.sh put" then
# sends that folder to the state bucket. It is the reverse of flare-import.
#
# The folder is the first argument, else /export. Run it as
#   docker compose run --rm --no-deps -v "<Mac folder>:/export" \
#     --entrypoint flare-export pipeline
#
# The Docker service must be stopped (make docker-stop), after a run has
# ended. The run lock does not reach into this container, so the script
# cannot see a running service; a copy taken while a run writes can hold a
# pipeline.db that does not match its -wal and its feed folder.
set -eu

dst="${1:-/export}"
tmp="$dst/export.tmp"

if [ ! -d "$dst" ]; then
	echo "flare-export: $dst is not a folder" >&2
	exit 1
fi
if [ ! -f /data/pipeline.db ] || [ ! -d /data/feed ]; then
	echo "flare-export: /data must hold pipeline.db and the feed folder" >&2
	exit 1
fi
# A folder with files in it would mix two states.
if [ -n "$(ls -A "$dst")" ]; then
	echo "flare-export: $dst is not empty; use a new folder" >&2
	exit 1
fi

# The files go to a temporary folder first, so a failed copy (for example a
# full disk) leaves no half database in the folder that state.sh reads.
mkdir "$tmp"
trap 'rm -rf "$tmp"' EXIT
cp /data/pipeline.db "$tmp/"
# The -wal file can hold the newest transactions; without it the database
# can be older than the feed folder, and the next run refuses to publish.
for ext in -wal -shm; do
	if [ -f "/data/pipeline.db$ext" ]; then
		cp "/data/pipeline.db$ext" "$tmp/"
	fi
done
cp -R /data/feed "$tmp/feed"
# The cache is large, but the workflow needs it: with no cache the next run
# downloads every source again.
if [ -d /data/cache ]; then
	cp -R /data/cache "$tmp/cache"
fi
mv "$tmp"/pipeline.db* "$dst/"
mv "$tmp/feed" "$dst/feed"
if [ -d "$tmp/cache" ]; then
	mv "$tmp/cache" "$dst/cache"
fi
echo "flare-export: copied pipeline.db, the feed folder and the cache into $dst"
flare-pipeline runs --limit 1
