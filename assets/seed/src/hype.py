"""The loud cut of the animations, for Discord and gaming crowds.

The mark crouches, spin-dashes a full turn with ghost trails, lands with an elastic pop,
a shockwave and a sparkle burst, while the moon whips round with a motion trail. Every
moving part completes whole cycles per loop, so the last frame meets the first.
"""
import math

import anim
import mark as m

PC = m.PLANET_C
SQUARE = (PC[0] - 340.0, PC[1] - 340.0, 680.0, 680.0)
SPARK = (m.TEAL, m.VIOLET, "#FFFFFF")


def seg(t, a, b):
    return max(0.0, min(1.0, (t - a) / (b - a)))


def smooth(t):
    return t * t * (3 - 2 * t)


def out_cubic(t):
    return 1 - (1 - t) ** 3


def elastic(t):
    """Overshoot-and-settle from 0 to 1."""
    if t <= 0:
        return 0.0
    if t >= 1:
        return 1.0
    return 2 ** (-9 * t) * math.sin((t - 0.075) * 2 * math.pi / 0.32) + 1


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


def hype_frame(p, w, ground="tile", box=None, spin=True, laps=1):
    """One frame of the loud loop, p in 0..1, on a square stage so a full turn never clips."""
    box = box or SQUARE
    x0, y0, W, H = box
    parts = []
    if ground == "tile":
        parts.append(f'<rect x="{x0}" y="{y0}" width="{W}" height="{H}" fill="{m.P3}"/>')
    elif ground == "circle":
        parts.append(f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>')
    land = 0.52
    parts.append(rings(p, (land, 0.02) if spin else (0.0, 0.5)))
    parts.append(twinkles(p, box))
    crouch = seg(p, 0.10, 0.22)
    whirl = seg(p, 0.22, land)
    pop = seg(p, land, 0.8)
    angle = 360 * smooth(whirl) if spin else 0.0
    sx = sy = 1.0
    if spin and p < 0.22:
        c = math.sin(math.pi * crouch * 0.5)
        sx, sy = 1 + 0.09 * c, 1 - 0.14 * c
    elif spin and p < land:
        sx, sy = 1.06 - 0.06 * whirl, 0.88 + 0.12 * whirl
    elif spin:
        k = 0.2 * (1 - elastic(pop))
        sx, sy = 1 + k, 1 + k * 0.8
    dy = -6 * math.sin(2 * math.pi * p) if spin else -8 * math.sin(4 * math.pi * p)
    mp = laps * p + (smooth(seg(p, 0.22, 0.62)) if spin else 0.0)
    speed = 1 + (math.sin(math.pi * seg(p, 0.22, 0.62)) * 3 if spin else 1.2)
    if spin and 0 < whirl < 1:
        for k in (3, 2, 1):
            _, body, _, _, _ = anim.mark_elems(w, moon=False, uid=f"g{k}")
            parts.append(group(body, angle - k * 22 * math.sin(math.pi * whirl), sx, sy, dy, 0.16 * (4 - k) / 3))
    parts.append(shockwave(pop if spin else seg(p, 0.0, 0.3)))
    back, body, front, _, _ = anim.mark_elems(w, moon_phase=mp, uid="main")
    trail = moon_trail(w, mp, speed, "mt")
    parts.append(group(back + body + trail + front, angle, sx, sy, dy))
    parts.append(burst(pop if spin else seg(p, 0.0, 0.3)))
    return anim.wrap(parts, box, ground)


def hype_loop(w, seconds=3.2, fps=30, **kw):
    n = int(seconds * fps)
    return [hype_frame(i / n, w, **kw) for i in range(n)]


def hype_draw_on(w, fps=30, ground="tile", box=None):
    """Draw the line fast, then pop with a shockwave and a sparkle burst, then idle on twinkles."""
    box = box or SQUARE
    x0, y0, W, H = box
    n_draw, n_pop, n_hold = int(0.7 * fps), int(0.8 * fps), int(0.9 * fps)
    frames = []
    total = n_draw + n_pop + n_hold
    for i in range(total):
        p = i / total
        parts = []
        if ground == "tile":
            parts.append(f'<rect x="{x0}" y="{y0}" width="{W}" height="{H}" fill="{m.P3}"/>')
        elif ground == "circle":
            parts.append(f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>')
        u_pop = (i - n_draw) / n_pop if i >= n_draw else 0.0
        parts.append(rings(min(1.0, max(0.0, u_pop)) * 0.0 + (0.5 if i >= n_draw else 0.0), (0.5,) if 0 <= u_pop < 0.3 else ()))
        parts.append(twinkles(p, box))
        draw = out_cubic(min(1.0, (i + 1) / n_draw))
        k = 0.22 * (1 - elastic(min(1.0, u_pop))) if i >= n_draw else 0.0
        parts.append(shockwave(u_pop if i >= n_draw else 0))
        back, body, front, _, _ = anim.mark_elems(w, draw=draw, moon_phase=0.0, uid="main")
        parts.append(group(back + body + front, 0, 1 + k, 1 + k * 0.8))
        parts.append(burst(u_pop if i >= n_draw else 0))
        frames.append(anim.wrap(parts, box, ground))
    return frames
