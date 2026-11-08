"""Makes the app icon and the menu bar glyphs from the icon design image.

Run it from the repo root with Pillow and NumPy, which the repo does not need
anywhere else:

    uv run -q --with pillow --with numpy python -I scripts/extract-icons.py \
        docs/design/ui/renders/icon-design.png

It writes app/Resources/AppIcon-1024.png (the master of the app icon, which
scripts/make-app-icon.sh turns into AppIcon.icns) and
app/Sources/FlareKit/Views/MenuGlyphData.swift (the two glyph masks of the
menu bar icon, as PNG data in base64). The app icon is a render with glow
and smoke, so it is cut out of the design image and not drawn again in code
(ruling R422). The menu bar glyph is drawn here from points traced on the
design, because the glyph cut out of the render was a blur at 18 points: a
faint smoke and a star with a gray glow, which the owner found hard to read
in the menu bar (owner, 2026-11-08, ruling R425). Every number below was
measured on the 1536 x 1024 design image of 2026-11-08; a new design image
needs new numbers.
"""

import base64
import io
import math
import pathlib
import sys

import numpy as np
from PIL import Image, ImageDraw, ImageFilter

ROOT = pathlib.Path(__file__).resolve().parent.parent

# The tile of the app icon in the design image: x 125 to 750 and y 174 to
# 814. The bottom row 815 is half the black background, so it stays out.
TILE = (125, 174, 751, 815)
# The corner of the tile is close to a circle of 155 design pixels (the
# diagonal meets it 47 pixels in). A mask of 160 and 1.5 pixels inside the
# edge cuts just inside the design's own corner, so no black background of
# the design shows as a dark rim around the tile.
CORNER = 160
INSET = 1.5

# The menu bar glyph is drawn in a box of 176 design pixels around the idle
# spark of the design, which is 18 points in the menu bar. It is the owner's
# choice of 2026-11-08 (option 2, ruling R425): a sharp 4-point spark with no
# glow, and a solid trail on the design's curve that gets wider and fades
# toward its tail. The attention glyph of the design is the idle one with an
# orange dot; the app draws that dot, so only two masks are made.
BOX = 176
GLYPH_PIXELS = 36  # 18 points at scale 2.
# The glyph is drawn at 8 times the mask size and scaled down with Lanczos,
# which gives its edges their antialiasing.
SUPERSAMPLE = 8
SCALE = GLYPH_PIXELS * SUPERSAMPLE / BOX  # box pixels to canvas pixels
# The center line of the trail, traced on the design image in box pixels,
# from the spark down to the tail.
TRAIL = [(122, 44), (100, 55), (83, 65), (67, 77), (53, 89), (43, 101), (36, 113), (33, 126), (34, 140), (38, 152)]
# The trail is 4 box pixels wide at the spark and 20 at the tail.
TRAIL_WIDTH = (4, 20)
# The 8 points of the star alternate between the outer and the inner radius.
STAR_CENTER = (124, 42)
STAR_RADII = (36, 8)
# The dim glyph of the design is the idle one at half the alpha, so macOS
# draws it dim in a light and a dark menu bar (ruling R424).
DIM_ALPHA = 0.5


def app_icon(src: Image.Image) -> Image.Image:
    """Puts the tile on Apple's macOS grid: an 824 pixel square at 100
    pixels in a 1024 canvas, with the template's soft shadow (10 pixels
    down, blur 20, black at 30 percent), as ruling R295 did for the old
    icon. The design's tile is 626 x 641, so it is squeezed 2 percent to a
    square."""
    side = 824
    tile = src.crop(TILE).resize((side, side), Image.LANCZOS)
    # The mask is drawn at 4 times the size and scaled down, which gives the
    # edge its antialiasing.
    ss = 4
    big = Image.new("L", (side * ss, side * ss), 0)
    inset = int(INSET * ss)
    ImageDraw.Draw(big).rounded_rectangle(
        (inset, inset, side * ss - 1 - inset, side * ss - 1 - inset),
        radius=int(CORNER / (TILE[2] - TILE[0]) * side * ss),
        fill=255,
    )
    mask = big.resize((side, side), Image.LANCZOS)
    tile.putalpha(mask)

    canvas = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    shadow_mask = Image.new("L", (1024, 1024), 0)
    shadow_mask.paste(mask, (100, 110))
    shadow_mask = shadow_mask.filter(ImageFilter.GaussianBlur(10)).point(lambda v: int(v * 0.3))
    shadow = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    shadow.putalpha(shadow_mask)
    canvas = Image.alpha_composite(canvas, shadow)
    layer = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    layer.paste(tile, (100, 100))
    return Image.alpha_composite(canvas, layer)


