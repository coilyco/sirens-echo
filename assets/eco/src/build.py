"""Build the Sirens Eco brand pack: the crozier mark, its lockups, the banners and the Discord set.

Run with `just eco-assets`. Every raster comes from an SVG written here. The wordmark is
outlined through the SEED pack's textpath.py and its Chakra Petch, so nothing depends on an
installed font. Stages: logo, banner, discord. No stage argument builds all three.

logo/ holds the mark for dark and light grounds (PNG 512, 1024, 2048) and the lockup
(PNG 1200, 2400). banner/ holds deep, sonar and horizon at every SIZES entry, as SVG,
PNG, JPG and GIF. The SVG draws itself and stops under reduced motion. discord/ holds
eco_fern, eco_unfurl and the fern role icon, each under Discord's 256 KiB cap.
"""
import json
import math
import pathlib
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
SEED_SRC = ROOT.parent / "seed" / "src"
sys.path.insert(0, str(SEED_SRC))
import textpath  # noqa: E402

FONT = str(SEED_SRC / "fonts" / "ChakraPetch-Bold.ttf")
PAL = json.loads((ROOT / "palette.json").read_text())["slots"]
WORDS = "Sirens Eco"
TITLE = "Sirens Eco"
SIZES = [(960, 540), (1280, 640), (1920, 1080), (2560, 1280), (3840, 2160)]
TREATMENTS = ("deep", "sonar", "horizon")
FPS = 12

VARIANTS = {
    "dark": {"stroke": PAL["green"], "leaf": (PAL["violet"], PAL["teal"]),
             "words": (PAL["green"], PAL["teal"]), "ground": PAL["deepest"]},
    "light": {"stroke": PAL["green-on-light"], "leaf": (PAL["violet"], PAL["teal-on-light"]),
              "words": (PAL["green-on-light"], PAL["teal-on-light"]),
              "ground": "#FFFFFF"},
}


def f(v):
    return f"{v:.2f}".rstrip("0").rstrip(".")


# -- the mark, in a 100 unit box

STROKE_W = 14.0


def _bez(p0, p1, p2, p3, n=48):
    out = []
    for i in range(n + 1):
        t = i / n
        out.append(tuple((1 - t) ** 3 * a + 3 * (1 - t) ** 2 * t * b + 3 * (1 - t) * t * t * c + t ** 3 * d
                         for a, b, c, d in zip(p0, p1, p2, p3)))
    return out


def _spiral(cx, cy, r0, r1, a0, a1, n=160):
    pts = []
    for i in range(n + 1):
        k = i / n
        r, a = r0 + (r1 - r0) * k, math.radians(a0 + (a1 - a0) * k)
        pts.append((cx + r * math.cos(a), cy + r * math.sin(a)))
    return pts


def _raw_mark():
    """The stem rises in a soft S and unfurls clockwise into the coil; the leaf leaves the stem low."""
    spiral_c = (54.0, 38.0)
    stem = _bez((62, 94), (62, 72), (26, 66), (26, 38))
    coil = _spiral(*spiral_c, 28.0, 9.5, 180, 555)
    line = stem + coil[1:]
    base, tip = (52.0, 81.0), (93.0, 61.0)
    return line, base, tip


def _leaf_d(base, tip, belly=16.0, back=5.5):
    """An almond from base to tip, fuller on its upper side, as two cubics."""
    (x0, y0), (x1, y1) = base, tip
    dx, dy = x1 - x0, y1 - y0
    length = math.hypot(dx, dy)
    nx, ny = dy / length, -dx / length  # the upper normal
    def at(k, off):
        return (x0 + dx * k + nx * off, y0 + dy * k + ny * off)
    a1, a2 = at(0.22, belly), at(0.72, belly * 0.9)
    b1, b2 = at(0.72, -back), at(0.25, -back * 1.1)
    return (f"M{f(x0)} {f(y0)} C{f(a1[0])} {f(a1[1])} {f(a2[0])} {f(a2[1])} {f(x1)} {f(y1)} "
            f"C{f(b1[0])} {f(b1[1])} {f(b2[0])} {f(b2[1])} {f(x0)} {f(y0)}Z"), (nx, ny)


