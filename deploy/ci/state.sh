#!/bin/sh
# state.sh keeps the state of the feed pipeline (pipeline.db with its -wal and
# -shm files, the feed folder and the cache) in a private R2 bucket, so that
# each run of the workflow starts where the last one ended.
#
#   state.sh get <dir>   restore the current state into <dir> (empty or new)
#   state.sh put <dir>   save the state in <dir> as the new current state
#   state.sh prune       delete the old archives
#
# Exit codes: 0 done, 1 error, 3 (get only) the bucket has no state yet.
#
# The bucket holds the archives states/<UTC time>-<label>.tar.zst and the
# object "current", which names the newest good archive and its SHA-256. An
# archive goes up first and "current" last, so a failed upload leaves the
# old state in use.
#
# Settings: FLARE_STATE_CREDENTIALS (a file with the lines access_key_id=<id>
# and secret_access_key=<secret>), FLARE_STATE_ENDPOINT, FLARE_STATE_BUCKET
# (default flare-state), FLARE_STATE_KEEP (archives to keep, default 6,
# because a run of the workflow that publishes saves two) and
# FLARE_STATE_LABEL (default manual; the workflow passes the run ID).
#
# The archive goes through zstd and a pipe, not through tar's own compression
# flag, because the BSD tar of macOS (where the owner runs "put" once, for the
# handover) and the GNU tar of the runner do not share one.
set -eu

bucket="${FLARE_STATE_BUCKET:-flare-state}"
keep="${FLARE_STATE_KEEP:-6}"
label="${FLARE_STATE_LABEL:-manual}"
endpoint="${FLARE_STATE_ENDPOINT:-}"
creds="${FLARE_STATE_CREDENTIALS:-}"

die() {
	echo "state.sh: $*" >&2
	exit 1
}

[ -n "$endpoint" ] || die "FLARE_STATE_ENDPOINT is not set"
[ -n "$creds" ] && [ -f "$creds" ] || die "FLARE_STATE_CREDENTIALS is not a file"
case "$keep" in
'' | *[!0-9]*) die "FLARE_STATE_KEEP must be a number" ;;
esac
# The label becomes part of an object name.
case "$label" in
'' | *[!A-Za-z0-9._-]*) die "FLARE_STATE_LABEL may hold only letters, digits, . _ and -" ;;
esac

# The keys are read into the environment of the aws calls and never printed.
AWS_ACCESS_KEY_ID=$(sed -n 's/^access_key_id=//p' "$creds")
AWS_SECRET_ACCESS_KEY=$(sed -n 's/^secret_access_key=//p' "$creds")
[ -n "$AWS_ACCESS_KEY_ID" ] && [ -n "$AWS_SECRET_ACCESS_KEY" ] || die "the credentials file lacks a key"
# R2 does not take the checksum headers that newer AWS CLI versions send by
# default, and its region is always auto.
AWS_REQUEST_CHECKSUM_CALCULATION=when_required
AWS_RESPONSE_CHECKSUM_VALIDATION=when_required
AWS_DEFAULT_REGION=auto
export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_REQUEST_CHECKSUM_CALCULATION AWS_RESPONSE_CHECKSUM_VALIDATION AWS_DEFAULT_REGION

