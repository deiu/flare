#!/bin/sh
# A stand-in for flare-engine in the runner tests. The tests choose what it
# does through environment variables, because Swift Testing runs tests in
# parallel and the arguments are the ones under test.
#
#   FAKE_ARGS_FILE      write each argument on its own line to this file
#   FAKE_STDERR_BYTES   first write this many bytes to standard error
#   FAKE_OUTPUT         then copy this file to standard output
#   FAKE_STDERR         then write this text to standard error
#   FAKE_HANG           "sleep" or "ignore-term": write the pid to
#                       FAKE_PID_FILE and never exit on its own
#   FAKE_UNTIL_EOF      after the output, read standard input to its end, then exit
#   FAKE_EXIT           the exit code (default 0)

if [ -n "$FAKE_ARGS_FILE" ]; then
    printf '%s\n' "$@" > "$FAKE_ARGS_FILE"
fi
if [ -n "$FAKE_STDERR_BYTES" ]; then
    head -c "$FAKE_STDERR_BYTES" /dev/zero | tr '\0' 'x' >&2
    printf '\n' >&2
fi
if [ -n "$FAKE_OUTPUT" ]; then
    cat "$FAKE_OUTPUT"
fi
if [ -n "$FAKE_STDERR" ]; then
    printf '%s' "$FAKE_STDERR" >&2
fi
if [ -n "$FAKE_UNTIL_EOF" ]; then
    cat > /dev/null
fi
case "$FAKE_HANG" in
sleep | ignore-term)
    # exec keeps the pid that the test checks, and leaves no child that holds
    # the pipes open after the runner stops the process.
    if [ "$FAKE_HANG" = ignore-term ]; then
        # An ignored signal stays ignored across exec, so only SIGKILL stops
        # the sleep.
        trap '' TERM
    fi
    # The test reads the file as soon as it exists, so the PID goes into a
    # temporary file first and the rename makes it show complete.
    printf '%s' "$$" > "$FAKE_PID_FILE.tmp"
    mv "$FAKE_PID_FILE.tmp" "$FAKE_PID_FILE"
    exec sleep 30
    ;;
esac
exit "${FAKE_EXIT:-0}"