def mark_geometry():
    """The mark re-centred in its 100 box, with its visual bounds."""
    line, base, tip = _raw_mark()
    _, (nx, ny) = _leaf_d(base, tip)
    h = STROKE_W / 2
    xs = [p[0] for p in line] + [base[0], tip[0] + 1, base[0] + nx * 16]
    ys = [p[1] for p in line] + [base[1], tip[1], base[1] + ny * 16]
    x0, x1 = min(p[0] for p in line) - h, max(max(p[0] for p in line) + h, max(xs))
    y0, y1 = min(p[1] for p in line) - h, max(max(p[1] for p in line) + h, max(ys))
    ox, oy = 50 - (x0 + x1) / 2, 50 - (y0 + y1) / 2
    mv = lambda p: (p[0] + ox, p[1] + oy)  # noqa: E731
    line = [mv(p) for p in line]
    base, tip = mv(base), mv(tip)
    length = sum(math.dist(a, b) for a, b in zip(line, line[1:]))
    return {"line": line, "length": length, "base": base, "tip": tip,
            "box": (x0 + ox, y0 + oy, x1 - x0, y1 - y0)}


GEO = mark_geometry()


def line_d(pts):
    return "M" + " L".join(f"{f(x)} {f(y)}" for x, y in pts)


def mark_svg(variant, ids, draw=1.0, grow=1.0, animated=False, glow=False):
    """The mark's elements in its 100 box. draw and grow are 0..1 for baked frames."""
    v = VARIANTS[variant]
    g = GEO
    leaf, _ = _leaf_d(g["base"], g["tip"])
    (lx0, ly0), (lx1, ly1) = g["base"], g["tip"]
    leaf_grad = (f'<linearGradient id="{ids}leaf" gradientUnits="userSpaceOnUse" x1="{f(lx0)}" y1="{f(ly0)}" '
                 f'x2="{f(lx1)}" y2="{f(ly1)}"><stop offset="0" stop-color="{v["leaf"][0]}"/>'
                 f'<stop offset="1" stop-color="{v["leaf"][1]}"/></linearGradient>')
    defs = leaf_grad
    if glow:
        defs += (f'<filter id="{ids}glow" x="-.4" y="-.4" width="1.8" height="1.8"><feDropShadow dx="0" dy="0" '
                 f'stdDeviation="3" flood-color="{v["stroke"]}" flood-opacity=".28"/></filter>')
    L = g["length"]
    if animated:
        stroke_attr = f'class="e-line" pathLength="1"'
        leaf_attr = f'class="e-leaf" style="transform-origin:{f(lx0)}px {f(ly0)}px"'
    else:
        dash = "" if draw >= 1 else f' stroke-dasharray="{f(L * draw)} {f(L + 1)}"'
        stroke_attr = dash.strip() + (' opacity="0"' if draw <= 0 else "")
        s = grow
        leaf_attr = (f'transform="translate({f(lx0)} {f(ly0)}) scale({f(s)}) translate({f(-lx0)} {f(-ly0)})"'
                     if s < 1 or s > 1 else "")
        if s <= 0:
            leaf_attr = 'opacity="0"'
    filt = f' filter="url(#{ids}glow)"' if glow else ""
    # The Sirens ring carries a translucent body. The coil narrows as it turns, so a body
    # disc shows between stem and coil as a smudge, and the mark goes without one.
    parts = (f'<g{filt}><path {leaf_attr} d="{leaf}" fill="url(#{ids}leaf)"/>'
             f'<path {stroke_attr} d="{line_d(g["line"])}" fill="none" stroke="{v["stroke"]}" '
             f'stroke-width="{f(STROKE_W)}" stroke-linecap="round" stroke-linejoin="round"/></g>')
    return defs, parts


# -- the wordmark

def wordmark(x, baseline, size):
    d, w = textpath.text_path(FONT, WORDS, size, x, baseline)
    return d, w


def words_width(size):
    return textpath.text_path(FONT, WORDS, size)[1]


# -- files and rasters

def write(rel, text):
    p = ROOT / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text)
    return p


def png(svg, out, w, h=None):
    out.parent.mkdir(parents=True, exist_ok=True)
    cmd = ["rsvg-convert", "-w", str(w)] + (["-h", str(h)] if h else []) + [str(svg), "-o", str(out)]
    subprocess.run(cmd, check=True)
    return out


