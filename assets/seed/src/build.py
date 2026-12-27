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
import oneline as o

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
    centre.convertConicsToQuads()
    return union(centre)


def planet():
    return circle(*m.PLANET_C, m.PLANET_R)


def spiral():
    band, (hx, hy, hr) = m.spiral_band()
    return union(P(band), circle(hx, hy, hr))


def crescent():
    return union(P(m.crescent_d()))


def emblem_layers(clip=None):
    layers = [(m.GREEN, ring()), (m.GREEN, planet()), (m.NAVY, crescent()), (m.NAVY, spiral())]
    return [(c, inter(p, clip) if clip is not None else p) for c, p in layers]


# One tone per logo, never a dark mark on a dark field.
# Both cut the spiral through to the ground.
VARIANTS = {
    "dark": {"body": m.GREEN, "crescent": m.PERIWINKLE, "words": (m.PERIWINKLE, m.GREEN),
             "ground": (m.P3, m.P2, m.P1)},
    "light": {"body": m.GREEN_ON_LIGHT, "crescent": m.NAVY, "words": (m.NAVY, m.GREEN_ON_LIGHT),
              "ground": ("#FFFFFF", None, None)},
}


def variant_layers(variant, clip=None):
    v = VARIANTS[variant]
    body = minus(union(ring(), planet()), spiral())
    layers = [(v["body"], body), (v["crescent"], crescent())]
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


BOLD = 28.0


def rounded_rect(x, y, w, h, r):
    return P(f"M{x+r} {y} H{x+w-r} A{r} {r} 0 0 1 {x+w} {y+r} V{y+h-r} A{r} {r} 0 0 1 {x+w-r} {y+h} "
             f"H{x+r} A{r} {r} 0 0 1 {x} {y+h-r} V{y+r} A{r} {r} 0 0 1 {x+r} {y}Z")


def spaced(points, gap=2.0):
    """Drop points closer than gap to the last kept one. Skia's boolean ops fail on near-duplicates."""
    out = [points[0]]
    for q in points[1:-1]:
        if math.hypot(q[0] - out[-1][0], q[1] - out[-1][1]) >= gap:
            out.append(q)
    return out + [points[-1]]


def stroked(points, w):
    path = P(o.d_of(spaced(points)))
    path.stroke(w, pathops.LineCap.ROUND_CAP, pathops.LineJoin.ROUND_JOIN, 4)
    path.convertConicsToQuads()
    return union(path)


def oneline_parts(w, moon_frac=0.0):
    """The line, with a gap knocked out round the moon, the moon, and the gap itself."""
    line = union(*(stroked(s, w) for s in o.line_paths(o.best_join(), 0.8)))
    mx, my = o.moon_pos(moon_frac)
    mr = w * 1.1
    gap = circle(mx, my, mr + w / 2)
    return minus(line, gap), circle(mx, my, mr), gap


def mark_parts(w, moon_frac=0.0):
    """SEED's colours: a green planet with the line navy across it, teal where it leaves as the ring, a green moon."""
    line, moon, gap = oneline_parts(w, moon_frac)
    planet = circle(*m.PLANET_C, m.PLANET_R)
    return {"planet": minus(planet, gap), "inside": inter(line, planet), "ring": minus(line, planet), "moon": moon}


def mark_layers(w, moon_frac=0.0, xf=None):
    parts = mark_parts(w, moon_frac)
    if xf:
        parts = {k: v.transform(*xf) for k, v in parts.items()}
    return [(m.GREEN, parts["planet"]), (m.NAVY, parts["inside"]), (m.TEAL, parts["ring"]), (m.GREEN, parts["moon"])]


def oneline_layers(w, ground=None, clip=None, moon_frac=0.0):
    layers = [(m.P3, ground)] if ground is not None else []
    layers += mark_layers(w, moon_frac)
    if clip is not None:
        layers = [(c, p if p is ground else inter(p, clip)) for c, p in layers]
    return layers


