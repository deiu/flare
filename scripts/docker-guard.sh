#!/bin/sh
# docker-guard.sh checks, before `make docker-start` and `make docker-rebuild`
# start the feed service, that the start cannot make a second feed. It starts
# no service. To look into the volume, it runs one one-off container, which
# builds the image first when it is missing.
#
# usage: scripts/docker-guard.sh <compose project> <launchd label> <new feed: 1 or other>
#
# It refuses (exit 1) in these cases:
#   - The project name is empty or has a character outside a-z, 0-9, _ and -.
#     Compose would refuse it too, but the name also goes into commands here.
#   - Docker does not answer. Without Docker, the volume cannot be checked,
#     and "the volume is empty" would be a false message.
#   - The launchd job is loaded, or launchd does not give a clear answer. The
#     job and the service each have their own pipeline.db, and the run lock
#     works only for one database, so both would publish two feeds that grow
#     apart, with no warning.
#   - The volume holds no pipeline.db and no feed folder, and the third
#     argument is not 1. The service would then start a new feed at seq 1,
#     which every app that read the old feed refuses until
#     "flare-engine sync --reset". The one-time import keeps the old feed.
#   - The look into the volume fails (for example a missing key file).
#
# LAUNCHD_DOMAIN replaces the launchd domain "gui/<uid>", only so that a test
# can see the refusal when launchd gives no clear answer.
set -u

project="$1"
label="$2"
new_feed="$3"
volume="${project}_feed-data"

case "$project" in
"" | *[!a-z0-9_-]*)
	echo "error: the compose project name \"$project\" must be one or more of a-z, 0-9, _ and -" >&2
	exit 1
	;;
esac

if ! docker info >/dev/null 2>&1; then
	echo "error: Docker does not answer; start Docker Desktop" >&2
	exit 1
fi

# launchctl print exits 0 for a loaded job and 113 for a job that is not
# loaded. Any other code is no clear answer, and the guard fails closed.
domain="${LAUNCHD_DOMAIN:-gui/$(id -u)}"
/bin/launchctl print "$domain/$label" >/dev/null 2>&1
code=$?
case "$code" in
113) ;;
0)
	cat >&2 <<EOF
error: the launchd job $label is loaded. It publishes its own feed, and two
writers make two feeds that grow apart, with no warning. Stop and disable it
first (disable keeps it from loading again at the next login):

  launchctl bootout gui/\$(id -u)/$label
  launchctl disable gui/\$(id -u)/$label
EOF
	exit 1
	;;
*)
	echo "error: launchctl print $domain/$label exited with code $code, so it is not clear whether the launchd job is loaded" >&2
	exit 1
	;;
esac

if [ "$new_feed" = 1 ]; then
	exit 0
fi

# The volume is only looked at, never made: "docker compose run" would make
# an empty volume, so it runs only when the volume is already there.
has_data=no
if docker volume inspect "$volume" >/dev/null 2>&1; then
	# The one-off container needs the image. A build can take minutes, so it
	# runs here with its output, not hidden in the log below.
	if ! docker image inspect "${project}-pipeline" >/dev/null 2>&1; then
		echo "docker-guard: the image is missing; building it to look into the volume"
		docker compose -p "$project" build pipeline || exit 1
	fi
	log=$(mktemp)
	docker compose -p "$project" run --rm --no-deps --entrypoint sh pipeline \
		-c 'if [ -e /data/pipeline.db ] || [ -e /data/feed ]; then exit 0; fi; exit 10' >"$log" 2>&1
	code=$?
	case "$code" in
	0) has_data=yes ;;
	10) ;;
	*)
		cat "$log" >&2
		rm -f "$log"
		echo "error: could not look into the volume $volume (exit code $code)" >&2
		exit 1
		;;
	esac
	rm -f "$log"
fi
if [ "$has_data" = yes ]; then
	exit 0
fi

cat >&2 <<EOF
error: the volume $volume holds no pipeline.db and no feed folder.
A start now makes a new feed at seq 1. Every app that read your old feed
refuses it until "flare-engine sync --reset" on each Mac.

To keep your feed, import it one time (with the launchd job stopped):

  docker compose -p $project run --rm --no-deps \\
    -v "\$HOME/Library/Application Support/flare-pipeline:/import:ro" \\
    --entrypoint flare-import pipeline

To start a new feed on purpose, run the same make command with NEW_FEED=1.
EOF
exit 1