def svg_doc(vb, w, h, label, body, style=""):
    st = f"<style><![CDATA[{style}]]></style>" if style else ""
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{vb}" width="{f(w)}" height="{f(h)}" role="img" '
            f'aria-label="{label}"><title>{TITLE}</title>{st}{body}</svg>\n')


# -- logo stage

def logo():
    outs = []
    bx, by, bw, bh = GEO["box"]
    pad = 4
    vb = f"{f(bx - pad)} {f(by - pad)} {f(bw + 2 * pad)} {f(bh + 2 * pad)}"
    for variant in ("dark", "light"):
        defs, parts = mark_svg(variant, "m")
        label = f"Sirens Eco mark, a fern crozier unfurling, for {variant} grounds"
        svg = write(f"logo/sirens-eco-mark-{variant}.svg",
                    svg_doc(vb, 512, 512 * (bh + 2 * pad) / (bw + 2 * pad), label, f"<defs>{defs}</defs>{parts}"))
        for size in (512, 1024, 2048):
            outs.append(png(svg, ROOT / "logo" / "png" / f"sirens-eco-mark-{variant}-{size}.png", size))
        outs.append(lockup(variant))
    return outs


def lockup(variant):
    """Mark, then 'Sirens Eco', on a transparent ground. The mark is 2.9 cap heights tall."""
    v = VARIANTS[variant]
    size = 100.0
    s = 2.9 * size * 0.7 / GEO["box"][3]
    bx, by, bw, bh = GEO["box"]
    mw, mh = bw * s, bh * s
    gap = 0.42 * size
    tw = words_width(size)
    pad = 0.3 * size
    W, H = pad + mw + gap + tw + pad, mh + 2 * pad
    mx, my = pad - bx * s, pad - by * s
    baseline = pad + mh / 2 + 0.35 * size
    tx = pad + mw + gap
    d, _ = wordmark(tx, baseline, size)
    defs, parts = mark_svg(variant, "m")
    body = (f'<defs>{defs}<linearGradient id="w" gradientUnits="userSpaceOnUse" x1="{f(tx)}" y1="0" x2="{f(tx + tw)}" y2="0">'
            f'<stop offset="0" stop-color="{v["words"][0]}"/><stop offset="1" stop-color="{v["words"][1]}"/></linearGradient></defs>'
            f'<g transform="translate({f(mx)} {f(my)}) scale({f(s)})">{parts}</g><path d="{d}" fill="url(#w)"/>')
    label = f"Sirens Eco lockup for {variant} grounds"
    svg = write(f"logo/sirens-eco-lockup-{variant}.svg", svg_doc(f"0 0 {f(W)} {f(H)}", W, H, label, body))
    png(svg, ROOT / "logo" / "png" / f"sirens-eco-lockup-{variant}.png", 1200)
    return png(svg, ROOT / "logo" / "png" / f"sirens-eco-lockup-{variant}@2x.png", 2400)


# -- banner stage

# Timeline in seconds: the coil draws, the leaf opens, a band crosses the name.
T_DRAW, T_LEAF, T_SWEEP, T_HOLD = 1.3, 0.45, 0.9, 2.2
LOOP = 4.0


def _ease(k):
    k = min(max(k, 0.0), 1.0)
    return k * k * (3 - 2 * k)


def _grow(k):
    """0 to 1 with a small overshoot, like the Sirens eye."""
    if k <= 0:
        return 0.0
    if k >= 1:
        return 1.0
    return 1.08 * _ease(k / 0.8) if k < 0.8 else 1.08 - 0.08 * _ease((k - 0.8) / 0.2)


def frame_state(t):
    draw = _ease(t / T_DRAW)
    grow = _grow((t - T_DRAW + 0.1) / T_LEAF)
    sweep = (t - T_DRAW - T_LEAF) / T_SWEEP
    return draw, grow, sweep


