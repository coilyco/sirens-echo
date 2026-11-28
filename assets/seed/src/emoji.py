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
EDGE = 7.0
BOLD = 28.0


def _svg(body, vb=(0, 0, W, W)):
    x, y, w, h = vb
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{m.f(x)} {m.f(y)} {m.f(w)} {m.f(h)}" '
            f'width="128" height="128">{body}</svg>\n')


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


def spiral():
    """Your flag's spiral, navy on the teal planet."""
    sp = o.spiral_line(a1=690)
    cx, cy = m.SPIRAL_C
    body = (f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="166" fill="{m.P3}"/>'
            f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="150" fill="{m.TEAL}"/>'
            f'<path d="{_poly(sp)}" fill="none" stroke="{m.NAVY}" stroke-width="30" stroke-linecap="round" '
            f'stroke-linejoin="round"/>')
    return _svg(body, (cx - 172, cy - 172, 344, 344))


def orbit_frames(n=36):
    """The moon zipping two laps with a motion trail while the rings thump."""
    box = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)
    return [hype.hype_frame(i / n, BOLD, ground="circle", box=box, laps=2) for i in range(n)]


STATIC = {"seed_planet": planet, "seed_spiral": spiral, "seed_crescent": crescent}
ANIMATED = {"seed_orbit": (orbit_frames, 20)}
