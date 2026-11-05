#!/bin/sh
# Renders one design board to a PNG with headless Chrome, at the size in its
# `$preview` prop. The boards are written for the claude.ai design canvas,
# whose runtime (`support.js`) is not in the repo, so this script turns a board
# into plain HTML first: it fills in the accent hole and removes the canvas
# wrappers. Run it from any folder:
#   docs/design/ui/render.sh docs/design/ui/boards/OptionD.dc.html /tmp/d.png
set -eu
in="$1"; out="$2"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
tmp="$dir/board.html"
size="$(python3 -I - "$in" "$tmp" <<'PY'
import re, sys
s = open(sys.argv[1]).read()
m = re.search(r'"\$preview":\{"width":(\d+),"height":(\d+)\}', s)
w, h = (m.group(1), m.group(2)) if m else ("1440", "960")
s = s.replace("{{accent}}", "#c4b5fd")
s = s.replace('<script src="./support.js"></script>', "")
s = re.sub(r'<script type="text/x-dc".*?</script>', "", s, flags=re.S)
for tag in ("<x-dc>", "</x-dc>", "<helmet>", "</helmet>"):
    s = s.replace(tag, "")
open(sys.argv[2], "w").write(s)
print(f"{w},{h}")
PY
)"
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu \
  --hide-scrollbars --force-device-scale-factor=1 --window-size="$size" \
  --virtual-time-budget=4000 --screenshot="$(cd "$(dirname "$out")" && pwd)/$(basename "$out")" \
  "file://$tmp" >/dev/null 2>&1
echo "$out"