def layout(W, H, kind):
    """Centre mark and name as one group. Sonar's disc takes the mark's place in that group."""
    fs = 0.08 * W
    s = 2.9 * fs * 0.7 / GEO["box"][3] * 1.05
    bx, by, bw, bh = GEO["box"]
    mw, mh = bw * s, bh * s
    disc = max(mw, mh) * 0.78
    foot = 2 * disc * 1.04 if kind == "sonar" else mw
    gap = 0.45 * fs
    tw = words_width(fs)
    x0 = (W - (foot + gap + tw)) / 2
    cy = H / 2
    return {"fs": fs, "s": s, "mcx": x0 + foot / 2, "mcy": cy, "mw": mw, "mh": mh, "disc": disc,
            "tx": x0 + foot + gap, "tw": tw, "base": cy + 0.35 * fs}


def _rng(seed):
    x = seed
    while True:
        x = (x * 1103515245 + 12345) & 0x7FFFFFFF
        yield x / 0x7FFFFFFF


def background(kind, W, H, lay):
    P = PAL
    u = W / 1280
    if kind == "deep":
        defs = (f'<linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#24685E"/>'
                f'<stop offset=".28" stop-color="#153A4A"/><stop offset=".62" stop-color="#1A1745"/>'
                f'<stop offset="1" stop-color="{P["night"]}"/></linearGradient>'
                f'<linearGradient id="shaft" x1="0" x2="1"><stop offset="0" stop-color="#fff" stop-opacity="0"/>'
                f'<stop offset=".5" stop-color="#C8FFE0" stop-opacity=".07"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>'
                f'<linearGradient id="fade" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff"/>'
                f'<stop offset=".75" stop-color="#000"/></linearGradient>'
                f'<mask id="fm" maskUnits="userSpaceOnUse" x="0" y="0" width="{W}" height="{H}"><rect width="{W}" height="{H}" fill="url(#fade)"/></mask>')
        r = _rng(7)
        shafts = "".join(
            f'<rect x="{f(W * (i / 9) + (next(r) - .5) * 60 * u)}" y="0" width="{f((70 + next(r) * 90) * u)}" height="{H}" fill="url(#shaft)"/>'
            for i in range(10))
        spores = ""
        for i in range(9):
            k = i / 8
            x = lay["mcx"] + (math.sin(i * 1.7) * 22 + (next(r) - .5) * 20) * u
            y = lay["mcy"] - lay["mh"] * 0.62 - k * (H * 0.42)
            rad = (3 + 5 * (1 - k) * next(r) + 2) * u
            spores += (f'<circle cx="{f(x)}" cy="{f(y)}" r="{f(rad)}" fill="{P["green"]}" '
                       f'fill-opacity="{f(.10 + .25 * (1 - k))}"/>')
        return defs, (f'<rect width="{W}" height="{H}" fill="url(#bg)"/><g mask="url(#fm)">{shafts}</g>{spores}')
    if kind == "sonar":
        R = lay["disc"]
        cx, cy = lay["mcx"], lay["mcy"]
        horizon = cy + R * 0.36
        defs = (f'<radialGradient id="glow" gradientUnits="userSpaceOnUse" cx="{f(cx)}" cy="{f(cy)}" r="{f(R * 2.4)}">'
                f'<stop offset="0" stop-color="#2B2A6E" stop-opacity=".9"/><stop offset="1" stop-color="{P["night"]}" stop-opacity="0"/></radialGradient>'
                f'<radialGradient id="corner" cx="100%" cy="100%" r="70%"><stop offset="0" stop-color="#1F1150"/>'
                f'<stop offset="1" stop-color="{P["night"]}" stop-opacity="0"/></radialGradient>'
                f'<linearGradient id="land" gradientUnits="userSpaceOnUse" x1="0" y1="{f(horizon)}" x2="0" y2="{f(cy + R)}">'
                f'<stop offset="0" stop-color="{P["green"]}" stop-opacity=".42"/><stop offset=".55" stop-color="{P["teal"]}" stop-opacity=".35"/>'
                f'<stop offset="1" stop-color="{P["violet"]}" stop-opacity=".75"/></linearGradient>'
                f'<clipPath id="disc"><circle cx="{f(cx)}" cy="{f(cy)}" r="{f(R)}"/></clipPath>')
        rings = "".join(f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(R * (1.38 + 0.62 * i))}" fill="none" stroke="{P["teal"]}" '
                        f'stroke-opacity="{f(.22 - .012 * i)}" stroke-width="{f(1.3 * u)}"/>' for i in range(14))
        return defs, (f'<rect width="{W}" height="{H}" fill="{P["night"]}"/><rect width="{W}" height="{H}" fill="url(#corner)"/>'
                      f'<rect width="{W}" height="{H}" fill="url(#glow)"/>{rings}'
                      f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(R)}" fill="#07060F"/>'
                      f'<rect x="0" y="{f(horizon)}" width="{W}" height="{f(H - horizon)}" fill="url(#land)" clip-path="url(#disc)"/>'
                      f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(R)}" fill="none" stroke="{P["green"]}" stroke-width="{f(R * 0.075)}"/>')
    # horizon
    hy = H * 0.578
    defs = (f'<linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{P["night"]}"/>'
            f'<stop offset="1" stop-color="{P["dusk"]}"/></linearGradient>'
            f'<radialGradient id="haze" cx="50%" cy="100%" r="60%"><stop offset="0" stop-color="{P["green"]}" stop-opacity=".14"/>'
            f'<stop offset="1" stop-color="{P["green"]}" stop-opacity="0"/></radialGradient>'
            f'<linearGradient id="land" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{P["green"]}" stop-opacity=".40"/>'
            f'<stop offset=".45" stop-color="{P["teal"]}" stop-opacity=".30"/><stop offset="1" stop-color="{P["sea"]}" stop-opacity=".9"/></linearGradient>')
    r = _rng(11)
    lines = ""
    for i in range(5):
        y = hy + (H - hy) * (0.19 + 0.17 * i)
        x = W * (0.05 + 0.15 * next(r))
        w = W * (0.45 + 0.4 * next(r))
        lines += (f'<rect x="{f(x)}" y="{f(y)}" width="{f(min(w, W * .95 - x))}" height="{f(1.92 * u)}" rx="1" fill="#fff" '
                  f'opacity="{f(.085 - .015 * i)}"/>')
    return defs, (f'<rect width="{W}" height="{H}" fill="{P["night"]}"/><rect width="{W}" height="{f(hy)}" fill="url(#sky)"/>'
                  f'<rect x="{f(-W * .1)}" y="{f(hy - H * .35)}" width="{f(W * 1.2)}" height="{f(H * .35)}" fill="url(#haze)"/>'
                  f'<rect y="{f(hy)}" width="{W}" height="{f(H - hy)}" fill="url(#land)"/>{lines}')