def oneline_mono(w, color):
    """One colour: the planet with the spiral cut out of it, as in SEED, plus the ring and the moon."""
    parts = mark_parts(w)
    return [(color, union(minus(parts["planet"], parts["inside"]), parts["ring"], parts["moon"]))]


def oneline_box(w, pad=None):
    parts = mark_parts(w)
    x0, y0, x1, y1 = union(*parts.values()).bounds
    pad = w if pad is None else pad
    return (x0 - pad, y0 - pad, x1 - x0 + 2 * pad, y1 - y0 + 2 * pad)


def icon_layers(w, bleed, moon_frac=-0.1):
    """Round icon: the emblem on the deepest disc. Fit shows the whole ring, bleed crops it at the rim."""
    cx, cy = m.PLANET_C[0], 256.0
    r = 214.0 if bleed else 318.0
    disc = circle(cx, cy, r)
    return [(m.P3, disc)] + variant_layers("dark", disc), (cx - r, cy - r, 2 * r, 2 * r)


def logo():
    """The master mark is the in-game emblem (COI-3893), as a dark and a light logo."""
    outs = {}
    box = mark_box()
    for variant in VARIANTS:
        outs[f"mark-{variant}"] = write_svg(f"logo/sirens-seed-mark-{variant}.svg", variant_layers(variant), box,
                                            "Sirens SEED", out_w=1200)
    for color, cname in ((m.GREEN, "green"), ("#FFFFFF", "white"), (m.NAVY, "navy")):
        outs[f"mono-{cname}"] = write_svg(f"logo/sirens-seed-mono-{cname}.svg", mono(color), box,
                                          "Sirens SEED", out_w=1200)
    for stale in ("sirens-seed-mark", "sirens-seed-mono-teal"):
        (ROOT / "logo" / f"{stale}.svg").unlink(missing_ok=True)
        for px in (2048, 1024, 512):
            (ROOT / "logo" / "png" / f"{stale}-{px}.png").unlink(missing_ok=True)
    outs["society-flag"] = write_svg("logo/sirens-seed-society-flag.svg", flag_layers(), flag_box(),
                                     "Sirens SEED society flag", out_w=1510)
    for name, svg in outs.items():
        for px in (2048, 1024, 512):
            render_png(svg, ROOT / "logo" / "png" / f"sirens-seed-{name}-{px}.png", px)
    return outs


FONTS = {"chakra-petch": ("ChakraPetch-Bold.ttf", None)}
WORDMARK_FONT = "chakra-petch"
INK = "#EDEAFB"


def placed(path, cx, cy, s):
    """Move a path from the flag frame so the planet centre lands on (cx, cy) at scale s."""
    pcx, pcy = m.PLANET_C
    return path.transform(s, 0, 0, s, cx - pcx * s, cy - pcy * s)


def wordmark(font, x, y, size, stacked, anchor="start"):
    """Outlined 'Sirens' and 'SEED' as pathops paths, with their combined width and height."""
    import textpath as tp
    fpath, axes = FONTS[font]
    fpath = str(pathlib.Path(__file__).resolve().parent / "fonts" / fpath)
    if stacked:
        _, w1 = tp.text_path(fpath, "Sirens", size, axes=axes)
        _, w2 = tp.text_path(fpath, "SEED", size, tracking=0.06, axes=axes)
        width = max(w1, w2)
        x0 = x - width / 2 if anchor == "middle" else x
        d1, _ = tp.text_path(fpath, "Sirens", size, x0, y, axes=axes)
        d2, _ = tp.text_path(fpath, "SEED", size, x0, y + size * 0.98, tracking=0.06, axes=axes)
        return P(d1), P(d2), width
    _, w1 = tp.text_path(fpath, "Sirens", size, axes=axes)
    _, w2 = tp.text_path(fpath, "SEED", size, tracking=0.06, axes=axes)
    gap = size * 0.28
    width = w1 + gap + w2
    x0 = x - width / 2 if anchor == "middle" else x
    d1, _ = tp.text_path(fpath, "Sirens", size, x0, y, axes=axes)
    d2, _ = tp.text_path(fpath, "SEED", size, x0 + w1 + gap, y, tracking=0.06, axes=axes)
    return P(d1), P(d2), width


