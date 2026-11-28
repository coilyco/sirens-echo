"""Discord emoji for the Sirens SEED pack, 128x128, drawn from the one-line mark's motifs.

Transparent emoji carry a deep-purple sticker outline so the teal reads on Discord's light
theme as well as its dark one. Each name is what members type between colons.
"""
import math

import anim
import hype
import mark as m
import oneline as o

OUT = m.P3
W = 128.0
LINE = 11.0
EDGE = 7.0
BOLD = 28.0


def _svg(body, vb=(0, 0, W, W)):
    x, y, w, h = vb
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{m.f(x)} {m.f(y)} {m.f(w)} {m.f(h)}" '
            f'width="128" height="128">{body}</svg>\n')


def _sticker(d, w=LINE, color=m.TEAL, cap="round"):
    """A stroked path twice: the outline underneath, the colour on top."""
    base = f'fill="none" stroke-linecap="{cap}" stroke-linejoin="round" d="{d}"'
    return (f'<path {base} stroke="{OUT}" stroke-width="{m.f(w + 2 * EDGE)}"/>'
            f'<path {base} stroke="{color}" stroke-width="{m.f(w)}"/>')


def _dot(x, y, r, color=m.VIOLET):
    return f'<circle cx="{m.f(x)}" cy="{m.f(y)}" r="{m.f(r)}" fill="{color}" stroke="{OUT}" stroke-width="{m.f(EDGE)}"/>'


def _poly(pts):
    return "M" + " L".join(f"{m.f(x)} {m.f(y)}" for x, y in pts)


def planet():
    """The bleed icon at emoji size: a disc keeps it legible on both themes."""
    box = (170.0, 42.0, 428.0, 428.0)
    return anim.frame(0.08, BOLD, ground="circle", pulse=False, box=box)


def crescent():
    """A true crescent, outer disc minus an offset disc, with the violet moon held in its cup."""
    R, r = 46.0, 40.0
    ox, oy = 62.0, 66.0
    hx, hy = 80.0, 48.0
    dx, dy = hx - ox, hy - oy
    dd = math.hypot(dx, dy)
    a = (R * R - r * r + dd * dd) / (2 * dd)
    h = math.sqrt(R * R - a * a)
    mx, my = ox + a * dx / dd, oy + a * dy / dd
    p1 = (mx + h * dy / dd, my - h * dx / dd)
    p2 = (mx - h * dy / dd, my + h * dx / dd)
    d = (f"M{m.f(p1[0])} {m.f(p1[1])} A{R} {R} 0 1 0 {m.f(p2[0])} {m.f(p2[1])} "
         f"A{r} {r} 0 0 1 {m.f(p1[0])} {m.f(p1[1])}Z")
    body = (f'<path d="{d}" fill="{m.TEAL}" stroke="{OUT}" stroke-width="{m.f(EDGE * 2)}" stroke-linejoin="round" '
            f'paint-order="stroke"/>' + _dot(76, 54, 11))
    return _svg(body)


def wave():
    """The little wave from the top of the mark, curling into a spiral the way the line does."""
    pts = []
    for i in range(61):
        x = 10 + i * 1.3
        pts.append((x, 92 - 10 * math.sin((x - 10) / 78 * math.pi * 1.4)))
    cx, cy = 96.0, 62.0
    ex, ey = pts[-1]
    a0 = math.atan2(ey - cy, ex - cx)
    r0 = math.hypot(ex - cx, ey - cy)
    for k in range(1, 70):
        a = a0 - k * 0.11
        r = r0 * (1 - k / 82)
        pts.append((cx + r * math.cos(a), cy + r * math.sin(a)))
    xs, ys = [q[0] for q in pts], [q[1] for q in pts]
    k = 96 / max(max(xs) - min(xs), max(ys) - min(ys))
    ox, oy = 64 - k * (max(xs) + min(xs)) / 2, 64 - k * (max(ys) + min(ys)) / 2
    fit = [(ox + k * x, oy + k * y) for x, y in pts]
    return _svg(_sticker(_poly(fit), w=LINE + 1))


def moon():
    """The violet moon on a short arc of orbit."""
    arc = [(64 + 48 * math.cos(math.radians(a)), 72 + 20 * math.sin(math.radians(a))) for a in range(200, 341, 4)]
    return _svg(_sticker(_poly(arc)) + _dot(64, 60, 24))


def heart():
    """A heart drawn in one line, closed by the moon at its point."""
    pts = []
    for i in range(0, 361, 3):
        t = math.radians(i)
        x = 16 * math.sin(t) ** 3
        y = -(13 * math.cos(t) - 5 * math.cos(2 * t) - 2 * math.cos(3 * t) - math.cos(4 * t))
        pts.append((64 + x * 3.0, 62 + y * 3.0))
    return _svg(_sticker(_poly(pts[6:-6])) + _dot(64, 62 + 17 * 3.0 * 0.98, 10))


def spin_frames(n=36):
    """Your flag's spiral, navy on the teal planet, surging through two turns with ghost trails."""
    sp = o.spiral_line(a1=690)
    cx, cy = m.SPIRAL_C

    def spiral(a, op=1.0):
        c, s = math.cos(a), math.sin(a)
        rot = [(cx + (x - cx) * c - (y - cy) * s, cy + (x - cx) * s + (y - cy) * c) for x, y in sp]
        return (f'<path d="{_poly(rot)}" fill="none" stroke="{m.NAVY}" stroke-width="30" stroke-linecap="round" '
                f'stroke-linejoin="round" stroke-opacity="{m.f(op)}"/>')
    out = []
    for i in range(n):
        p = i / n
        a = math.radians(720 * p + 70 * math.sin(2 * math.pi * p))
        wob = 1 + 0.05 * math.sin(4 * math.pi * p)
        body = (f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(166 * wob)}" fill="{m.P3}"/>'
                f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(150 * wob)}" fill="{m.TEAL}"/>'
                + "".join(spiral(a - math.radians(28 * k), 0.22 / k) for k in (3, 2, 1)) + spiral(a))
        out.append(_svg(body, (cx - 172, cy - 172, 344, 344)))
    return out


def orbit_frames(n=36):
    """The moon zipping two laps with a motion trail while the rings thump."""
    box = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)
    return [hype.hype_frame(i / n, BOLD, ground="circle", box=box, spin=False, laps=2) for i in range(n)]


def draw_frames():
    """Draw fast, pop, sparkle. Starts on the finished mark, the frame Discord's picker shows."""
    box = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)
    frames = hype.hype_draw_on(BOLD, fps=20, ground="circle", box=box)
    hold = 18
    return frames[-hold:] + frames[:-hold]


STATIC = {"seed_planet": planet, "seed_crescent": crescent, "seed_wave": wave, "seed_moon": moon, "seed_heart": heart}
ANIMATED = {"seed_spin": (spin_frames, 24), "seed_orbit": (orbit_frames, 20), "seed_draw": (draw_frames, 20)}