def banner_svg(kind, W, H, t=None):
    """t None writes the animated master. A number bakes that moment for a GIF frame."""
    lay = layout(W, H, kind)
    bdefs, bg = background(kind, W, H, lay)
    v = VARIANTS["dark"]
    fs, tx, tw, base = lay["fs"], lay["tx"], lay["tw"], lay["base"]
    d, _ = wordmark(tx, base, fs)
    top, hgt = base - fs * 0.82, fs * 1.04
    band_w = fs * 0.9
    sweep_from, sweep_to = tx - band_w, tx + tw + band_w
    defs = (bdefs + f'<linearGradient id="wg" gradientUnits="userSpaceOnUse" x1="{f(tx)}" y1="0" x2="{f(tx + tw)}" y2="0">'
            f'<stop offset="0" stop-color="{v["words"][0]}"/><stop offset="1" stop-color="{v["words"][1]}"/></linearGradient>'
            f'<linearGradient id="band" x1="0" x2="1"><stop offset="0" stop-color="#fff" stop-opacity="0"/>'
            f'<stop offset=".5" stop-color="#fff" stop-opacity=".85"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>'
            f'<clipPath id="letters"><path d="{d}"/></clipPath>'
            f'<filter id="halo" x="-.2" y="-.6" width="1.4" height="2.2"><feGaussianBlur stdDeviation="{f(fs * .35)}"/></filter>')
    style = ""
    if t is None:
        mdefs, mparts = mark_svg("dark", "m", animated=True, glow=True)

        d0 = T_DRAW / (T_DRAW + T_LEAF)
        intro = T_DRAW + T_LEAF
        style = (
            "@keyframes e-draw{0%{stroke-dasharray:1 1.05;stroke-dashoffset:1}100%{stroke-dasharray:1 1.05;stroke-dashoffset:0}}"
            "@keyframes e-leaf{0%,{a}%{transform:scale(0)}{b}%{transform:scale(1.08)}100%{transform:scale(1)}}"
            .replace("{a}", f"{d0 * 100 - 6:.1f}").replace("{b}", f"{(d0 + (1 - d0) * .8) * 100:.1f}")
            + f"@keyframes e-sweep{{0%{{transform:translateX(0)}}{T_SWEEP / LOOP * 100:.1f}%,100%{{transform:translateX({f(sweep_to - sweep_from)}px)}}}}"
            + f".e-line{{animation:e-draw {T_DRAW}s cubic-bezier(.45,0,.55,1) both}}"
            + f".e-leaf{{animation:e-leaf {intro}s linear both}}"
            + f".e-band{{transform:translateX({f(sweep_to - sweep_from)}px);animation:e-sweep {LOOP}s linear {intro}s infinite}}"
            + "@media (prefers-reduced-motion:reduce){*{animation:none!important}}")
        band = (f'<g class="e-band"><rect x="{f(sweep_from - band_w / 2)}" y="{f(top)}" width="{f(band_w)}" height="{f(hgt)}" '
                f'fill="url(#band)" transform="translate(0 {f(base)}) skewX(-18) translate(0 {f(-base)})"/></g>')
    else:
        draw, grow, sweep = frame_state(t)
        mdefs, mparts = mark_svg("dark", "m", draw=draw, grow=grow, glow=True)
        band = ""
        if 0 < sweep < 1:
            bx = sweep_from + (sweep_to - sweep_from) * sweep
            band = (f'<rect x="{f(bx - band_w / 2)}" y="{f(top)}" width="{f(band_w)}" height="{f(hgt)}" fill="url(#band)" '
                    f'transform="translate(0 {f(base)}) skewX(-18) translate(0 {f(-base)})"/>')
    s = lay["s"] * (0.86 if kind == "sonar" else 1)
    bx, by, bw, bh = GEO["box"]
    mx, my = lay["mcx"] - (bx + bw / 2) * s, lay["mcy"] - (by + bh / 2) * s
    label = "Sirens Eco: a fern crozier unfurls beside the name Sirens Eco"
    body_svg = (f"<defs>{defs}{mdefs}</defs>{bg}"
                f'<path d="{d}" fill="{PAL["night"]}" opacity=".8" filter="url(#halo)"/>'
                f'<path d="{d}" fill="url(#wg)"/><g clip-path="url(#letters)">{band}</g>'
                f'<g transform="translate({f(mx)} {f(my)}) scale({f(s)})">{mparts}</g>')
    return svg_doc(f"0 0 {W} {H}", W, H, label, body_svg, style)


