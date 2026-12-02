"""Makes the share image of the homepage, site/images/share.png.

Run it from the repo root with Pillow, through uv:

    uv run -q --with pillow python -I scripts/make-share-image.py

The image is 1200 x 630 pixels, the size that Open Graph and X expect for a
large link preview. It uses the ground color and the text colors of
site/style.css, the master of the app icon and the top of the list column
of the homepage (site/images/list.png). Chat apps crop the edges of a
preview, so the words and the panel stay inside a margin of 70 pixels. It
writes site/images/share.png and site/images/apple-touch-icon.png (ruling
R753).
"""
from PIL import Image, ImageDraw, ImageFont

W, H = 1200, 630
GROUND = (15, 17, 21)       # #0f1115
TEXT = (232, 234, 240)      # #e8eaf0
MUTED = (154, 163, 178)     # #9aa3b2
BORDER = (46, 51, 62)
FONT = "/System/Library/Fonts/SFNS.ttf"


def font(size, weight):
    # SFNS.ttf is a variable font; the weight is one of its named variations.
    f = ImageFont.truetype(FONT, size)
    f.set_variation_by_name(weight)
    return f


def wrap(draw, text, f, width):
    lines, line = [], ""
    for word in text.split():
        trial = (line + " " + word).strip()
        if draw.textlength(trial, font=f) <= width:
            line = trial
        else:
            lines.append(line)
            line = word
    lines.append(line)
    return lines


img = Image.new("RGB", (W, H), GROUND)
d = ImageDraw.Draw(img)

# The top of the list column on the right, in a rounded panel. The panel
# ends in the gap under the "node 26" row, so no row or heading is cut.
column = Image.open("site/images/list.png").convert("RGB")
px, py, pw, ph = 720, 93, 410, 444
column = column.resize((pw, round(column.height * pw / column.width)), Image.LANCZOS)
column = column.crop((0, 0, pw, ph))
mask = Image.new("L", column.size, 0)
ImageDraw.Draw(mask).rounded_rectangle((0, 0, pw - 1, ph - 1), 28, fill=255)
img.paste(column, (px, py), mask)
d.rounded_rectangle((px, py, px + pw - 1, py + ph - 1), 28, outline=BORDER, width=2)

# The icon, the headline and the sub line on the left.
icon = Image.open("app/Resources/AppIcon-1024.png").convert("RGBA").resize((112, 112), Image.LANCZOS)
img.paste(icon, (80, 100), icon)
d = ImageDraw.Draw(img)
# The icon is dark, so a thin ring keeps its edge on the dark ground.
d.rounded_rectangle((80, 100, 191, 211), 26, outline=BORDER, width=2)
head = font(54, "Bold")
y = 262
for line in wrap(d, "Know which security flaws affect your Mac.", head, 600):
    d.text((80, y), line, font=head, fill=TEXT)
    y += 66
sub = font(27, "Regular")
y += 14
for line in wrap(d, "Your apps, your code and your Docker images.", sub, 600):
    d.text((80, y), line, font=sub, fill=MUTED)
    y += 42

# The privacy mark: a pill with a small lock, under the sub line.
pill_font = font(22, "Medium")
pill_text = "Runs on your Mac \u00b7 Your list stays on it"
pill_w = round(d.textlength(pill_text, font=pill_font)) + 84
pill_y = y + 22
d.rounded_rectangle((80, pill_y, 80 + pill_w, pill_y + 52), 26, fill=(26, 30, 38), outline=BORDER, width=2)
lx, ly = 104, pill_y + 14  # the lock: a body and a shackle, 18 pixels wide
ACCENT = (196, 181, 253)   # #c4b5fd
d.rounded_rectangle((lx, ly + 10, lx + 18, ly + 24), 4, outline=ACCENT, width=2)
d.arc((lx + 3, ly, lx + 15, ly + 14), 180, 360, fill=ACCENT, width=2)
d.line((lx + 3, ly + 7, lx + 3, ly + 10), fill=ACCENT, width=2)
d.line((lx + 15, ly + 7, lx + 15, ly + 10), fill=ACCENT, width=2)
d.text((lx + 32, pill_y + 26), pill_text, font=pill_font, fill=TEXT, anchor="lm")

img.save("site/images/share.png", optimize=True)

# The Apple touch icon, 180 pixels. The master has a transparent border and
# rounded corners of its own, and iOS fills transparency with black, so the
# icon is the square artwork flattened onto its own edge color, with no
# transparent pixel; iOS rounds the corners itself. sips cannot flatten onto
# a color, so this is done here and not in scripts/make-app-icon.sh.
master = Image.open("app/Resources/AppIcon-1024.png").convert("RGBA")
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
