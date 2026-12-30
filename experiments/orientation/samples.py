"""Build ordered synthetic inputs from the two seed-42 generator outputs."""
import math
import sys
from pathlib import Path

from PIL import Image, ImageOps

short, long, folder = map(Path, sys.argv[1:])
folder.mkdir(parents=True, exist_ok=False)
image = Image.open(short / "photo01-clean.png").convert("RGB")
for angle in (0, 90, 180, 270):
    image.rotate(-angle, expand=True).save(folder / f"0{angle // 90}-cw{angle}.png")
image.rotate(6, expand=True, fillcolor="white").save(folder / "04-skew.png")
padded = ImageOps.expand(image, 80, "white")
padded.transform(padded.size, Image.Transform.PERSPECTIVE,
                 (1.14, .07, -65, 0, 1.15, -20, 0, .00012),
                 Image.Resampling.BICUBIC, fillcolor="white").save(folder / "05-perspective.png")
curved = padded.copy()
for x in range(padded.width):
    offset = round(32 * math.sin(x * 2 * math.pi / padded.width))
    curved.paste(padded.crop((x, 0, x + 1, padded.height)), (x, offset))
curved.save(folder / "06-curved.png")
strip = Image.open(long / "photo01-clean.png")
strip.save(folder / "07-long.png")
for part, top in enumerate(range(0, strip.height, 1300)):
    bottom = min(top + 1550, strip.height)
    strip.crop((0, top, strip.width, bottom)).save(folder / f"08-part{part}.png")
    if bottom == strip.height:
        break

for number, (photo, angle) in enumerate(((image, 2), (image, -2), (strip, 2),
                                         (image, 92), (image, -12)), 9):
    photo.rotate(angle, Image.Resampling.BICUBIC, expand=True, fillcolor="white").save(
        folder / f"{number:02}-tilt{angle}.png")