def gif(kind, W, H, sizes, outdir):
    """Bake frames at the largest size of an aspect, then scale each GIF down from them."""
    tmp = pathlib.Path(tempfile.mkdtemp(prefix=f"eco-{kind}-"))
    outdir.mkdir(parents=True, exist_ok=True)
    n_anim = int((T_DRAW + T_LEAF + T_SWEEP) * FPS) + 1
    frames = []
    for i in range(n_anim):
        svg = tmp / f"f{i:03d}.svg"
        svg.write_text(banner_svg(kind, W, H, t=i / FPS))
        frames.append(png(svg, tmp / f"f{i:03d}.png", W, H))
    # A held last frame, as a list of repeats so one ffmpeg concat carries the timing.
    lst = tmp / "list.txt"
    lst.write_text("".join(f"file '{p}'\nduration {1 / FPS:.4f}\n" for p in frames)
                   + f"file '{frames[-1]}'\nduration {T_HOLD}\nfile '{frames[-1]}'\n")
    outs = []
    for (w, h) in sizes:
        out = outdir / f"sirens-eco-banner-{kind}-{w}x{h}.gif"
        vf = (f"scale={w}:{h}:flags=lanczos,split[a][b];[a]palettegen=stats_mode=full:max_colors=256[p];"
              f"[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle")
        subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", str(lst),
                        "-filter_complex", vf, "-loop", "0", str(out)], check=True)
        outs.append(out)
    shutil.rmtree(tmp)
    return outs


