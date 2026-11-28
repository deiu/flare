#!/bin/sh
# Takes the reference pictures of the prototype with headless Chrome, so that
# a builder can compare a render of the app with the approved design.
#   shot.sh                  the main states of the list below, into shots/
#   shot.sh <state> <out>    one picture; <state> is a name that app.js lists
set -eu
D=$(cd "$(dirname "$0")" && pwd)
CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

if [ ! -x "$CHROME" ]; then echo "shot.sh: Google Chrome is not at $CHROME" >&2; exit 1; fi
# A file URL cannot hold a space, so a folder name with one would give no picture.
case "$D" in *" "*) echo "shot.sh: the path of this folder has a space: $D" >&2; exit 1;; esac

one() {
  # "bare" shows only the desk with the panel, 920 by 668 points, at scale 2.
  # Chrome writes log lines and can end with an error code after a good
  # picture, so the check is the picture file and not the exit code.
  rm -f "$2"
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars \
    --force-device-scale-factor=2 --window-size=920,668 --virtual-time-budget=1500 \
    --screenshot="$2" "file://$D/index.html#bare-$1" >/dev/null 2>&1 || true
  if [ ! -s "$2" ]; then echo "shot.sh: no picture for $1" >&2; exit 1; fi
}

if [ $# -eq 2 ]; then one "$1" "$2"; exit 0; fi

mkdir -p "$D/shots"
for s in dark light dark-browser dark-tool dark-repo light-repo dark-mono dark-docker \
  dark-fixed dark-menu dark-toast dark-search dark-ignored dark-clear dark-first \
  dark-problem-status dark-status; do
  one "$s" "$D/shots/$s.png"
done
