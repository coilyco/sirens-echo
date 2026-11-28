"""Discord stickers for the Sirens SEED pack, 320x320 APNG: the shimmer.

The shimmer is the orbit cut with a band of light running the one line, so it moves like
the pack's other animation. Discord caps stickers at 320x320, 5 seconds and 512 KiB.
"""
import math

import anim
import hype
import mark as m

BOLD = 28.0
BOX = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)


def band(p, w, segs, total, length=0.2):
    """The light running the line: a soft wide pass under a bright core."""
    head = total * p
    out = []
    for width, op, frac in ((0.9, 0.22, 1.0), (0.55, 0.5, 0.7), (0.3, 0.95, 0.4)):
        tail = total * length * frac
        acc = 0.0
        for s in segs:
            L = anim._length(s)
            for a, b in ((head - tail, head), (head - tail + total, head + total)):
                seg = anim._sub(s, a - acc, b - acc)
                if len(seg) > 1:
                    out.append(f'<path d="{anim.o.d_of(seg)}" fill="none" stroke-width="{m.f(w * width)}" '
                               f'stroke-linecap="round" stroke="#FFFFFF" stroke-opacity="{op}"/>')
            acc += L
    return "".join(out)


def shimmer_frame(p, w=BOLD, ground="circle", box=BOX, laps=2, orbit=True):
    """orbit=True is the orbit cut plus the band. orbit=False holds the mark still: moon, band and nothing else."""
    x0, y0, W, H = box
    parts = []
    if ground == "circle":
        parts.append(f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>')
    mp = laps * p if orbit else p
    back, body, front, total, segs = anim.mark_elems(w, moon_phase=mp, uid="main")
    light = band(p, w, segs, total)
    if not orbit:
        parts += [back, body, light, front]
        return anim.wrap(parts, box, ground)
    parts.append(hype.rings(p, (0.0, 0.5)))
    parts.append(hype.twinkles(p, box))
    tr_back, tr_front = hype.moon_trail(w, mp, 2.2, "mt")
    bob = -8 * math.sin(4 * math.pi * p)
    parts.append(hype.group(tr_back + back + body + light + tr_front + front, dy=bob))
    return anim.wrap(parts, box, ground)


def frames(seconds=3.2, fps=25, **kw):
    n = int(seconds * fps)
    return [shimmer_frame(i / n, **kw) for i in range(n)]
