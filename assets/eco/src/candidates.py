"""Icon-round candidates for the Sirens Eco mark (COI-3986). Kai picks one before the pack is cut.

Run with `just eco-candidates <out dir>`. Writes each candidate's SVG for dark and light
grounds into ../candidates/, and the review rasters (app icon, favicon, emoji, each at 2x)
into the out dir. Delete this file and ../candidates/ once the mark is picked.
"""
import math
import pathlib
import subprocess
import sys

import build as b

ROOT = pathlib.Path(__file__).resolve().parent.parent
SW = 13.0  # the shared stroke, near the Sirens weight

CANDIDATES = {
    "crozier": "A fern frond rising from the ground and unfurling into a coil: growth, and the coilyco coil.",
    "commons": "Two leaves that close into one circle: a cooperative world where each half needs the other.",
    "seasons": "A ring broken into four arcs around a leaf: the year's cycle turning around what grows.",
    "settlement": "A leaf breaking out through a hexagon: civilization and the ecosystem sharing one tile.",
    "climate": "A sun rising over two waves: the climate the whole server shares.",
    "ecoregion": "Contour lines around a peak, like a survey map: the land itself, read from above.",
}


def colors(variant):
    v = b.VARIANTS[variant]
    return v["stroke"], v["leaf"][0], v["leaf"][1]


def grad(ids, a, c, x0, y0, x1, y1):
    return (f'<linearGradient id="{ids}" gradientUnits="userSpaceOnUse" x1="{b.f(x0)}" y1="{b.f(y0)}" '
            f'x2="{b.f(x1)}" y2="{b.f(y1)}"><stop offset="0" stop-color="{a}"/><stop offset="1" stop-color="{c}"/></linearGradient>')


def stroke(d, color, w=SW, extra=""):
    return (f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{b.f(w)}" stroke-linecap="round" '
            f'stroke-linejoin="round"{extra}/>')


def arc(cx, cy, r, a0, a1, n=96):
    return b.line_d([(cx + r * math.cos(math.radians(a0 + (a1 - a0) * i / n)),
                      cy + r * math.sin(math.radians(a0 + (a1 - a0) * i / n))) for i in range(n + 1)])


def crozier(variant):
    defs, parts = b.mark_svg(variant, "c")
    return defs, parts


def commons(variant):
    """Each half is a semicircle closed by one shared S, pulled apart by a hair."""
    g, v0, v1 = colors(variant)
    s_back = "C64 66 36 34 50 10"
    left = f"M50 10 A40 40 0 0 0 50 90 {s_back}Z"
    right = f"M50 10 A40 40 0 0 1 50 90 {s_back}Z"
    return grad("k", v0, v1, 50, 10, 90, 90), (f'<path d="{left}" fill="{g}" transform="translate(-3 0)"/>'
                                                f'<path d="{right}" fill="url(#k)" transform="translate(3 0)"/>')


def seasons(variant):
    g, v0, v1 = colors(variant)
    gap = 24
    arcs = "".join(stroke(arc(50, 50, 36, q * 90 - 45 + gap / 2, q * 90 + 45 - gap / 2), g) for q in range(4))
    leaf, _ = b._leaf_d((34, 68), (68, 32), belly=15, back=5)
    return grad("k", v0, v1, 34, 68, 68, 32), arcs + f'<path d="{leaf}" fill="url(#k)"/>'


def settlement(variant):
    g, v0, v1 = colors(variant)
    pts = [(50 + 38 * math.cos(math.radians(-90 + 60 * i)), 54 + 38 * math.sin(math.radians(-90 + 60 * i)))
           for i in range(7)]
    # Open the hexagon at its upper-right edge, so the leaf leaves through the gap.
    (ax, ay), (bx, by) = pts[0], pts[1]
    start = (ax + (bx - ax) * 0.62, ay + (by - ay) * 0.62)
    end = (ax + (bx - ax) * 0.22, ay + (by - ay) * 0.22)
    hexa = b.line_d([start] + pts[1:6] + [pts[0], end])
    leaf, _ = b._leaf_d((44, 70), (88, 6), belly=16, back=5)
    return grad("k", v0, v1, 44, 70, 88, 6), f'<path d="{leaf}" fill="url(#k)"/>' + stroke(hexa, g)


def climate(variant):
    g, v0, v1 = colors(variant)
    sun = stroke(arc(50, 48, 22, 180, 360), g)
    def wave(y, x0, x1, amp=3.8):
        n = 80
        return b.line_d([(x0 + (x1 - x0) * i / n, y + amp * math.sin(i / n * 2 * math.pi * 2)) for i in range(n + 1)])
    return grad("k", v0, v1, 12, 0, 88, 0), (sun + stroke(wave(64, 12, 88), "url(#k)", 10)
                                              + stroke(wave(82, 26, 74), "url(#k)", 10))


def ecoregion(variant):
    """Three nested contours, the summit ring in the accent. No dot, which read as an eye."""
    g, v0, v1 = colors(variant)
    out = ""
    for i, r in enumerate((40, 25, 11)):
        cx, cy = 50 + i * 4, 52 - i * 4
        pts = []
        for k in range(181):
            t = 2 * math.pi * k / 180
            rr = r * (1 + 0.10 * math.sin(2 * t + 0.6 + i * 0.5) + 0.06 * math.cos(3 * t + i))
            pts.append((cx + rr * math.cos(t), cy + rr * math.sin(t) * 0.92))
        out += stroke(b.line_d(pts) + "Z", g if i < 2 else "url(#k)", 8.5)
    return grad("k", v0, v1, 46, 38, 70, 58), out


DRAW = {"crozier": crozier, "commons": commons, "seasons": seasons, "settlement": settlement,
        "climate": climate, "ecoregion": ecoregion}


def mark_svg(name, variant, ground=None, radius=0.0, pad=0.0):
    """The candidate in a 100 box, optionally on a rounded-square ground with padding."""
    defs, parts = DRAW[name](variant)
    lo, hi = -pad, 100 + 2 * pad
    bg = ""
    if ground:
        bg = f'<rect x="{b.f(lo)}" y="{b.f(lo)}" width="{b.f(hi)}" height="{b.f(hi)}" rx="{b.f(hi * radius)}" fill="{ground}"/>'
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{b.f(lo)} {b.f(lo)} {b.f(hi)} {b.f(hi)}" role="img" '
            f'aria-label="Sirens Eco candidate: {name}"><defs>{defs}</defs>{bg}{parts}</svg>\n')


def raster(svg_text, out, px):
    out.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(["rsvg-convert", "-w", str(px), "-h", str(px), "-o", str(out)], input=svg_text.encode(), check=True)


def main(out):
    cdir = ROOT / "candidates"
    cdir.mkdir(exist_ok=True)
    for name in CANDIDATES:
        for variant, ground in (("dark", b.PAL["deepest"]), ("light", "#FFFFFF")):
            (cdir / f"{name}-{variant}.svg").write_text(mark_svg(name, variant))
            # App icon: a rounded square at 22% radius, as phones draw it.
            raster(mark_svg(name, variant, ground, 0.22, 18), out / f"{name}-app-{variant}.png", 256)
            # Favicon and emoji: transparent and near full bleed.
            raster(mark_svg(name, variant, pad=4), out / f"{name}-fav-{variant}.png", 64)
            raster(mark_svg(name, variant, pad=4), out / f"{name}-emoji-{variant}.png", 96)
            print(name, variant)


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1]).resolve())
