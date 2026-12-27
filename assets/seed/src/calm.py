"""The calm cut: the emblem full screen at 16:9, slow enough to run all day as a wallpaper
(COI-4089).

One light walks round the ring per loop, the field breathes, the emblem drifts a few
pixels, and faint stars fade in and out. Every motion is a whole number of cycles per
loop, so the last frame meets the first.
"""
import math

import anim
import hype
import mark as m

PC = m.PLANET_C
H = 1000.0
W = H * 16 / 9
BOX = (PC[0] - W / 2, PC[1] - H / 2, W, H)
# (x, y as a fraction of the frame, phase offset, cycles per loop)
STARS = ((0.08, 0.16, 0.0, 1), (0.22, 0.86, 0.45, 1), (0.37, 0.07, 0.7, 1), (0.64, 0.93, 0.2, 1),
         (0.79, 0.11, 0.55, 1), (0.93, 0.74, 0.85, 1), (0.14, 0.52, 0.3, 2), (0.88, 0.42, 0.1, 2))


def stars(p, box=BOX):
    x0, y0, w, h = box
    out = []
    for fx, fy, off, n in STARS:
        s = max(0.0, math.sin(2 * math.pi * (n * p + off))) ** 2
        if s > 0.01:
            out.append(hype.star(x0 + fx * w, y0 + fy * h, 11, 45, "#FFFFFF", 0.5 * s))
    return "".join(out)


def calm_frame(p, box=BOX, breath=0.025, drift=5.0):
    x0, y0, w, h = box
    k = 1 + breath * math.sin(2 * math.pi * p)
    parts = [f'<rect x="{m.f(x0)}" y="{m.f(y0)}" width="{m.f(w)}" height="{m.f(h)}" fill="{m.P3}"/>',
             f'<circle cx="{m.f(PC[0])}" cy="{m.f(PC[1])}" r="{m.f(m.PLANET_R * 2.5 * k)}" fill="{m.P2}"/>',
             f'<circle cx="{m.f(PC[0])}" cy="{m.f(PC[1])}" r="{m.f(m.PLANET_R * 1.7 * k)}" fill="{m.P1}"/>',
             stars(p, box)]
    body = anim.emblem_svg(p, ((0.6, 0.35, 0.12, "#FFFFFF"),))
    parts.append(hype.group(body, dy=-drift * math.sin(2 * math.pi * p)))
    return anim.wrap(parts, box, None)


def calm_loop(seconds=16, fps=30, box=BOX, breath=0.025, drift=5.0):
    """box is any frame in flag units; the stars sit at fractions of it, so they follow its shape.
    breath is the field's size swing and drift the emblem's rise, in flag units."""
    n = int(seconds * fps)
    return [calm_frame(i / n, box, breath, drift) for i in range(n)]
