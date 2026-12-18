"""Makes the share image for the homepage and GitHub.

Run it from the repo root with Pillow, through uv:

    uv run -q --with pillow python -I scripts/make-share-image.py

Chat apps crop the edges of a preview, so the words and the panel stay
inside a margin of 70 pixels. The Apple touch icon uses the same master.
"""
from math import exp
from shutil import copyfile

from PIL import Image, ImageDraw, ImageFilter, ImageFont

W, H = 1280, 640
SCALE = 2  # Draw at twice the size to smooth the letters and the panel rim.
FONT = "/System/Library/Fonts/SFNS.ttf"


def scaled(*values):
    return tuple(round(v * SCALE) for v in values)


def background(x, y):
    # The light behind the panel and the icon picks up the ember of the app.
    panel = exp(-((x - 870)**2 + (y - 56)**2) / 115000)
    icon = exp(-((x - 145)**2 + (y - 135)**2) / 21000)
    violet = exp(-((x - 1110)**2 + (y - 575)**2) / 106000)
    return (round(15 + 76 * panel + 46 * icon + 12 * violet),
            round(17 + 31 * panel + 18 * icon + 10 * violet),
            round(21 + 7 * panel + 5 * icon + 27 * violet))


def text(draw, x, y, words, size, weight, color):
    font = ImageFont.truetype(FONT, size * SCALE)
    font.set_variation_by_name(weight)
    if x + draw.textlength(words, font=font) / SCALE > 725:
        raise ValueError(f"Line too wide for the share image: {words}")
    draw.text(scaled(x, y), words, font=font, anchor="ls", fill=color)


img = Image.new("RGB", (W, H))
img.putdata([background(x, y) for y in range(H) for x in range(W)])
img = img.resize(scaled(W, H), Image.LANCZOS)

# The top of the list column on the right, in a rounded panel. The panel
# ends in the gap under the "node 26" row, so no row or heading is cut.
column = Image.open("site/images/list.png").convert("RGB")
px, py, pw, ph = scaled(754, 77, 448, 486)
column = column.resize((pw, round(column.height * pw / column.width)), Image.LANCZOS)
column = column.crop((0, 0, pw, ph))
mask = Image.new("L", column.size, 0)
radius = 27 * SCALE
ImageDraw.Draw(mask).rounded_rectangle((0, 0, pw - 1, ph - 1), radius, fill=255)
shadow = Image.new("L", img.size)
shadow.paste(172, (px, py + 18 * SCALE, px + pw, py + ph + 18 * SCALE), mask)
img.paste((0, 0, 0), mask=shadow.filter(ImageFilter.GaussianBlur(31 * SCALE)))
img.paste(column, (px, py), mask)
d = ImageDraw.Draw(img)
d.rounded_rectangle((px, py, px + pw - 1, py + ph - 1), radius, outline="#494044", width=3)
# The top edge catches the light from the ember, as on the homepage.
for i in range(30 * SCALE, pw - 30 * SCALE):
    light = exp(-((i / SCALE - 116) / 82)**2)
    color = (round(73 + 180 * light), round(64 + 85 * light), round(68 + 11 * light))
    d.line((px + i, py, px + i, py + 2), fill=color)

master = Image.open("app/Resources/AppIcon-1024.png").convert("RGBA")
icon = master.resize(scaled(126, 126), Image.LANCZOS)
img.paste(icon, scaled(68, 68), icon)
text(d, 200, 155, "Flare", 68, "Bold", "#f6f6fa")
text(d, 80, 286, "Find vulnerabilities.", 62, "Bold", "#f6f6fa")
text(d, 80, 357, "See what to fix first.", 62, "Bold", "#f6f6fa")
text(d, 82, 427, "Your apps, code and Docker images.", 33, "Regular", "#c3c9d4")
text(d, 82, 470, "Checked locally on your Mac.", 33, "Regular", "#c3c9d4")
text(d, 82, 552, "flarescan.dev", 28, "Semibold", "#ffac68")

img.resize((W, H), Image.LANCZOS).save("site/images/share.png", optimize=True)
copyfile("site/images/share.png", "docs/github-social-preview.png")

# The Apple touch icon, 180 pixels. The master has a transparent border and
# rounded corners of its own, and iOS fills transparency with black, so the
# icon is the square artwork flattened onto its own edge color, with no
# transparent pixel; iOS rounds the corners itself. sips cannot flatten onto
# a color, so this is done here and not in scripts/make-app-icon.sh.
x0, y0, x1, y1 = master.getchannel("A").getbbox()
art = master.crop((x0 + 28, y0 + 28, x1 - 28, y1 - 28))  # inside the rim and the rounded corners
w, h = art.size
# The edge color is the average of pixels a little inside the middle of each side.
inset = 6
samples = [art.getpixel(p)[:3] for p in (
    (w // 2, inset), (w // 2, h - 1 - inset), (inset, h // 2), (w - 1 - inset, h // 2))]
edge = tuple(round(sum(c[i] for c in samples) / 4) for i in range(3))
flat = Image.new("RGB", art.size, edge)
flat.paste(art, (0, 0), art)
flat.resize((180, 180), Image.LANCZOS).save("site/images/apple-touch-icon.png", optimize=True)
