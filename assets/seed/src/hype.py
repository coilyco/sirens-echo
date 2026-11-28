"""The orbit cut, the one animation in the pack, for Discord and gaming crowds.

The planet holds still and bobs while the moon zips round on a motion trail, the rings
thump, and a shockwave and sparkle burst open each loop. Every moving part completes
whole cycles per loop, so the last frame meets the first.
"""
import math

import anim
import mark as m

PC = m.PLANET_C
SQUARE = (PC[0] - 340.0, PC[1] - 340.0, 680.0, 680.0)
SPARK = (m.TEAL, m.VIOLET, "#FFFFFF")


def seg(t, a, b):
    return max(0.0, min(1.0, (t - a) / (b - a)))


def out_cubic(t):
    return 1 - (1 - t) ** 3


def beat(p, at, width=0.035):
    d = abs(p - at)
    d = min(d, 1 - d)
    return math.exp(-(d / width) ** 2)


def star(cx, cy, r, rot, color, op):
    """A four-point sparkle."""
    pts = []
    for k in range(8):
        a = math.radians(rot + k * 45)
        rr = r if k % 2 == 0 else r * 0.3
        pts.append((cx + rr * math.cos(a), cy + rr * math.sin(a)))
    d = "M" + " L".join(f"{m.f(x)} {m.f(y)}" for x, y in pts) + "Z"
    return f'<path d="{d}" fill="{color}" fill-opacity="{m.f(op)}"/>'


def group(inner, angle=0.0, sx=1.0, sy=1.0, dy=0.0, op=1.0):
    cx, cy = PC
    t = (f'translate({m.f(cx)} {m.f(cy + dy)}) rotate({m.f(angle)}) scale({m.f(sx)} {m.f(sy)}) '
         f'translate({m.f(-cx)} {m.f(-cy)})')
    o = f' opacity="{m.f(op)}"' if op < 1 else ""
    return f'<g transform="{t}"{o}>{inner}</g>'


def rings(p, beats):
    cx, cy = PC
    k = 1 + 0.09 * sum(beat(p, b) for b in beats)
    return (f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(m.PLANET_R * 2.5 * k)}" fill="{m.P2}"/>'
            f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(m.PLANET_R * 1.7 * k)}" fill="{m.P1}"/>')


def shockwave(u):
    if u <= 0 or u >= 1:
        return ""
    cx, cy = PC
    r = m.PLANET_R + 230 * out_cubic(u)
    return (f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(r)}" fill="none" stroke="{m.TEAL}" '
            f'stroke-width="{m.f(22 * (1 - u))}" stroke-opacity="{m.f(0.9 * (1 - u))}"/>')


def burst(u, n=10, reach=190, size=34):
    if u <= 0 or u >= 1:
        return ""
    cx, cy = PC
    out = []
    for i in range(n):
        a = math.radians(i * 360 / n + 14 * (i % 3))
        d = m.PLANET_R + 10 + reach * out_cubic(u) * (0.75 + 0.25 * ((i * 7) % 4) / 3)
        r = size * (1 - u) ** 0.6 * (1.0 if i % 2 else 0.7)
        out.append(star(cx + d * math.cos(a), cy + d * math.sin(a) * 0.8, r, 200 * u + i * 20, SPARK[i % 3], 1 - u * 0.4))
    return "".join(out)


def twinkles(p, box):
    x0, y0, W, H = box
    spots = ((0.14, 0.2, 0.0), (0.86, 0.18, 0.35), (0.9, 0.82, 0.6), (0.1, 0.78, 0.8))
    out = []
    for fx, fy, off in spots:
        s = max(0.0, math.sin(2 * math.pi * (2 * p + off)))
        if s > 0.02:
            out.append(star(x0 + fx * W, y0 + fy * H, 16 * s, 45 * s, "#FFFFFF", 0.85 * s))
    return "".join(out)


def moon_trail(w, mp, speed, uid):
    out = []
    if speed < 0.6:
        return ""
    for k in range(4, 0, -1):
        back, _, front, _, _ = anim.mark_elems(w, moon_phase=mp - k * 0.018 * speed, uid=f"{uid}t{k}",
                                               moon_scale=1 - k * 0.15)
        dot = front or back
        out.append(f'<g opacity="{m.f(0.45 / k)}">{dot}</g>')
    return "".join(out)


def hype_frame(p, w, ground="tile", box=None, laps=2):
    """One frame of the orbit loop, p in 0..1."""
    box = box or SQUARE
    x0, y0, W, H = box
    parts = []
    if ground == "tile":
        parts.append(f'<rect x="{x0}" y="{y0}" width="{W}" height="{H}" fill="{m.P3}"/>')
    elif ground == "circle":
        parts.append(f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>')
    parts.append(rings(p, (0.0, 0.5)))
    parts.append(twinkles(p, box))
    hit = seg(p, 0.0, 0.3)
    parts.append(shockwave(hit))
    mp = laps * p
    back, body, front, _, _ = anim.mark_elems(w, moon_phase=mp, uid="main")
    trail = moon_trail(w, mp, 2.2, "mt")
    parts.append(group(back + body + trail + front, dy=-8 * math.sin(4 * math.pi * p)))
    parts.append(burst(hit))
    return anim.wrap(parts, box, ground)


def hype_loop(w, seconds=3.2, fps=30, **kw):
    n = int(seconds * fps)
    return [hype_frame(i / n, w, **kw) for i in range(n)]
