"""The Sirens wave sticker: the B4 coil whale rides a wave. 320x320 APNG, transparent ground.

The whale's geometry is the Sirens B4 mark (COI-3713). Three forms of the wave are drafted
while Kai picks one: a swell, a single breaker, and a sea drawn as one stroke.
"""
import math

TEAL, VIOLET, DEEP = "#4ccdd2", "#6a3bf2", "#3b0896"
RING = "M60.16 45.21A9.35 9.35 0 0 1 77.77 40.79A31.45 31.45 0 1 1 39.25 26.00C43.47 24.46 50.00 10.75 50.00 6.26"
CURL = "M50 6.26V42.17A13.12 13.12 0 1 1 24.89 36.83"
CUT = "M22.23 40.78A31.45 31.45 0 0 1 28.15 32.93"
SW = 12.25

DEFS = (f'<linearGradient id="tip" gradientUnits="userSpaceOnUse" x1="50" y1="4" x2="50" y2="30"><stop offset="0" stop-color="{VIOLET}"/>'
        f'<stop offset=".35" stop-color="{VIOLET}"/><stop offset="1" stop-color="{TEAL}"/></linearGradient>'
        f'<mask id="cut" maskUnits="userSpaceOnUse" x="-20" y="-20" width="140" height="140"><rect x="-20" y="-20" width="140" height="140" fill="#fff"/>'
        f'<path d="{CUT}" fill="none" stroke="#000" stroke-width="15.25" stroke-linecap="round"/></mask>')


def whale(extra="", body=True, strokes=True):
    s = '<g transform="rotate(90 50 46.63)">'
    if body:
        s += f'<circle cx="50.001" cy="55.555" r="31.45" fill="{TEAL}" fill-opacity="0.16"/>'
    if strokes:
        s += (f'<g fill="none" stroke-width="{SW}" stroke-linecap="round" stroke-linejoin="round">'
              f'<path mask="url(#cut)" stroke="{VIOLET}" d="{CURL}"/><path stroke="url(#tip)" d="{RING}"/></g>'
              f'<circle cx="43.37" cy="72.63" r="3.4" fill="{TEAL}"/>')
    return s + extra + "</g>"


def sparkle(x, y, r, op):
    if op <= 0:
        return ""
    p = f"M{x} {y - r}Q{x} {y} {x + r} {y}Q{x} {y} {x} {y + r}Q{x} {y} {x - r} {y}Q{x} {y} {x} {y - r}Z"
    return f'<path d="{p}" fill="#fff" opacity="{op:.3f}"/>'



VB4 = (-16.421, -19.791, 132.843, 132.843)
X0, Y0, W, H = VB4
WC = (41.1, 46.63)          # whale body centre after its 90 degree turn
FOAM = "#bff4f5"
TAU = 2 * math.pi


def sea(surface, fill_id="sea", foam=True):
    """surface(x) -> y. Filled below, faded out at the left and right edges, foam on the crest line."""
    xs = [X0 + W * i / 80 for i in range(81)]
    top = " L".join(f"{x:.2f} {surface(x):.2f}" for x in xs)
    d = f"M{X0:.2f} {Y0 + H + 5:.2f} L{top} L{X0 + W:.2f} {Y0 + H + 5:.2f}Z"
    line = "M" + " L".join(f"{x:.2f} {surface(x):.2f}" for x in xs)
    s = f'<path d="{d}" fill="url(#{fill_id})" mask="url(#edge)"/>'
    if foam:
        s += f'<path d="{line}" fill="none" stroke="{FOAM}" stroke-width="2.2" stroke-linecap="round" stroke-opacity=".8" mask="url(#edge)"/>'
    return s