s3() {
	aws s3 "$@" --endpoint-url "$endpoint"
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# pointer_exists says 0 when the bucket has "current", 3 when it has not and 1
# when the bucket cannot be read. "ls" of a prefix with no match exits 1 with
# no output at all; any output on stderr means a real error.
pointer_exists() {
	if s3 ls "s3://$bucket/current" >"$tmp/ls.out" 2>"$tmp/ls.err"; then
		grep -q '[ ]current$' "$tmp/ls.out" && return 0
		return 3
	fi
	[ -s "$tmp/ls.err" ] || [ -s "$tmp/ls.out" ] && return 1
	return 3
}

# read_pointer sets pointer_key and pointer_sha from the object "current".
# It reads into its own file: "put" has the new pointer in $tmp/current when
# it calls this, and an overwrite there uploaded the old pointer again, so
# "current" never moved (run 42914312276).
read_pointer() {
	s3 cp "s3://$bucket/current" - >"$tmp/pointer.read" 2>/dev/null || die "cannot read the pointer"
	pointer_key=$(sed -n 's/^key=//p' "$tmp/pointer.read")
	pointer_sha=$(sed -n 's/^sha256=//p' "$tmp/pointer.read")
	case "$pointer_key" in
	states/*.tar.zst) ;;
	*) die "the pointer names no archive" ;;
	esac
	[ -n "$pointer_sha" ] || die "the pointer holds no SHA-256"
}

cmd_get() {
	dir="$1"
	if [ -d "$dir" ] && [ -n "$(ls -A "$dir")" ]; then
		die "$dir is not empty"
	fi
	rc=0
	pointer_exists || rc=$?
	if [ "$rc" -eq 3 ]; then
		echo "state.sh: the bucket has no state yet" >&2
		exit 3
	fi
	[ "$rc" -eq 0 ] || die "cannot read the bucket"
	read_pointer
	s3 cp "s3://$bucket/$pointer_key" "$tmp/state.tar.zst" >/dev/null || die "cannot download $pointer_key"
	[ "$(sha256_of "$tmp/state.tar.zst")" = "$pointer_sha" ] || die "the archive does not match its SHA-256"
	mkdir -p "$dir"
	# Without pipefail, a failed tar would show only through this marker.
	{ zstd -dc "$tmp/state.tar.zst" || : >"$tmp/failed"; } | tar -xf - -C "$dir" || : >"$tmp/failed"
	[ ! -e "$tmp/failed" ] || die "cannot extract the archive"
	echo "state.sh: restored $pointer_key into $dir"
}

cmd_put() {
	dir="$1"
	[ -d "$dir" ] || die "$dir is not a folder"
	names=""
	for n in pipeline.db pipeline.db-wal pipeline.db-shm feed cache; do
		[ -e "$dir/$n" ] && names="$names $n"
	done
	[ -n "$names" ] || die "$dir holds no state"
	# A state with no database or no feed folder would become "current" and
	# the next run would start from nothing (or, with a feed and no database,
	# from a database that does not match it).
	[ -f "$dir/pipeline.db" ] || die "$dir has no pipeline.db; not saving it"
	[ -d "$dir/feed" ] || die "$dir has no feed folder; not saving it"
	key="states/$(date -u +%Y%m%dT%H%M%SZ)-$label.tar.zst"
	# macOS tar adds "._*" members for extended attributes (the files of the
	# Mac carry com.apple.provenance) and pax headers for them; GNU tar on the
	# runner would extract those as real files. COPYFILE_DISABLE stops the
	# first, --no-xattrs the second (GNU tar knows it from 1.27).
	# $names is a list of fixed words without spaces.
	# shellcheck disable=SC2086
	{ COPYFILE_DISABLE=1 tar --no-xattrs -cf - -C "$dir" $names || : >"$tmp/failed"; } | zstd -q -T0 >"$tmp/state.tar.zst" || : >"$tmp/failed"
	[ ! -e "$tmp/failed" ] || die "cannot make the archive"
	sha=$(sha256_of "$tmp/state.tar.zst")
	[ -n "$sha" ] || die "cannot compute the SHA-256"
	# One second and one label give one name. An upload under a name that is
	# taken would overwrite an archive that "current" may still name, before
	# the pointer moves.
	rc=0
	pointer_exists || rc=$?
	if [ "$rc" -eq 0 ]; then
		read_pointer
		[ "$pointer_key" != "$key" ] || die "$key is the current state; retry in a second"
	elif [ "$rc" -ne 3 ]; then
		die "cannot read the bucket"
	fi
	if s3 ls "s3://$bucket/$key" >"$tmp/ls.out" 2>"$tmp/ls.err"; then
		die "$key already exists; retry in a second"
	fi
	[ ! -s "$tmp/ls.err" ] || die "cannot read the bucket"
	s3 cp "$tmp/state.tar.zst" "s3://$bucket/$key" >/dev/null || die "cannot upload $key"
	# The pointer is written just before its upload, so that no read between
	# them can replace it.
	printf 'key=%s\nsha256=%s\n' "$key" "$sha" >"$tmp/current"
	s3 cp "$tmp/current" "s3://$bucket/current" >/dev/null || die "cannot upload the pointer"
	echo "state.sh: saved $key"
}

cmd_prune() {
	s3 ls "s3://$bucket/states/" >"$tmp/ls.out" 2>"$tmp/ls.err" || {
		[ ! -s "$tmp/ls.err" ] || die "cannot list the archives"
		: >"$tmp/ls.out"
	}
	# The last field of each line is the name; names sort by time.
	awk '{print "states/" $NF}' "$tmp/ls.out" | grep '\.tar\.zst$' | sort >"$tmp/all" || :
	current=""
	rc=0
	pointer_exists || rc=$?
	if [ "$rc" -eq 0 ]; then
		read_pointer
		current="$pointer_key"
	elif [ "$rc" -ne 3 ]; then
		die "cannot read the bucket"
	fi
	# The pointer's archive is never deleted, however old it is.
	if [ "$keep" -eq 0 ]; then : >"$tmp/newest"; else tail -n "$keep" "$tmp/all" >"$tmp/newest"; fi
	while IFS= read -r k; do
		[ "$k" = "$current" ] && continue
		grep -qxF "$k" "$tmp/newest" && continue
		s3 rm "s3://$bucket/$k" >/dev/null || die "cannot delete $k"
		echo "state.sh: deleted $k"
	done <"$tmp/all"
}

case "${1:-}" in
get | put)
	[ $# -eq 2 ] || die "usage: state.sh $1 <dir>"
	"cmd_$1" "$2"
	;;
prune)
	[ $# -eq 1 ] || die "usage: state.sh prune"
	cmd_prune
	;;
*)
	die "usage: state.sh get <dir> | put <dir> | prune"
	;;
esac
