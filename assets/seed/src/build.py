"""Build the Sirens SEED pack's vector masters from mark.py.

Run with `just seed-assets`. Every master is written as flat filled paths, one per color,
so it opens the same in a browser, a design tool, or a rasteriser.
"""
import math
import pathlib
import subprocess
import sys

import pathops
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.svgLib.path import parse_path

import mark as m

ROOT = pathlib.Path(__file__).resolve().parent.parent


def P(d, xf=None):
    path = pathops.Path()
    pen = path.getPen()
    parse_path(d, TransformPen(pen, xf) if xf else pen)
    return path


def rot(deg, cx, cy):
    a = math.radians(deg)
    c, s = math.cos(a), math.sin(a)
    return (c, s, -s, c, cx - c * cx + s * cy, cy - s * cx - c * cy)


def op(a, b, kind):
    return pathops.op(a, b, kind, fix_winding=True)


def union(*ps):
    out = pathops.Path()
    for p in ps:
        out = op(out, p, pathops.PathOp.UNION)
    return out


def minus(a, b):
    return op(a, b, pathops.PathOp.DIFFERENCE)


def inter(a, b):
    return op(a, b, pathops.PathOp.INTERSECTION)


def circle(cx, cy, r):
    return P(m.circle_d(cx, cy, r))


def ring():
    centre = P(m.ring_d(), rot(m.RING["rot"], m.RING["cx"], m.RING["cy"]))
    centre.stroke(m.RING["w"], pathops.LineCap.BUTT_CAP, pathops.LineJoin.ROUND_JOIN, 4)
    return union(centre)


def planet():
    return circle(*m.PLANET_C, m.PLANET_R)


def spiral():
    band, (hx, hy, hr) = m.spiral_band()
    return union(P(band), circle(hx, hy, hr))


def crescent():
    return union(P(m.crescent_d()))


def emblem_layers(clip=None):
    layers = [(m.TEAL, ring()), (m.TEAL, planet()), (m.NAVY, crescent()), (m.NAVY, spiral())]
    return [(c, inter(p, clip) if clip is not None else p) for c, p in layers]


def flatten(layers):
    """Painter's order in, one disjoint path per color out."""
    covered = pathops.Path()
    regions = []
    for color, p in reversed(layers):
        regions.append((color, minus(p, covered)))
        covered = union(covered, p)
    by_color = {}
    for color, p in reversed(regions):
        by_color[color] = union(by_color.get(color, pathops.Path()), p)
    return [(c, p) for c, p in by_color.items() if p.area > 0.01]


def d_of(path, xf):
    pen = SVGPathPen(None, ntos=lambda v: m.f(v))
    path.draw(TransformPen(pen, xf))
    return pen.getCommands()


def write_svg(name, layers, box, title, out_w=None, flat=True):
    x, y, w, h = box
    k = (out_w / w) if out_w else 1.0
    xf = (k, 0, 0, k, -x * k, -y * k)
    W, H = w * k, h * k
    parts = flatten(layers) if flat else layers
    body = "".join(f'<path fill="{c}" d="{d_of(p, xf)}"/>' for c, p in parts)
    svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {m.f(W)} {m.f(H)}" '
           f'width="{m.f(W)}" height="{m.f(H)}" role="img" aria-label="{title}"><title>{title}</title>{body}</svg>\n')
    out = ROOT / name
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(svg)
    return out


def flag_layers():
    shape = P(m.flag_outline())
    inner = P(m.flag_outline(inset=m.FLAG["border"]))
    cx, cy = m.FIELD_C
    r1, r2 = m.FIELD_RINGS
    return ([(m.P1, shape), (m.P2, inter(circle(cx, cy, r1), shape)), (m.P3, inter(circle(cx, cy, r2), shape))]
            + emblem_layers(shape) + [(m.NAVY, minus(shape, inner))])


def flag_box():
    F = m.FLAG
    return (F["x0"], F["y0"], F["x1"] - F["x0"], F["y1"] - F["y0"])


def circle_crop_layers():
    cx, cy, r = (m.FLAG["x0"] + m.FLAG["x1"]) / 2, (m.FLAG["y0"] + m.FLAG["y1"]) / 2, (m.FLAG["y1"] - m.FLAG["y0"]) / 2
    disc = circle(cx, cy, r)
    fx, fy = m.FIELD_C
    r1, r2 = m.FIELD_RINGS
    layers = ([(m.P1, disc), (m.P2, inter(circle(fx, fy, r1), disc)), (m.P3, inter(circle(fx, fy, r2), disc))]
              + emblem_layers(disc) + [(m.NAVY, minus(disc, circle(cx, cy, r - m.FLAG["border"])))])
    return layers, (cx - r, cy - r, 2 * r, 2 * r)


def mark_box(pad=12):
    x0, y0, x1, y1 = union(ring(), planet(), crescent(), spiral()).bounds
    return (x0 - pad, y0 - pad, x1 - x0 + 2 * pad, y1 - y0 + 2 * pad)


def mono(color):
    solid = minus(union(ring(), planet()), union(crescent(), spiral()))
    return [(color, solid)]


def render_png(svg, png, w, h=None):
    png.parent.mkdir(parents=True, exist_ok=True)
    cmd = ["rsvg-convert", "-w", str(w)] + (["-h", str(h)] if h else []) + [str(svg), "-o", str(png)]
    subprocess.run(cmd, check=True)


def logo():
    outs = {}
    outs["flag"] = write_svg("logo/sirens-seed-flag.svg", flag_layers(), flag_box(), "Sirens SEED", out_w=1510)
    layers, box = circle_crop_layers()
    outs["circle"] = write_svg("logo/sirens-seed-circle.svg", layers, box, "Sirens SEED", out_w=1024)
    mb = mark_box()
    outs["mark"] = write_svg("logo/sirens-seed-mark.svg", emblem_layers(), mb, "Sirens SEED", out_w=1200)
    outs["mono-teal"] = write_svg("logo/sirens-seed-mono-teal.svg", mono(m.TEAL), mb, "Sirens SEED", out_w=1200)
    outs["mono-white"] = write_svg("logo/sirens-seed-mono-white.svg", mono("#FFFFFF"), mb, "Sirens SEED", out_w=1200)
    for name, svg in outs.items():
        widths = (2048, 1024, 512) if name != "circle" else (1024, 512, 256, 128, 64)
        for w in widths:
            render_png(svg, ROOT / "logo" / "png" / f"sirens-seed-{name}-{w}.png", w)
    return outs


if __name__ == "__main__":
    stages = sys.argv[1:] or ["logo"]
    for stage in stages:
        result = globals()[stage]()
        for k, v in (result or {}).items():
            print(f"{stage}: {k} -> {v.relative_to(ROOT)}")