def banner():
    outs = []
    d = ROOT / "banner"
    for kind in TREATMENTS:
        for (W, H) in SIZES:
            name = f"sirens-eco-banner-{kind}-{W}x{H}"
            svg = write(f"banner/{name}.svg", banner_svg(kind, W, H))
            still = ROOT / "banner" / "png" / f"{name}.png"
            # rsvg ignores CSS animation, so the still is the end state.
            png(svg, still, W, H)
            jpg = ROOT / "banner" / "jpg" / f"{name}.jpg"
            jpg.parent.mkdir(parents=True, exist_ok=True)
            subprocess.run(["magick", str(still), "-quality", "92", str(jpg)], check=True)
            outs += [svg, still, jpg]
        wide = [s for s in SIZES if s[0] / s[1] > 1.9]
        tv = [s for s in SIZES if s[0] / s[1] <= 1.9]
        outs += gif(kind, *max(wide), wide, d / "gif")
        outs += gif(kind, *max(tv), tv, d / "gif")
    return outs


# -- discord stage

def disc_icon(rel, out_w, label, pad=0.16):
    """The mark on a deepest disc, the way the SEED emoji and role icons sit."""
    bx, by, bw, bh = GEO["box"]
    side = max(bw, bh)
    r = side * (0.5 + pad)
    cx, cy = bx + bw / 2, by + bh / 2
    defs, parts = mark_svg("dark", "m")
    body = (f'<defs>{defs}</defs><circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r)}" fill="{PAL["deepest"]}"/>{parts}')
    return write(rel, svg_doc(f"{f(cx - r)} {f(cy - r)} {f(2 * r)} {f(2 * r)}", out_w, out_w, label, body))


def discord():
    outs = []
    emo = ROOT / "discord" / "emoji"
    svg = disc_icon("discord/emoji/eco_fern.svg", 128, "Sirens Eco fern")
    outs.append(png(svg, emo / "eco_fern.png", 128, 128))
    # The unfurl as an animated emoji: frames baked like the banner GIFs.
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="eco-emoji-"))
    bx, by, bw, bh = GEO["box"]
    r = max(bw, bh) * 0.66
    cx, cy = bx + bw / 2, by + bh / 2
    n = int((T_DRAW + T_LEAF) * FPS) + 1
    frames = []
    for i in range(n):
        dr, gr, _ = frame_state(i / FPS)
        defs, parts = mark_svg("dark", "m", draw=dr, grow=gr)
        body = f'<defs>{defs}</defs><circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r)}" fill="{PAL["deepest"]}"/>{parts}'
        p = tmp / f"f{i:03d}.svg"
        p.write_text(svg_doc(f"{f(cx - r)} {f(cy - r)} {f(2 * r)} {f(2 * r)}", 128, 128, "Sirens Eco unfurl", body))
        frames.append(png(p, tmp / f"f{i:03d}.png", 128, 128))
    lst = tmp / "list.txt"
    lst.write_text("".join(f"file '{p}'\nduration {1 / FPS:.4f}\n" for p in frames)
                   + f"file '{frames[-1]}'\nduration 2.5\nfile '{frames[-1]}'\n")
    gif_out = emo / "eco_unfurl.gif"
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", str(lst),
                    "-filter_complex", "split[a][b];[a]palettegen=max_colors=64:reserve_transparent=1[p];[b][p]paletteuse",
                    "-loop", "0", str(gif_out)], check=True)
    shutil.rmtree(tmp)
    outs.append(gif_out)
    role = disc_icon("discord/role-icons/fern.svg", 64, "Sirens Eco", pad=0.1)
    outs.append(png(role, ROOT / "discord" / "role-icons" / "fern.png", 64, 64))
    for p in outs:
        cap = 256 * 1024
        if p.stat().st_size >= cap:
            raise SystemExit(f"{p.name} is {p.stat().st_size} bytes, over Discord's 256 KiB cap")
    return outs


STAGES = {"logo": logo, "banner": banner, "discord": discord}

if __name__ == "__main__":
    for name in sys.argv[1:] or list(STAGES):
        for out in STAGES[name]():
            print(out.relative_to(ROOT))