def tint(hexv, amount):
    """A slot mixed toward white, amount 0..1 of the slot."""
    rgb = [int(hexv[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join(f"{round(c * amount + 255 * (1 - amount)):02X}" for c in rgb)


def scene(W, H, cx, cy, s, w=BOLD, text=None, rings=(2.5, 1.7), variant="dark"):
    """Banner layers: the field's rings centred on the mark, the mark, then the wordmark."""
    v = VARIANTS[variant]
    rp = m.PLANET_R * s
    ground, outer, inner = v["ground"]
    if variant == "light":
        outer, inner = tint(m.NAVY, 0.05), tint(m.NAVY, 0.09)
    layers = [(ground, rounded_rect(0, 0, W, H, 0.001)),
              (outer, circle(cx, cy, rp * rings[0])),
              (inner, circle(cx, cy, rp * rings[1]))]
    pcx, pcy = m.PLANET_C
    xf = (s, 0, 0, s, cx - pcx * s, cy - pcy * s)
    layers += [(c, p.transform(*xf)) for c, p in variant_layers(variant)]
    if text:
        a, b, _ = text
        layers += [(v["words"][0], a), (v["words"][1], b)]
    clip = rounded_rect(0, 0, W, H, 0.001)
    return [(c, p if i == 0 else inter(p, clip)) for i, (c, p) in enumerate(layers)]


def export(name, layers, W, H, title, scales=(1, 2), jpg=False):
    svg = write_svg(name, layers, (0, 0, W, H), title, flat=False)
    for k in scales:
        suffix = "" if k == 1 else f"@{k}x"
        png = ROOT / pathlib.Path(name).parent / "png" / f"{pathlib.Path(name).stem}{suffix}.png"
        render_png(svg, png, int(W * k))
        if jpg:
            subprocess.run(["magick", str(png), "-quality", "92", str(png.with_suffix(".jpg"))], check=True)
    return svg


def banner(font=None):
    """The emblem left, the wordmark after its right edge. The emblem is wider to the right of
    its planet than the one-line mark was, so the text starts from its measured edge (COI-3893)."""
    font = font or WORDMARK_FONT
    outs = {}
    x0, _, x1, _ = union(ring(), planet(), crescent(), spiral()).bounds
    left, right = m.PLANET_C[0] - x0, x1 - m.PLANET_C[0]
    W, H = 1280, 640
    s = 0.72
    cx = 70 + left * s
    tx = cx + right * s + 50
    room = W - tx - 60
    text = wordmark(font, tx, 300, 150, stacked=True)
    if text[2] > room:
        text = wordmark(font, tx, 300, 150 * room / text[2], stacked=True)
    for v in VARIANTS:
        outs[f"banner-{v}"] = export(f"banner/sirens-seed-banner-{v}.svg", scene(W, H, cx, 330, s, text=text, variant=v),
                                     W, H, "Sirens SEED")
        outs[f"banner-no-wordmark-{v}"] = export(f"banner/sirens-seed-banner-no-wordmark-{v}.svg",
                                                 scene(W, H, W / 2 - (right - left) * 0.45, 330, 0.9, variant=v), W, H,
                                                 "Sirens SEED")
    W, H = 1500, 500
    s = 0.66
    cx = 70 + left * s
    tx = cx + right * s + 50
    room = W - tx - 70
    text = wordmark(font, tx, 290, 120, stacked=False)
    if text[2] > room:
        text = wordmark(font, tx, 290, 120 * room / text[2], stacked=False)
    for v in VARIANTS:
        outs[f"header-{v}"] = export(f"banner/sirens-seed-header-{v}.svg", scene(W, H, cx, 262, s, text=text, variant=v),
                                     W, H, "Sirens SEED")
        outs[f"header-no-wordmark-{v}"] = export(f"banner/sirens-seed-header-no-wordmark-{v}.svg",
                                                 scene(W, H, W / 2 - (right - left) * 0.38, 262, 0.76, variant=v), W, H,
                                                 "Sirens SEED")
    for stale in ("banner", "banner-no-wordmark", "header", "header-no-wordmark"):
        (ROOT / "banner" / f"sirens-seed-{stale}.svg").unlink(missing_ok=True)
        for k in ("", "@2x"):
            (ROOT / "banner" / "png" / f"sirens-seed-{stale}{k}.png").unlink(missing_ok=True)
    return outs


# Each aspect ratio is its own layout, drawn once as an SVG at its first size and rendered
# to every size that shares the ratio, so nothing is stretched or letterboxed (COI-4089).
DESKTOP = {"16x9": ((1920, 1080), (2560, 1440), (3840, 2160)),
           "16x10": ((1920, 1200), (2560, 1600)),
           "21x9": ((3440, 1440),)}


def desktop_scene(W, H, variant, text_on, font=None):
    """The banner's composition on a W x H frame 640 high: the group centred, shrunk to leave margin."""
    x0, _, x1, _ = union(ring(), planet(), crescent(), spiral()).bounds
    left, right = m.PLANET_C[0] - x0, x1 - m.PLANET_C[0]
    if not text_on:
        z = 0.8
        s = 0.9 * z
        # halfway between centring the emblem and the rings, which sit on the planet
        return scene(W, H, W / 2 - (right - left) * s / 4, H / 2 + 10 * z, s, variant=variant)
    font = font or WORDMARK_FONT
    width = wordmark(font, 0, 0, 150, stacked=True)[2]
    group = (left + right) * 0.72 + 50 + width
    z = min(0.8, 0.75 * W / group)
    s = 0.72 * z
    cx = (W - group * z) / 2 + left * s
    text = wordmark(font, cx + right * s + 50 * z, H / 2 - 20 * z, 150 * z, stacked=True)
    return scene(W, H, cx, H / 2 + 10 * z, s, text=text, variant=variant)


def desktop():
    """Wallpapers from the banner art, dark and light, with and without the wordmark."""
    outs = {}
    for ratio, sizes in DESKTOP.items():
        bw, bh = sizes[0]
        W, H = 640 * bw / bh, 640.0
        for v in VARIANTS:
            for text_on in (True, False):
                tag = f"{'' if text_on else 'no-wordmark-'}{v}"
                svg = write_svg(f"desktop/sirens-seed-desktop-{tag}-{ratio}.svg", desktop_scene(W, H, v, text_on),
                                (0, 0, W, H), "Sirens SEED", out_w=bw, flat=False)
                outs[svg.name] = svg
                for w, h in sizes:
                    png = ROOT / "desktop" / "png" / f"sirens-seed-desktop-{tag}-{w}x{h}.png"
                    render_png(svg, png, w, h)
                    outs[png.name] = png
    return outs


def desktop_loop():
    """The calm cut full screen at 16:9 with no text, dark, as H.264 MP4 only (COI-4089)."""
    import anim
    import calm
    frames = calm.calm_loop()
    outs = {}
    for w, h in ((1920, 1080), (3840, 2160)):
        stem = ROOT / "animation" / f"sirens-seed-desktop-loop-dark-{w}x{h}"
        for p in anim.render(frames, stem, w, fps=30, gif=False):
            outs[p.name] = p
    return outs


# Zebra TC77, 720x1280 portrait (COI-4143). Android's status bar covers the top 48 px, its
# nav buttons the bottom 96 px, so the art centres between them, not in the frame.
HANDHELD = ((720, 1280), (1440, 2560))
HANDHELD_BARS = (48.0, 96.0)
GIF_PX, GIF_FPS = (720, 1280), 12
# Wider breath, taller drift: the calm cut's own swing read as too subtle here (COI-4143).
HANDHELD_MOTION = {"breath": 0.07, "drift": 16.0}


def handheld_place(text_on, font=None):
    """Planet centre, scale, and wordmark for the 720x1280 portrait frame."""
    W, H = 720.0, 1280.0
    top, bottom = HANDHELD_BARS
    x0, _, x1, _ = union(ring(), planet(), crescent(), spiral()).bounds
    left, right = m.PLANET_C[0] - x0, x1 - m.PLANET_C[0]
    mid = (top + H - bottom) / 2
    if not text_on:
        s = 0.8
        return W / 2 - (right - left) * s / 4, mid, s, None
    font = font or WORDMARK_FONT
    s, size, gap = 0.72, 132.0, 70.0
    probe = wordmark(font, 0, 0, size, stacked=True)
    tb = union(probe[0], probe[1]).bounds
    th = tb[3] - tb[1]
    eh = m.PLANET_R * 2 * s
    y_top = mid - (eh + gap + th) / 2
    cy = y_top + eh / 2
    cx = W / 2 - (right - left) * s / 4
    text = wordmark(font, W / 2, y_top + eh + gap - tb[1], size, stacked=True, anchor="middle")
    return cx, cy, s, text


def handheld():
    """Portrait stills for the TC77 from the desktop art, dark and light, with and without the wordmark."""
    outs = {}
    W, H = 720.0, 1280.0
    for v in VARIANTS:
        for text_on in (True, False):
            tag = f"{'' if text_on else 'no-wordmark-'}{v}"
            cx, cy, s, text = handheld_place(text_on)
            svg = write_svg(f"handheld/sirens-seed-handheld-{tag}-9x16.svg", scene(W, H, cx, cy, s, text=text, variant=v),
                            (0, 0, W, H), "Sirens SEED", out_w=720, flat=False)
            outs[svg.name] = svg
            for w, h in HANDHELD:
                png = ROOT / "handheld" / "png" / f"sirens-seed-handheld-{tag}-{w}x{h}.png"
                render_png(svg, png, w, h)
                outs[png.name] = png
    return outs


def handheld_loop():
    """The calm cut on the handheld's 9:16 frame, dark, no text, placed exactly as the still is.
    MP4 at the screen's own 720x1280 only, plus a GIF small enough to send in Discord (COI-4143)."""
    import anim
    import calm
    cx, cy, s, _ = handheld_place(False)
    box = (m.PLANET_C[0] - cx / s, m.PLANET_C[1] - cy / s, 720 / s, 1280 / s)
    outs = {}
    stem = ROOT / "animation" / "sirens-seed-handheld-loop-dark-720x1280"
    for p in anim.render(calm.calm_loop(box=box, **HANDHELD_MOTION), stem, 720, fps=30, gif=False):
        outs[p.name] = p
    gif_stem = ROOT / "animation" / f"sirens-seed-handheld-loop-dark-{GIF_PX[0]}x{GIF_PX[1]}"
    gif, = anim.render(calm.calm_loop(box=box, fps=GIF_FPS, **HANDHELD_MOTION), gif_stem, GIF_PX[0], fps=GIF_FPS, mp4=False,
                       gif_colors=64)
    if gif.stat().st_size >= 10_000_000:
        raise SystemExit(f"{gif.name} is {gif.stat().st_size} bytes, over Discord's 10 MB upload cap")
    outs[gif.name] = gif
    return outs



def emoji():
    """Every emoji at 128x128. Discord caps each at 256 KiB, checked here."""
    import anim
    import emoji as e
    outs = {}
    d = ROOT / "discord" / "emoji"
    d.mkdir(parents=True, exist_ok=True)
    for name, fn in e.STATIC.items():
        svg = d / f"{name}.svg"
        svg.write_text(fn())
        render_png(svg, d / f"{name}.png", 128, 128)
        outs[name] = d / f"{name}.png"
    for name, (fn, fps) in e.ANIMATED.items():
        gif, = anim.render(fn(), d / name, 128, fps=fps, mp4=False, gif_colors=64)
        outs[name] = gif
    for name, path in outs.items():
        size = path.stat().st_size
        if size >= 256 * 1024:
            raise SystemExit(f"{path.name} is {size} bytes, over Discord's 256 KiB emoji cap")
    return outs



def discord():
    """Role icons, sized to Discord's limits. The server keeps its Sirens icon and splash."""
    outs = {}
    roles = ROOT / "discord" / "role-icons"
    roles.mkdir(parents=True, exist_ok=True)
    for name in ("planet", "society-flag"):
        if name == "planet":
            layers, box = icon_layers(BOLD, bleed=False)
            svg = write_svg("discord/role-icons/planet.svg", layers, box, "Sirens SEED", out_w=64)
        else:
            fl, fb = circle_crop_layers()
            svg = write_svg("discord/role-icons/society-flag.svg", fl, fb, "Sirens SEED society flag", out_w=64)
        png = roles / f"{name}.png"
        render_png(svg, png, 64, 64)
        if png.stat().st_size > 256 * 1024:
            raise SystemExit(f"{png.name} is over Discord's 256 KB role icon cap")
        outs[f"role-{name}"] = png
    return outs


def animation():
    """The orbit loop, as GIF and MP4."""
    import anim
    import hype
    outs = {}
    frames = hype.hype_loop(BOLD, seconds=3.2, fps=30, laps=2)
    for p in anim.render(frames, ROOT / "animation" / "sirens-seed-loop", 720, fps=30, gif_colors=128):
        outs[p.name] = p
    return outs


def stickers():
    """The Discord sticker duo at 320x320 APNG, checked against Discord's 512 KiB and 5 s caps."""
    import io

    from PIL import Image

    import apng
    import sticker
    import wave

    def raster(svg):
        png = subprocess.run(["rsvg-convert", "-w", "320", "-h", "320"], input=svg.encode(),
                             capture_output=True, check=True).stdout
        return Image.open(io.BytesIO(png)).convert("RGBA")

    d = ROOT / "discord" / "stickers"
    d.mkdir(parents=True, exist_ok=True)
    for old in d.glob("*.png"):
        old.unlink()
    jobs = {"seed_shimmer": (sticker.frames(fps=20), 20), "sirens_wave": (wave.frames(fps=20), 20)}
    outs = {}
    for name, (svgs, fps) in jobs.items():
        if len(svgs) / fps > 5:
            raise SystemExit(f"{name} runs {len(svgs) / fps:.1f}s, over Discord's 5 second sticker cap")
        png = d / f"{name}.png"
        size = apng.write([raster(s) for s in svgs], png, fps=fps)
        if size > 512 * 1024:
            raise SystemExit(f"{png.name} is {size} bytes, over Discord's 512 KiB sticker cap")
        outs[name] = png
    return outs


CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"


def guide():
    """The clinic ingredient sheet: HTML from guide/clinic-ingredients.tsv, then a 2000px PNG."""
    import tempfile

    import clinic

    d = ROOT / "guide"
    page = d / "clinic-ingredients.html"
    page.write_text(clinic.sheet(d / "clinic-ingredients.tsv"))
    png = d / "clinic-ingredients.png"
    with tempfile.TemporaryDirectory() as tmp:
        raw = pathlib.Path(tmp) / "raw.png"
        subprocess.run([CHROME, "--headless=new", "--hide-scrollbars", "--force-device-scale-factor=1",
                        "--window-size=2000,3200", "--virtual-time-budget=8000", f"--screenshot={raw}",
                        page.as_uri()], check=True, capture_output=True)
        # trim the white below the sheet; 256 flat colours keep the file small
        subprocess.run(["magick", str(raw), "-background", "white", "-trim", "+repage", "-strip", "+dither",
                        "-colors", "256", str(png)], check=True)
    return {"clinic-ingredients.html": page, "clinic-ingredients.png": png}


if __name__ == "__main__":
    stages = sys.argv[1:] or ["logo"]
    for stage in stages:
        result = globals()[stage]()
        for k, v in (result or {}).items():
            print(f"{stage}: {k} -> {v.relative_to(ROOT)}")
