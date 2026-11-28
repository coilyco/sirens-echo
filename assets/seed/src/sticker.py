"""The SEED shimmer sticker, 320x320: the orbit cut with a band of light running the one line.

It moves like :seed_orbit:, the pack's other animation, so the two read as a set. Kai picked
it over a still mark with only the light moving (COI-3861).
"""
import math

import anim
import hype
import mark as m

BOLD = 28.0
BOX = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)


# (width x line, opacity, share of tail, colour), widest first. Kai asked for louder.
LEVELS = {
    "loud": ((1.5, 0.3, 1.0, m.TEAL), (1.0, 0.55, 0.75, "#FFFFFF"), (0.55, 1.0, 0.45, "#FFFFFF")),
    "louder": ((1.9, 0.4, 1.0, m.TEAL), (1.25, 0.7, 0.8, "#FFFFFF"), (0.7, 1.0, 0.5, "#FFFFFF")),
}


def head_point(segs, at):
    """The point at arc length `at` along the line."""
    acc = 0.0
    for s in segs:
        L = anim._length(s)
        if at <= acc + L:
            part = anim._sub(s, 0, at - acc)
            return part[-1] if part else s[0]
        acc += L
    return segs[-1][-1]


def band(p, w, segs, total, level="loud", length=0.3):
    """The light running the line, a teal glow under white passes, with a star riding its head."""
    head = total * p
    out = []
    for width, op, frac, colour in LEVELS[level]:
        tail = total * length * frac
        acc = 0.0
        for s in segs:
            L = anim._length(s)
            for a, b in ((head - tail, head), (head - tail + total, head + total)):
                seg = anim._sub(s, a - acc, b - acc)
                if len(seg) > 1:
                    out.append(f'<path d="{anim.o.d_of(seg)}" fill="none" stroke-width="{m.f(w * width)}" '
                               f'stroke-linecap="round" stroke-linejoin="round" stroke="{colour}" stroke-opacity="{op}"/>')
            acc += L
    x, y = head_point(segs, head % total)
    r = w * (2.4 if level == "louder" else 1.8) * (1 + 0.25 * math.sin(2 * math.pi * 6 * p))
    out.append(hype.star(x, y, r, 360 * p, "#FFFFFF", 1.0))
    return "".join(out)


def frame(p, w=BOLD, box=BOX, laps=2, level="loud"):
    x0, y0, W, H = box
    parts = [f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>',
             hype.rings(p, (0.0, 0.5)), hype.twinkles(p, box)]
    mp = laps * p
    back, body, front, total, segs = anim.mark_elems(w, moon_phase=mp, uid="main")
    tr_back, tr_front = hype.moon_trail(w, mp, 2.2, "mt")
    bob = -8 * math.sin(4 * math.pi * p)
    parts.append(hype.group(tr_back + back + body + band(p, w, segs, total, level) + tr_front + front, dy=bob))
    return anim.wrap(parts, box, "circle")


def frames(seconds=3.2, fps=20, level="loud"):
    n = int(seconds * fps)
    return [frame(i / n, level=level) for i in range(n)]
