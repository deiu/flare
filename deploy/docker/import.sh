#!/bin/sh
# flare-import copies the data of a launchd install into an empty /data
# volume, one time: pipeline.db with its -wal and -shm files, and the feed
# folder. The volume then continues the same feed at the next seq, so the
# apps that read the old feed keep working. A new empty volume would start a
# new feed at seq 1: those apps would keep their old data and say on each scan
# that the feed host served an older feed, until "flare-engine sync --reset".
#
# The source folder is the first argument, else /import. The cache is not
# copied: each source fills it again in its next run.
#
# Nothing else may write the source while this runs (stop the launchd job, no
# "make feed"). The run lock of the Mac does not reach into the container, so
# this script cannot see a running job.
set -eu

src="${1:-/import}"
tmp=/data/import.tmp

if [ ! -f "$src/pipeline.db" ] || [ ! -d "$src/feed" ]; then
	echo "flare-import: $src must hold pipeline.db and the feed folder" >&2
	exit 1
fi
# A volume with data already has a feed of its own; copying over it would mix
# two feeds.
if [ -e /data/pipeline.db ] || [ -e /data/feed ]; then
	echo "flare-import: /data already holds a pipeline.db or a feed folder; use a new volume" >&2
	exit 1
fi

# The files go to a temporary folder first, so a failed copy (for example a
# full disk) leaves no half database where the pipeline would open it.
rm -rf "$tmp"
mkdir "$tmp"
trap 'rm -rf "$tmp"' EXIT
cp "$src/pipeline.db" "$tmp/"
# The -wal file can hold the newest transactions; without it the database
# can be older than the feed folder, and the next run refuses to publish.
for ext in -wal -shm; do
	if [ -f "$src/pipeline.db$ext" ]; then
		cp "$src/pipeline.db$ext" "$tmp/"
	fi
done
cp -R "$src/feed" "$tmp/feed"
mv "$tmp"/pipeline.db* /data/
mv "$tmp/feed" /data/feed
echo "flare-import: copied pipeline.db and the feed folder into /data"
flare-pipeline runs --limit 1
