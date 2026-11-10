#!/bin/sh
# flare-hourly runs "flare-pipeline run" once an hour, for ever. It is the
# container form of the launchd job (StartInterval 3600). The arguments go to
# "flare-pipeline run" unchanged.
#
# A run starts one hour after the last run started, as with launchd, so the
# feed keeps an hourly rhythm. A run that takes longer than one hour is
# followed at once by the next one. Only one run goes at a time.
#
# Every exit code is a normal result of one run (deploy/README.md, "Exit
# codes"): the loop logs it and waits for the next run. The container stops
# only on a stop signal.
set -u

# FLARE_RUN_INTERVAL sets the seconds from one run start to the next; tests
# use a few seconds. A value that is not a positive whole number falls back
# to one hour, so a typo cannot start runs back to back with no wait.
interval="${FLARE_RUN_INTERVAL:-3600}"
case "$interval" in
"" | *[!0-9]* | 0*)
	echo "flare-hourly: FLARE_RUN_INTERVAL=\"$interval\" is not a positive number of seconds; using 3600"
	interval=3600
	;;
esac
child=""

# The shell waits on its child in the background, so a stop signal reaches
# this trap at once. The trap passes the signal to the run, which stops
# cleanly (exit code 1; a stop during the upload comes after the publish, so
# the local feed is published), and waits for it. Without this,
# "docker compose stop" would kill the run in the middle.
stop() {
	if [ -n "$child" ]; then
		kill -TERM "$child" 2>/dev/null
		# The redirect hides the shell's "Terminated" note for a killed sleep.
		wait "$child" 2>/dev/null
	fi
	echo "flare-hourly: stopped"
	exit 0
}
trap stop TERM INT

meaning() {
	case "$1" in
	0) echo "the run is complete" ;;
	1) echo "fatal error, deadline or stop; see the lines above" ;;
	2) echo "one or more sources failed; the feed was published" ;;
	3) echo "another run holds the lock; this run did nothing" ;;
	4) echo "the publish or the upload was refused because shards lost many records" ;;
	5) echo "the feed was published in the local folder, but the upload failed" ;;
	6) echo "the bucket holds a newer feed (or other bytes at the same seq) than the restored state; the state was not saved" ;;
	64) echo "usage error" ;;
	*) echo "unknown exit code" ;;
	esac
}

while :; do
	start=$(date +%s)
	echo "flare-hourly: run started at $(date -u -d "@$start" +%Y-%m-%dT%H:%M:%SZ)"
	flare-pipeline run "$@" &
	child=$!
	wait "$child"
	code=$?
	child=""
	next=$((start + interval))
	now=$(date +%s)
	wait_for=$((next - now))
	if [ "$wait_for" -lt 0 ]; then
		wait_for=0
		next=$now
	fi
	echo "flare-hourly: run ended with exit code $code ($(meaning "$code")); next run at $(date -u -d "@$next" +%Y-%m-%dT%H:%M:%SZ)"
	sleep "$wait_for" &
	child=$!
	wait "$child"
	child=""
done