def catmull_rom(points: list, steps: int = 24) -> np.ndarray:
    """Gives a smooth curve through the traced points: a Catmull-Rom spline
    with `steps` points per segment. The end points are repeated, so the
    curve starts and ends on the first and the last traced point."""
    padded = [points[0]] + points + [points[-1]]
    out = []
    for i in range(1, len(padded) - 2):
        p0, p1, p2, p3 = map(np.array, padded[i - 1 : i + 3])
        for t in np.linspace(0, 1, steps, endpoint=False):
            out.append(
                0.5
                * (
                    2 * p1
                    + (-p0 + p2) * t
                    + (2 * p0 - 5 * p1 + 4 * p2 - p3) * t * t
                    + (-p0 + 3 * p1 - 3 * p2 + p3) * t**3
                )
            )
    out.append(np.array(padded[-2]))
    return np.array(out)


def draw_trail(draw: ImageDraw.ImageDraw) -> None:
    """Fills the trail as one polygon around its center curve. The width
    grows from the spark to the tail as t ** 0.8, where t is the index of
    the point on the sampled curve divided by the last index (0 at the
    spark, 1 at the tail), not the arc length. The exponent 0.8 and this
    index ramp are those of the prototype that the owner approved (ruling
    R425); an exponent below 1 makes the width grow fastest near the
    spark."""
    curve = catmull_rom(TRAIL)
    n = len(curve)
    left, right = [], []
    for i, point in enumerate(curve):
        tangent = curve[min(i + 1, n - 1)] - curve[max(i - 1, 0)]
        tangent = tangent / (np.linalg.norm(tangent) + 1e-9)
        normal = np.array([-tangent[1], tangent[0]])
        t = i / (n - 1)
        half = (TRAIL_WIDTH[0] + (TRAIL_WIDTH[1] - TRAIL_WIDTH[0]) * t**0.8) / 2
        left.append(tuple((point + normal * half) * SCALE))
        right.append(tuple((point - normal * half) * SCALE))
    draw.polygon(left + right[::-1], fill=255)


def draw_star(draw: ImageDraw.ImageDraw) -> None:
    """Fills the 4-point spark: 8 points, the first one straight up."""
    cx, cy = STAR_CENTER
    points = []
    for k in range(8):
        angle = -math.pi / 2 + k * math.pi / 4
        radius = STAR_RADII[k % 2]
        points.append(((cx + radius * math.cos(angle)) * SCALE, (cy + radius * math.sin(angle)) * SCALE))
    draw.polygon(points, fill=255)


def menu_glyph() -> Image.Image:
    """Draws the idle glyph as an alpha mask. The trail fades toward its
    tail: its alpha is multiplied by a ramp of the height, 1 above y 85 and
    down to 0.45 near the tail, as the smoke of the design fades. The star
    is drawn after the ramp, so it stays at full alpha."""
    side = GLYPH_PIXELS * SUPERSAMPLE
    canvas = Image.new("L", (side, side), 0)
    draw_trail(ImageDraw.Draw(canvas))
    alpha = np.asarray(canvas).astype(float)
    y = np.arange(side)[:, None] / SCALE  # in box pixels
    ramp = np.clip(1 - (y - 85) / 70 * 0.55, 0.45, 1)
    canvas = Image.fromarray((alpha * ramp).astype(np.uint8), "L")
    draw_star(ImageDraw.Draw(canvas))
    return canvas.resize((GLYPH_PIXELS, GLYPH_PIXELS), Image.LANCZOS)


def png_base64(image: Image.Image) -> str:
    buf = io.BytesIO()
    image.save(buf, format="PNG", optimize=True)
    return base64.b64encode(buf.getvalue()).decode("ascii")


def swift_file(masks: dict) -> str:
    lines = [
        "// Generated by scripts/extract-icons.py from the icon design image",
        "// (docs/design/ui/renders/icon-design.png). Do not edit; run the script again.",
        "",
        "import Foundation",
        "",
        "/// MenuGlyphData holds the two glyph masks of the menu bar icon, which the",
        "/// script draws from points traced on the design (ruling R425): grayscale",
        f"/// PNG files of {GLYPH_PIXELS} x {GLYPH_PIXELS} pixels, drawn at 18 x 18 points, where the gray",
        "/// level is the alpha. They are data in the code, not package resources,",
        "/// because scripts/build-app.sh copies no resource bundle into the app.",
        "enum MenuGlyphData {",
    ]
    for name, mask in masks.items():
        lines.append(f'    static let {name} = "{png_base64(mask)}"')
    lines.append("}")
    return "\n".join(lines) + "\n"


def main() -> None:
    if len(sys.argv) != 2:
        sys.exit("usage: extract-icons.py <icon design image>")
    src = Image.open(sys.argv[1]).convert("RGB")
    if src.size != (1536, 1024):
        sys.exit(f"the design image is {src.size}, not (1536, 1024): measure the numbers again")
    app_icon(src).save(ROOT / "app/Resources/AppIcon-1024.png", optimize=True)
    idle = menu_glyph()
    masks = {"idle": idle, "dim": idle.point(lambda v: round(v * DIM_ALPHA))}
    (ROOT / "app/Sources/FlareKit/Views/MenuGlyphData.swift").write_text(swift_file(masks))
    print("icon: app/Resources/AppIcon-1024.png")
    print("glyphs: app/Sources/FlareKit/Views/MenuGlyphData.swift")


if __name__ == "__main__":
    main()
