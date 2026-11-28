"""Sirens SEED mark geometry, measured off Kai's SEED society flag.

Every shape is placed in the flag screenshot's own pixel frame (flag spans x 5..760,
y 5..510), so an overlay against the screenshot checks it directly. Callers place the
result with a transform.
"""
import json
import math
from pathlib import Path

# The slots live in ../palette.json, the one copy coilyco/website vendors (COI-3894).
PALETTE = json.loads((Path(__file__).resolve().parent.parent / "palette.json").read_text())["slots"]
TEAL, VIOLET, NAVY = PALETTE["teal"], PALETTE["violet"], PALETTE["navy"]
P1, P2, P3 = PALETTE["deep"], PALETTE["deeper"], PALETTE["deepest"]
GREEN = PALETTE["green"]  # the planet and its ring, as in the in-game logo (COI-3893)
PERIWINKLE = PALETTE["periwinkle"]
GREEN_ON_LIGHT = PALETTE["green-on-light"]

FLAG = dict(x0=5.0, y0=5.0, x1=760.0, y1=510.0, corner=22.0, border=36.0)
FLAG_ARC_CX = FLAG["x1"] - (FLAG["y1"] - FLAG["y0"]) / 2
FIELD_C = (384.0, 257.5)
FIELD_RINGS = (232.0, 118.0)

PLANET_C = (384.0, 258.0)
PLANET_R = 162.0

RING = dict(cx=384.0, cy=256.0, rx=286.0, ry=70.0, rot=-21.0, w=31.0)

SPIRAL_C = (384.0, 262.0)
SPIRAL_W = 38.0
# radius of the band's centre line at each screen angle (degrees, clockwise from +x)
SPIRAL_KEYS = [(175, 37), (270, 41), (360, 40), (450, 62), (500, 96), (540, 124),
               (630, 131), (700, 129), (720, 129), (726, 129.4)]

# The crescent is the arm's wake, leaving the spiral at 720 degrees. Its inner edge is
# the circle fitted to the flag's crescent, which meets the arm's inner edge.
WAKE_R = 116.0
WAKE_INNER = (622.0, 215.0, 104.0)


def f(v):
    s = f"{v:.2f}".rstrip("0").rstrip(".")
    return "0" if s == "-0" else s


def flag_outline(inset=0.0):
    x0, y0, x1, y1, c = FLAG["x0"] + inset, FLAG["y0"] + inset, FLAG["x1"] - inset, FLAG["y1"] - inset, max(FLAG["corner"] - inset, 0)
    r = (y1 - y0) / 2
    ax = FLAG_ARC_CX
    if c:
        return (f"M{f(x0+c)} {f(y0)} H{f(ax)} A{f(r)} {f(r)} 0 0 1 {f(ax)} {f(y1)} H{f(x0+c)} "
                f"A{f(c)} {f(c)} 0 0 1 {f(x0)} {f(y1-c)} V{f(y0+c)} A{f(c)} {f(c)} 0 0 1 {f(x0+c)} {f(y0)}Z")
    return f"M{f(x0)} {f(y0)} H{f(ax)} A{f(r)} {f(r)} 0 0 1 {f(ax)} {f(y1)} H{f(x0)}Z"


