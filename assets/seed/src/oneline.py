"""The one-line mark: the flag's spiral unwinds into the planet's orbit as a single stroke.

Shares the flag frame and the spiral and ring measurements with mark.py, so the line
carries the same spiral Kai built in SEED.
"""
import functools
import math

import mark as m

STROKE = 20.0
GAP = 22.0   # clearance where the orbit passes behind the planet
# A rounder orbit than the flag's, so its near arc clears the spiral's lower loop.
RING = dict(m.RING, ry=100.0)


def spiral_line(a0=175.0, a1=700.0, steps=600):
    cx, cy = m.SPIRAL_C
    pts = []
    for i in range(steps + 1):
        a = a0 + (a1 - a0) * i / steps
        r = m._interp(m.SPIRAL_KEYS, a)
        t = math.radians(a)
        pts.append((cx + r * math.cos(t), cy + r * math.sin(t)))
    return pts


def ellipse_pt(t, rx=None, ry=None):
    R = RING
    rx = R["rx"] if rx is None else rx
    ry = R["ry"] if ry is None else ry
    a = math.radians(R["rot"])
    x, y = rx * math.cos(t), ry * math.sin(t)
    return (R["cx"] + x * math.cos(a) - y * math.sin(a), R["cy"] + x * math.sin(a) + y * math.cos(a)), y


def _unit(dx, dy):
    n = math.hypot(dx, dy) or 1.0
    return dx / n, dy / n


def _cubic(p0, p1, p2, p3, n=80):
    out = []
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        out.append((u**3 * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t**3 * p3[0],
                    u**3 * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t**3 * p3[1]))
    return out


def _bend(pts):
    worst = 0.0
    for a, b, c in zip(pts, pts[1:], pts[2:]):
        v1 = _unit(b[0] - a[0], b[1] - a[1])
        v2 = _unit(c[0] - b[0], c[1] - b[1])
        seg = math.hypot(c[0] - b[0], c[1] - b[1]) or 1e-6
        ang = math.acos(max(-1.0, min(1.0, v1[0] * v2[0] + v1[1] * v2[1])))
        worst = max(worst, ang / seg)
    return worst


@functools.lru_cache(maxsize=None)
def best_join(spiral_end_angles=range(630, 688, 2)):
    """Search for the smoothest tangent-continuous hand-off from the spiral into the orbit.

    The spiral leaves over the top of the planet and joins the far band of the ring's right
    lobe, turning the same way the spiral turns, the hand-off Kai picked in the quick takes.
    """
    best = None
    pc = m.PLANET_C
    for a_end in spiral_end_angles:
        sp = spiral_line(a1=a_end)
        p0 = sp[-1]
        t0 = _unit(sp[-1][0] - sp[-3][0], sp[-1][1] - sp[-3][1])
        for k in range(180):
            t = -math.pi / 2 + (math.pi / 2) * k / 180
            for d in (1,):
                q, _ = ellipse_pt(t)
                q2, _ = ellipse_pt(t + d * 0.01)
                tq = _unit(q2[0] - q[0], q2[1] - q[1])
                dist = math.hypot(q[0] - p0[0], q[1] - p0[1])
                if dist < 40:
                    continue
                for kk in (0.3, 0.4, 0.5):
                    L = dist * kk
                    c = _cubic(p0, (p0[0] + t0[0] * L, p0[1] + t0[1] * L), (q[0] - tq[0] * L, q[1] - tq[1] * L), q)
                    if min(math.hypot(x - pc[0], y - pc[1]) for x, y in c) < 118:
                        continue
                    score = _bend(c) * 100 + dist * 0.02
                    if best is None or score < best[0]:
                        best = (score, a_end, t, d, kk)
    return best


def line_paths(join=None, sweep=0.86, steps=480):
    """Polyline segments for the whole stroke: spiral, hand-off, then the orbit, gapped behind the planet."""
    _, a_end, t, d, kk = join or best_join()
    sp = spiral_line(a1=a_end)
    p0 = sp[-1]
    t0 = _unit(sp[-1][0] - sp[-3][0], sp[-1][1] - sp[-3][1])
    q, _ = ellipse_pt(t)
    q2, _ = ellipse_pt(t + d * 0.01)
    tq = _unit(q2[0] - q[0], q2[1] - q[1])
    L = math.hypot(q[0] - p0[0], q[1] - p0[1]) * kk
    first = sp + _cubic(p0, (p0[0] + t0[0] * L, p0[1] + t0[1] * L), (q[0] - tq[0] * L, q[1] - tq[1] * L), q)[1:]
    segs, cur = [], first
    pc = m.PLANET_C
    for i in range(1, steps + 1):
        (x, y), ly = ellipse_pt(t + d * 2 * math.pi * sweep * i / steps)
        behind = i > steps * 0.3 and ly < 0 and math.hypot(x - pc[0], y - pc[1]) < 131 + STROKE / 2 + GAP
        if behind:
            if len(cur) > 1:
                segs.append(cur)
            cur = []
        else:
            cur.append((x, y))
    if len(cur) > 1:
        segs.append(cur)
    return segs


def moon_pos(t_frac=0.0):
    """A point on the orbit, t_frac of the way round from the front-left."""
    (x, y), _ = ellipse_pt(math.pi * 0.78 + 2 * math.pi * t_frac)
    return x, y


def d_of(seg):
    return "M" + " L".join(f"{m.f(x)} {m.f(y)}" for x, y in seg)


def front_runs(join=None, sweep=0.8, steps=480, reach=None):
    """Stretches of the orbit's near half that cross the planet, drawn again on a keyline for the weave."""
    _, a_end, t, d, kk = join or best_join()
    reach = reach or 131 + STROKE
    runs, cur = [], []
    pc = m.PLANET_C
    for i in range(steps + 1):
        (x, y), ly = ellipse_pt(t + d * 2 * math.pi * sweep * i / steps)
        if ly > 0 and math.hypot(x - pc[0], y - pc[1]) < reach:
            cur.append((x, y))
        elif cur:
            runs.append(cur)
            cur = []
    if cur:
        runs.append(cur)
    return [r for r in runs if len(r) > 1]


def body(join=None, sweep=0.8, w=STROKE, color=m.TEAL, keyline=m.P1, weave=False, moon=m.VIOLET,
         moon_frac=0.0, moon_r=None, moon_ring=m.P3):
    """SVG elements for the one-line mark in the flag frame."""
    join = join or best_join()
    attrs = f'fill="none" stroke-width="{m.f(w)}" stroke-linecap="round" stroke-linejoin="round"'
    out = "".join(f'<path d="{d_of(s)}" {attrs} stroke="{color}"/>' for s in line_paths(join, sweep))
    if weave:
        for r in front_runs(join, sweep):
            out += (f'<path d="{d_of(r)}" fill="none" stroke-width="{m.f(w + 16)}" stroke-linecap="butt" stroke="{keyline}"/>'
                    f'<path d="{d_of(r)}" {attrs} stroke="{color}"/>')
    if moon:
        x, y = moon_pos(moon_frac)
        mr = moon_r or w * 1.1
        out += f'<circle cx="{m.f(x)}" cy="{m.f(y)}" r="{m.f(mr)}" fill="{moon}" stroke="{moon_ring}" stroke-width="{m.f(w/2)}"/>'
    return out
