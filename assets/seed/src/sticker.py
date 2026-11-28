"""The SEED shimmer sticker, 320x320: the orbit cut with a band of light running the one line.

It moves like :seed_orbit:, the pack's other animation, so the two read as a set. Kai picked
it over a still mark with only the light moving (COI-3861).
"""
import math

import anim
import hype
import mark as m

BOLD = 28.0
BOX = (m.PLANET_C[0] - 330.0, m.PLANET_C[1] - 330.0, 660.0, 660.0)


# (width x ring, opacity, share of the ring, colour), widest first. Kai asked for louder.
LEVELS = {
    "loud": ((1.5, 0.3, 0.3, m.GREEN), (1.0, 0.55, 0.22, "#FFFFFF"), (0.55, 1.0, 0.13, "#FFFFFF")),
    "louder": ((1.9, 0.4, 0.32, m.GREEN), (1.25, 0.7, 0.24, "#FFFFFF"), (0.7, 1.0, 0.15, "#FFFFFF")),
}


def frame(p, w=BOLD, box=BOX, laps=1, level="loud"):
    """The orbit cut with a band of light running the emblem's ring, a star riding its head."""
    x0, y0, W, H = box
    parts = [f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>',
             hype.rings(p, (0.0, 0.5)), hype.twinkles(p, box)]
    phase = laps * p
    body = anim.emblem_svg(phase, LEVELS[level])
    hx, hy = anim.ring_point(phase + LEVELS[level][-1][2])
    r = w * (2.4 if level == "louder" else 1.8) * (1 + 0.25 * math.sin(2 * math.pi * 6 * p))
    bob = -8 * math.sin(4 * math.pi * p)
    parts.append(hype.group(body + hype.star(hx, hy, r, 360 * p, "#FFFFFF", 1.0), dy=bob))
    return anim.wrap(parts, box, "circle")


def frames(seconds=3.2, fps=20, level="loud"):
    n = int(seconds * fps)
    return [frame(i / n, level=level) for i in range(n)]