def _interp(keys, a):
    """Monotone cubic (Fritsch-Carlson) through (angle, radius) keys, so the arm never bulges back."""
    xs = [k[0] for k in keys]
    ys = [k[1] for k in keys]
    n = len(keys)
    d = [(ys[i + 1] - ys[i]) / (xs[i + 1] - xs[i]) for i in range(n - 1)]
    m = [d[0]] + [0.0 if d[i - 1] * d[i] <= 0 else (d[i - 1] + d[i]) / 2 for i in range(1, n - 1)] + [d[-1]]
    for i in range(n - 1):
        if d[i] == 0:
            m[i] = m[i + 1] = 0.0
        else:
            a_, b_ = m[i] / d[i], m[i + 1] / d[i]
            h = a_ * a_ + b_ * b_
            if h > 9:
                t = 3 / h ** 0.5
                m[i], m[i + 1] = t * a_ * d[i], t * b_ * d[i]
    if a <= xs[0]:
        return ys[0]
    for i in range(n - 1):
        if xs[i] <= a <= xs[i + 1]:
            hgt = xs[i + 1] - xs[i]
            t = (a - xs[i]) / hgt
            h00, h10 = 2 * t ** 3 - 3 * t ** 2 + 1, t ** 3 - 2 * t ** 2 + t
            h01, h11 = -2 * t ** 3 + 3 * t ** 2, t ** 3 - t ** 2
            return h00 * ys[i] + h10 * hgt * m[i] + h01 * ys[i + 1] + h11 * hgt * m[i + 1]
    return ys[-1]


def spiral_points(a0=None, a1=None, steps=360):
    a0 = SPIRAL_KEYS[0][0] if a0 is None else a0
    a1 = SPIRAL_KEYS[-1][0] if a1 is None else a1
    cx, cy = SPIRAL_C
    out = []
    for i in range(steps + 1):
        a = a0 + (a1 - a0) * i / steps
        r = _interp(SPIRAL_KEYS, a)
        t = math.radians(a)
        out.append((cx + r * math.cos(t), cy + r * math.sin(t)))
    return out


def spiral_band(w=SPIRAL_W, a1=None):
    """Filled outline of the spiral band with a round inner cap, offset along the true normal."""
    pts = spiral_points(a1=a1)
    left, right = [], []
    for i, (x, y) in enumerate(pts):
        xa, ya = pts[max(i - 1, 0)]
        xb, yb = pts[min(i + 1, len(pts) - 1)]
        tx, ty = xb - xa, yb - ya
        n = math.hypot(tx, ty) or 1
        nx, ny = -ty / n, tx / n
        left.append((x + nx * w / 2, y + ny * w / 2))
        right.append((x - nx * w / 2, y - ny * w / 2))
    d = "M" + " L".join(f"{f(x)} {f(y)}" for x, y in left + right[::-1]) + "Z"
    sx, sy = pts[0]
    return d, (sx, sy, w / 2)


def spiral_stroke_d(a1=None):
    pts = spiral_points(a1=a1)
    return "M" + " L".join(f"{f(x)} {f(y)}" for x, y in pts)


def circle_d(cx, cy, r, sweep=1):
    return (f"M{f(cx-r)} {f(cy)} A{f(r)} {f(r)} 0 1 {sweep} {f(cx+r)} {f(cy)} "
            f"A{f(r)} {f(r)} 0 1 {sweep} {f(cx-r)} {f(cy)}Z")


def wake_centre():
    a = math.radians(720)
    r = _interp(SPIRAL_KEYS, 720)
    return SPIRAL_C[0] + r * math.cos(a) + WAKE_R, SPIRAL_C[1] + r * math.sin(a)


def crescent_d(steps=160):
    """The wake as a filled band, the spiral's own width where it leaves the arm."""
    cx, cy = wake_centre()
    ro = WAKE_R + SPIRAL_W / 2
    wx, wy, wr = WAKE_INNER
    start = math.degrees(math.atan2(cy - wy, cx - WAKE_R + SPIRAL_W / 2 - wx))
    outer = [(cx + ro * math.cos(math.radians(180 - 215 * i / steps)),
              cy + ro * math.sin(math.radians(180 - 215 * i / steps))) for i in range(steps + 1)]
    inner = [(wx + wr * math.cos(math.radians(start - (start + 10) * i / steps)),
              wy + wr * math.sin(math.radians(start - (start + 10) * i / steps))) for i in range(steps + 1)]
    return "M" + " L".join(f"{f(x)} {f(y)}" for x, y in outer + inner[::-1]) + "Z"


