"""The Sirens wave sticker: the B4 coil whale rides a breaker. 320x320, transparent ground.

The whale's geometry is the Sirens B4 mark (COI-3713). A calm sea sits in a round pool, one
wave rolls in from the right, lifts the whale, and it wiggles hi with a sparkle at the top.
Kai picked this form over a swell and a one-line sea (COI-3861).
"""
import math

TEAL, VIOLET, DEEP = "#4ccdd2", "#6a3bf2", "#3b0896"
FOAM = "#bff4f5"
RING = "M60.16 45.21A9.35 9.35 0 0 1 77.77 40.79A31.45 31.45 0 1 1 39.25 26.00C43.47 24.46 50.00 10.75 50.00 6.26"
CURL = "M50 6.26V42.17A13.12 13.12 0 1 1 24.89 36.83"
CUT = "M22.23 40.78A31.45 31.45 0 0 1 28.15 32.93"
SW = 12.25
X0, Y0, W, H = (-16.421, -19.791, 132.843, 132.843)
WC = (41.1, 46.63)  # whale body centre after its 90 degree turn
TAU = 2 * math.pi
BANDS = 5


def _mix(a, b, u):
    pa = [int(a[i:i + 2], 16) for i in (1, 3, 5)]
    pb = [int(b[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join(f"{round(x + (y - x) * u):02x}" for x, y in zip(pa, pb))


def _sea_gradient():
    """Flat depth bands with hard stops. A smooth ramp bands unevenly once frames share a palette."""
    stops = []
    for k in range(BANDS):
        u = k / (BANDS - 1)
        c, o = _mix(TEAL, DEEP, u), 0.75 + 0.2 * u
        for off in (k / BANDS, (k + 1) / BANDS):
            stops.append(f'<stop offset="{off:.3f}" stop-color="{c}" stop-opacity="{o:.2f}"/>')
    return f'<linearGradient id="sea" gradientUnits="userSpaceOnUse" x1="0" y1="62" x2="0" y2="112">{"".join(stops)}</linearGradient>'


DEFS = (f'<linearGradient id="tip" gradientUnits="userSpaceOnUse" x1="50" y1="4" x2="50" y2="30"><stop offset="0" stop-color="{VIOLET}"/>'
        f'<stop offset=".35" stop-color="{VIOLET}"/><stop offset="1" stop-color="{TEAL}"/></linearGradient>'
        f'<mask id="cut" maskUnits="userSpaceOnUse" x="-20" y="-20" width="140" height="140"><rect x="-20" y="-20" width="140" height="140" fill="#fff"/>'
        f'<path d="{CUT}" fill="none" stroke="#000" stroke-width="15.25" stroke-linecap="round"/></mask>'
        + _sea_gradient()
        # a round pool: a soft side fade stripes once frames share a palette
        + f'<mask id="pool" maskUnits="userSpaceOnUse" x="{X0}" y="{Y0}" width="{W}" height="{H}">'
        f'<circle cx="{X0 + W / 2}" cy="{Y0 + H / 2}" r="{W / 2 - 1}" fill="#fff"/></mask>')


def whale():
    return ('<g transform="rotate(90 50 46.63)">'
            f'<circle cx="50.001" cy="55.555" r="31.45" fill="{TEAL}" fill-opacity="0.16"/>'
            f'<g fill="none" stroke-width="{SW}" stroke-linecap="round" stroke-linejoin="round">'
            f'<path mask="url(#cut)" stroke="{VIOLET}" d="{CURL}"/><path stroke="url(#tip)" d="{RING}"/></g>'
            f'<circle cx="43.37" cy="72.63" r="3.4" fill="{TEAL}"/></g>')


def sparkle(x, y, r, op):
    if op <= 0:
        return ""
    p = f"M{x} {y - r}Q{x} {y} {x + r} {y}Q{x} {y} {x} {y + r}Q{x} {y} {x - r} {y}Q{x} {y} {x} {y - r}Z"
    return f'<path d="{p}" fill="#fff" opacity="{op:.3f}"/>'


def sea(surface):
    """surface(x) -> y. Filled below inside the pool, with foam on the surface line."""
    xs = [X0 + W * i / 80 for i in range(81)]
    line = " L".join(f"{x:.2f} {surface(x):.2f}" for x in xs)
    fill = f"M{X0:.2f} {Y0 + H + 5:.2f} L{line} L{X0 + W:.2f} {Y0 + H + 5:.2f}Z"
    return (f'<path d="{fill}" fill="url(#sea)" mask="url(#pool)"/>'
            f'<path d="M{line}" fill="none" stroke="{FOAM}" stroke-width="2.2" stroke-linecap="round" '
            'stroke-opacity=".8" mask="url(#pool)"/>')


def placed(dy, deg, scale=0.78):
    """The whale, shrunk to leave sea room, lifted and tilted about its body centre."""
    cx, cy = WC
    return (f'<g transform="translate(0 {dy:.2f}) rotate({deg:.2f} {cx} {cy}) '
            f'translate({cx} {cy}) scale({scale}) translate({-cx} {-cy})">{whale()}</g>')


def frame(t):
    """t in 0..1. The peak enters off the right edge and leaves off the left, so the loop meets itself."""
    peak = X0 + W + 40 - (W + 100) * t
    hump = lambda x: 26 * math.exp(-((x - peak) / 22) ** 2)  # noqa: E731
    ripple = lambda x: 1.4 * math.sin(TAU * (x / 40 - 2 * t))  # noqa: E731
    surf = lambda x: 84.0 - hump(x) + ripple(x)  # noqa: E731
    slope = (surf(WC[0] + 1) - surf(WC[0] - 1)) / 2
    hi = 10 * math.sin(TAU * 3 * t) * math.exp(-((t - 0.5) / 0.07) ** 2)
    pop = max(0.0, 1 - abs(t - 0.52) / 0.08)
    body = placed(-hump(WC[0]) + 8 + ripple(WC[0]), math.degrees(math.atan(slope)) * 0.7 + hi) + sea(surf)
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{X0} {Y0} {W} {H}" width="320" height="320">'
            f'<defs>{DEFS}</defs>{body}{sparkle(88, 18, 7 * pop, pop)}</svg>')


def frames(seconds=2.4, fps=20):
    n = int(seconds * fps)
    return [frame(i / n) for i in range(n)]
