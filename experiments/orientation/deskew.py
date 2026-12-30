"""Estimate a fine counterclockwise correction from horizontal text rows."""
import math

import numpy as np
from PIL import Image, ImageFilter


def row_angle(mask):
    y, x = np.nonzero(mask)
    if len(x) < 400 or np.ptp(x) < 100:
        return None
    # Bound the projection cost independently of the original camera resolution.
    sample = np.linspace(0, len(x) - 1, min(len(x), 16000), dtype=int)
    x, y = x[sample], y[sample]

    def score(angle):
        # Aligned text concentrates ink into fewer rows.
        rows = np.rint(y - x * math.tan(math.radians(angle))).astype(int)
        counts = np.bincount(rows - rows.min())
        return counts @ counts

    coarse = range(-16, 17)
    scores = [score(a) for a in coarse]
    best = coarse[int(np.argmax(scores))]
    if abs(best) == 16 or max(scores) < 1.15 * np.median(scores):
        return None
    return max((best + step / 10 for step in range(-9, 10)), key=score)


def correction(image):
    small = image.convert("L")
    small.thumbnail((900, 1800))
    background = small.filter(ImageFilter.BoxBlur(6))
    ink = np.asarray(small, dtype=np.int16) + 35 < np.asarray(background)
    top, bottom = map(row_angle, np.array_split(ink, 2))
    if top is None or bottom is None or abs(top - bottom) > 0.6:
        return 0
    angle = round((top + bottom) / 2, 1)
    if not 0.4 <= abs(angle) <= 15:
        return 0
    # Reject oversized expanded canvases before allocating or running UVDoc.
    sine, cosine = math.sin(math.radians(abs(angle))), math.cos(math.radians(angle))
    w, h = image.size
    width = math.ceil(w * cosine + h * sine) + 2
    height = math.ceil(h * cosine + w * sine) + 2
    if width * height > 12_500_000 or max(width, height) > 16000:
        return 0
    return angle
