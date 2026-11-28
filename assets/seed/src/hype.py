"""The orbit cut, the one animation in the pack, for Discord and gaming crowds.

The planet holds still and bobs while the moon zips round on a motion trail, the rings
thump, and each loop opens with rings of material thrown out flat along the ring plane. Every moving part completes
whole cycles per loop, so the last frame meets the first.
"""
import math

import anim
import mark as m
import oneline as o

PC = m.PLANET_C
SQUARE = (PC[0] - 340.0, PC[1] - 340.0, 680.0, 680.0)
SPARK = (m.GREEN, m.PERIWINKLE, "#FFFFFF")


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


def _ring_frame(inner):
    R = o.RING
    return f'<g transform="rotate({m.f(R["rot"])} {m.f(R["cx"])} {m.f(R["cy"])})">{inner}</g>'


def _half(inner, front, uid):
    """Clip ring-plane art to its far half (behind the planet) or its near half (in front)."""
    R = o.RING
    y0 = R["cy"] if front else R["cy"] - 2000
    clip = (f'<clipPath id="{uid}"><rect x="{m.f(R["cx"] - 2000)}" y="{m.f(y0)}" width="4000" height="2000"/>'
            '</clipPath>')
    return _ring_frame(f'{clip}<g clip-path="url(#{uid})">{inner}</g>')


def ejection(u):
    """Rings of material thrown out flat along the ring plane, not radially. Returns (back, front)."""
    if u <= 0 or u >= 1:
        return "", ""
    R = o.RING
    out = []
    for lag, color, width in ((0.0, m.GREEN, 26), (0.12, m.PERIWINKLE, 16), (0.24, "#FFFFFF", 8)):
        v = (u - lag) / (1 - lag)
        if v <= 0:
            continue
        k = 0.8 + 0.75 * out_cubic(v)
        out.append(f'<ellipse cx="{m.f(R["cx"])}" cy="{m.f(R["cy"])}" rx="{m.f(R["rx"] * k)}" '
                   f'ry="{m.f(R["ry"] * k * (1 - 0.35 * v))}" fill="none" stroke="{color}" '
                   f'stroke-width="{m.f(width * (1 - v))}" stroke-opacity="{m.f(0.95 * (1 - v))}"/>')
    inner = "".join(out)
    return _half(inner, False, "ejb"), _half(inner, True, "ejf")


def debris(u, n=14, size=30):
    """Sparks flung along the ring plane, spiralling outward. Returns (back, front)."""
    if u <= 0 or u >= 1:
        return "", ""
    R = o.RING
    a = math.radians(R["rot"])
    back, front = [], []
    for i in range(n):
        t0 = 2 * math.pi * i / n + 0.3 * (i % 3)
        t = t0 + 0.9 * out_cubic(u)
        k = 0.9 + (0.6 + 0.25 * ((i * 7) % 4) / 3) * out_cubic(u)
        lx, ly = R["rx"] * k * math.cos(t), R["ry"] * k * (1 - 0.3 * u) * math.sin(t)
        x = R["cx"] + lx * math.cos(a) - ly * math.sin(a)
        y = R["cy"] + lx * math.sin(a) + ly * math.cos(a)
        r = size * (1 - u) ** 0.6 * (1.0 if i % 2 else 0.65)
        (front if ly > 0 else back).append(star(x, y, r, 200 * u + i * 20, SPARK[i % 3], 1 - u * 0.4))
    return "".join(back), "".join(front)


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
    """Fading ghosts behind the moon. Returns (behind the planet, in front of it)."""
    back, front = [], []
    if speed < 0.6:
        return "", ""
    for k in range(4, 0, -1):
        b, _, f, _, _ = anim.mark_elems(w, moon_phase=mp - k * 0.018 * speed, uid=f"{uid}t{k}",
                                        moon_scale=1 - k * 0.15)
        (front if f else back).append(f'<g opacity="{m.f(0.45 / k)}">{f or b}</g>')
    return "".join(back), "".join(front)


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
    hit = seg(p, 0.0, 0.45)
    ej_back, ej_front = ejection(hit)
    db_back, db_front = debris(hit)
    # The emblem has no moon (COI-3893), so a light orbits the ring in its place.
    body = anim.emblem_svg(laps * p, ((1.0, 0.35, 0.14, m.GREEN), (0.55, 0.9, 0.08, "#FFFFFF")))
    bob = -8 * math.sin(4 * math.pi * p)
    parts.append(group(ej_back + db_back + body + ej_front + db_front, dy=bob))
    return anim.wrap(parts, box, ground)


def hype_loop(w, seconds=3.2, fps=30, **kw):
    n = int(seconds * fps)
    return [hype_frame(i / n, w, **kw) for i in range(n)]
