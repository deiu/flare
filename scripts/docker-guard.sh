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
#   - FLARE_PIPELINE_CONFIG is set in the shell or in .env. Compose no longer
#     reads it (R419), so the service would start with the default config of
#     the repo, without the owner's ecosystems and upload, and say nothing.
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
#   - The config folder has no pipeline.yaml, holds feed.key, r2.credentials
#     or pipeline.db, or its pipeline.yaml has an out_dir other than
#     /data/feed. The one-off container checks it, so this
#     check runs only when the volume exists and the third argument is not 1.
#   - The look into the volume fails (for example a missing key file or a
#     missing config folder).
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

# Make does not read .env; only compose does. So the guard looks at the shell
# and at the .env of this folder (the folder of make and of compose). It only
# looks for the name and never prints a value of .env.
old_config=""
if [ -n "${FLARE_PIPELINE_CONFIG:-}" ]; then
	old_config="the shell"
elif [ -f .env ] && grep -Eq '^[[:space:]]*(export[[:space:]]+)?FLARE_PIPELINE_CONFIG[[:space:]]*[=:]' .env; then
	old_config=".env"
fi
if [ -n "$old_config" ]; then
	cat >&2 <<EOF
error: FLARE_PIPELINE_CONFIG is set in $old_config, but compose no longer reads it.
Compose now mounts a folder, not a file. Put your config copy in a folder of
its own as pipeline.yaml, set FLARE_PIPELINE_CONFIG_DIR to that folder (full
path), and remove FLARE_PIPELINE_CONFIG. deploy/docker/README.md, section 3,
has the steps.
EOF
	exit 1
fi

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
	# The same container also looks at the config folder (R419), as the
	# service mounts it, so the guard reads no file of the Mac and no value
	# of .env. A folder with no pipeline.yaml makes every run fail, and a
	# folder with a key, credentials or a database gives them to every
	# service that mounts it. Every config must keep out_dir: /data/feed,
	# the folder that the feed service serves.
	docker compose -p "$project" run --rm --no-deps --entrypoint sh pipeline \
		-c 'd=/etc/flare-pipeline; [ -f "$d/pipeline.yaml" ] || exit 11; grep -Eq "^out_dir:[[:space:]]*\"?/data/feed/?\"?[[:space:]]*(#.*)?\$" "$d/pipeline.yaml" || exit 13; for n in feed.key r2.credentials pipeline.db; do [ -e "$d/$n" ] && exit 12; done; if [ -e /data/pipeline.db ] || [ -e /data/feed ]; then exit 0; fi; exit 10' >"$log" 2>&1
	code=$?
	case "$code" in
	0) has_data=yes ;;
	10) ;;
	11)
		rm -f "$log"
		echo "error: the config folder (FLARE_PIPELINE_CONFIG_DIR) has no file named pipeline.yaml" >&2
		exit 1
		;;
	12)
		rm -f "$log"
		echo "error: the config folder (FLARE_PIPELINE_CONFIG_DIR) holds a key, credentials or a database; use a folder that holds only pipeline.yaml" >&2
		exit 1
		;;
	13)
		rm -f "$log"
		echo "error: the config folder's pipeline.yaml (FLARE_PIPELINE_CONFIG_DIR) must keep out_dir: /data/feed" >&2
		exit 1
		;;
	*)
		cat "$log" >&2
		rm -f "$log"
		echo "error: could not look into the volume $volume or mount the config folder (exit code $code)" >&2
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