SEA_DEFS = (f'<linearGradient id="sea" gradientUnits="userSpaceOnUse" x1="0" y1="50" x2="0" y2="115"><stop offset="0" stop-color="{TEAL}" stop-opacity=".75"/>'
            f'<stop offset="1" stop-color="{DEEP}" stop-opacity=".95"/></linearGradient>'
            # a round pool: a soft side fade stripes once frames share a palette
            f'<mask id="edge" maskUnits="userSpaceOnUse" x="{X0}" y="{Y0}" width="{W}" height="{H}">'
            f'<circle cx="{X0 + W / 2}" cy="{Y0 + H / 2}" r="{W / 2 - 1}" fill="#fff"/></mask>')


def svg(body):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{X0} {Y0} {W} {H}" width="320" height="320">'
            f'<defs>{DEFS}{SEA_DEFS}</defs>{body}</svg>')


def placed(dx, dy, deg, scale=0.78):
    """The whale, shrunk to leave sea room, moved and tilted about its body centre."""
    cx, cy = WC
    return (f'<g transform="translate({dx:.2f} {dy:.2f}) rotate({deg:.2f} {cx} {cy}) '
            f'translate({cx} {cy}) scale({scale}) translate({-cx} {-cy})">{whale()}</g>')


def opt_swell(i, n):
    """W1 swell: a long rolling sea; the whale bobs on it, tilts with the slope, and rocks hi on the crest."""
    t = i / n
    A, k, base = 7.0, TAU / 95, 82.0
    surf = lambda x: base + A * math.sin(k * x - TAU * t)
    x = WC[0]
    y = surf(x)
    slope = A * k * math.cos(k * x - TAU * t)
    hi = 7 * math.sin(TAU * 4 * t) * max(0, math.sin(TAU * t - 1.2)) ** 6
    whale_y = y - 74
    return svg(placed(0, whale_y + 10, math.degrees(math.atan(slope)) * 0.8 + hi) + sea(surf))


def opt_curl(i, n):
    """W2 breaker: calm sea, a wave rolls in from the right, lifts the whale up its face, it flicks hi at the top, the wave passes."""
    t = i / n
    base = 84.0
    cx = X0 + W + 40 - (W + 100) * t          # wave peak runs right to left across
    hump = lambda x: 26 * math.exp(-((x - cx) / 22) ** 2)
    ripple = lambda x: 1.4 * math.sin(TAU * (x / 40 - 2 * t))
    surf = lambda x: base - hump(x) + ripple(x)
    lift = hump(WC[0])
    slope = (surf(WC[0] + 1) - surf(WC[0] - 1)) / 2
    tilt = math.degrees(math.atan(slope)) * 0.7
    at_top = math.exp(-((t - 0.5) / 0.07) ** 2)
    hi = 10 * math.sin(TAU * 3 * t) * at_top
    pop = max(0, 1 - abs(t - 0.52) / 0.08)
    body = placed(0, -lift + 8 + ripple(WC[0]), tilt + hi) + sea(surf)
    return svg(body + sparkle(88, 18, 7 * pop, pop))


def opt_surf(i, n):
    """W3 one line: the ring's stroke carries on as the sea line, so the whale and the wave are one drawn line."""
    t = i / n
    A, k, base = 5.0, TAU / 70, 80.0
    surf = lambda x: base + A * math.sin(k * x - TAU * t)
    pts = " L".join(f"{X0 + W * j / 80:.2f} {surf(X0 + W * j / 80):.2f}" for j in range(81))
    line = (f'<path d="M{pts}" fill="none" stroke="{TEAL}" stroke-width="9.5" stroke-linecap="round" mask="url(#edge)"/>')
    y = surf(WC[0])
    slope = A * k * math.cos(k * WC[0] - TAU * t)
    return svg(placed(0, y - 70, math.degrees(math.atan(slope))) + line)

FORMS = {"swell": opt_swell, "breaker": opt_curl, "oneline": opt_surf}


def frames(form="swell", seconds=2.4, fps=20):
    n = int(seconds * fps)
    return [FORMS[form](i, n) for i in range(n)]