def ring_d(half=None):
    """Centre line of the ring. half='front' is the near arc, 'back' the far arc, None the whole ellipse."""
    cx, cy, rx, ry = RING["cx"], RING["cy"], RING["rx"], RING["ry"]
    if half == "front":
        return f"M{f(cx-rx)} {f(cy)} A{f(rx)} {f(ry)} 0 0 0 {f(cx+rx)} {f(cy)}"
    if half == "back":
        return f"M{f(cx-rx)} {f(cy)} A{f(rx)} {f(ry)} 0 0 1 {f(cx+rx)} {f(cy)}"
    return (f"M{f(cx-rx)} {f(cy)} A{f(rx)} {f(ry)} 0 1 1 {f(cx+rx)} {f(cy)} "
            f"A{f(rx)} {f(ry)} 0 1 1 {f(cx-rx)} {f(cy)}Z")


def ring_rot():
    return f'rotate({f(RING["rot"])} {f(RING["cx"])} {f(RING["cy"])})'


_clip_n = 0


def emblem(teal=GREEN, navy=NAVY, front_keyline=None, ring_front=False, ids=False, crescent=None, spiral=None):
    """Planet, ring, crescent and spiral, in the flag's layer order (planet under crescent under spiral).

    ring_front draws the ring's near arc across the planet with a keyline in front_keyline,
    the Saturn reading. Off, the near arc hides in the planet as it does in SEED.
    """
    band, (hx, hy, hr) = spiral_band()
    w = RING["w"]
    gid = (lambda n: f' id="{n}"') if ids else (lambda n: "")
    parts = [
        f'<g{gid("ring-back")} transform="{ring_rot()}"><path d="{ring_d()}" fill="none" stroke="{teal}" stroke-width="{f(w)}"/></g>',
        f'<circle{gid("planet")} cx="{f(PLANET_C[0])}" cy="{f(PLANET_C[1])}" r="{f(PLANET_R)}" fill="{teal}"/>',
    ]
    parts += [
        f'<path{gid("crescent")} d="{crescent_d()}" fill="{crescent or navy}"/>',
        f'<g{gid("spiral")} fill="{spiral or navy}"><path d="{band}"/><circle cx="{f(hx)}" cy="{f(hy)}" r="{f(hr)}"/></g>',
    ]
    if ring_front:
        kl = front_keyline or navy
        global _clip_n
        _clip_n += 1
        cid = f"planet-clip-{_clip_n}"
        parts.append(
            f'<defs><clipPath id="{cid}"><circle cx="{f(PLANET_C[0])}" cy="{f(PLANET_C[1])}" r="{f(PLANET_R)}"/></clipPath></defs>'
            f'<g{gid("ring-front")} clip-path="url(#{cid})"><g transform="{ring_rot()}">'
            f'<path d="{ring_d("front")}" fill="none" stroke="{kl}" stroke-width="{f(w+16)}"/>'
            f'<path d="{ring_d("front")}" fill="none" stroke="{teal}" stroke-width="{f(w)}"/></g></g>')
    return "".join(parts)


def field(clip_id):
    cx, cy = FIELD_C
    r1, r2 = FIELD_RINGS
    return (f'<g clip-path="url(#{clip_id})"><rect x="0" y="0" width="800" height="520" fill="{P1}"/>'
            f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r1)}" fill="{P2}"/>'
            f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r2)}" fill="{P3}"/></g>')


def flag(clip_id="seed-flag", **kw):
    """The whole flag: field, emblem, then the border on top, clipped to the rounded shape."""
    shape = flag_outline()
    defs = f'<clipPath id="{clip_id}"><path d="{shape}"/></clipPath>'
    body = (field(clip_id)
            + f'<g clip-path="url(#{clip_id})">{emblem(**kw)}</g>'
            + f'<path d="{shape}" fill="none" stroke="{NAVY}" stroke-width="{f(FLAG["border"]*2)}" clip-path="url(#{clip_id})"/>')
    return defs, body
