"""Frame-by-frame SVG animation of the one-line mark, rasterised and encoded with ffmpeg.

Each loop is a whole number of cycles of every moving part, so the last frame meets the
first. See assets/seed/README.md for what each animation is for.
"""
import math
import pathlib
import shutil
import subprocess
import tempfile

import mark as m
import oneline as o


def _length(seg):
    return sum(math.hypot(b[0] - a[0], b[1] - a[1]) for a, b in zip(seg, seg[1:]))


def _sub(seg, s0, s1):
    """The part of a polyline between arc lengths s0 and s1."""
    out, acc = [], 0.0
    for a, b in zip(seg, seg[1:]):
        L = math.hypot(b[0] - a[0], b[1] - a[1])
        if L == 0:
            continue
        lo, hi = acc, acc + L
        if hi >= s0 and lo <= s1:
            t0 = max(0.0, (s0 - lo) / L)
            t1 = min(1.0, (s1 - lo) / L)
            p0 = (a[0] + (b[0] - a[0]) * t0, a[1] + (b[1] - a[1]) * t0)
            p1 = (a[0] + (b[0] - a[0]) * t1, a[1] + (b[1] - a[1]) * t1)
            if not out:
                out.append(p0)
            out.append(p1)
        acc = hi
    return out


def moon_at(phase):
    """Moon position and whether it is in front, a full orbit per phase 0..1."""
    t = math.pi * 0.78 + 2 * math.pi * phase
    (x, y), ly = o.ellipse_pt(t)
    pc = m.PLANET_C
    behind = ly < 0 and math.hypot(x - pc[0], y - pc[1]) < 160
    return (x, y), not behind


def mark_elems(w, draw=None, moon_phase=0.0, moon=True, uid="p", moon_scale=1.0):
    """The mark as stroked SVG: moon-behind, then the planet and line, then moon-in-front."""
    segs = o.line_paths(o.best_join(), 0.8)
    attrs = f'fill="none" stroke-width="{m.f(w)}" stroke-linecap="round" stroke-linejoin="round"'
    (mx, my), front = moon_at(moon_phase)
    mr = w * 1.1 * moon_scale
    if draw is not None:
        mr *= max(0.0, min(1.0, (draw - 0.86) / 0.1))
    moon_svg = (f'<circle cx="{m.f(mx)}" cy="{m.f(my)}" r="{m.f(mr)}" fill="{m.GREEN}" '
                f'stroke="{m.P3}" stroke-width="{m.f(w / 2)}"/>') if moon and mr > 0 else ""
    pr = m.PLANET_R
    pcx, pcy = m.PLANET_C
    body = [f'<circle cx="{pcx}" cy="{pcy}" r="{pr}" fill="{m.GREEN}"/>']
    total = sum(_length(s) for s in segs)
    reveal = total * (1.0 if draw is None else draw)
    acc, drawn = 0.0, []
    for s in segs:
        L = _length(s)
        visible = _sub(s, 0, reveal - acc) if reveal < acc + L else s
        if len(visible) > 1:
            drawn.append(o.d_of(visible))
        acc += L
    body += [f'<path d="{d}" {attrs} stroke="{m.TEAL}"/>' for d in drawn]
    body.append(f'<clipPath id="{uid}"><circle cx="{pcx}" cy="{pcy}" r="{pr}"/></clipPath>'
                f'<g clip-path="url(#{uid})">' + "".join(f'<path d="{d}" {attrs} stroke="{m.NAVY}"/>' for d in drawn)
                + "</g>")
    return (moon_svg if not front else ""), "".join(body), (moon_svg if front else ""), total, segs


def frame(phase, w, ground="tile", draw=None, pulse=True, moon=True, box=None):
    """One frame as SVG. draw 0..1 reveals the line along its length, for the draw-on cut."""
    parts = []
    x0, y0, W, H = box or (60, 40, 650, 440)
    if ground == "tile":
        parts.append(f'<rect x="{x0}" y="{y0}" width="{W}" height="{H}" rx="90" fill="{m.P3}"/>')
    elif ground == "circle":
        cx, cy, r = x0 + W / 2, y0 + H / 2, W / 2
        parts.append(f'<circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(r)}" fill="{m.P3}"/>')
    back, body, front, total, segs = mark_elems(w, draw, phase, moon)
    parts += [back, body]
    if pulse and draw is None:
        head = total * phase
        tail_len = total * 0.18
        acc = 0.0
        for s in segs:
            L = _length(s)
            for a, b in ((head - tail_len, head), (head - tail_len + total, head + total)):
                seg = _sub(s, a - acc, b - acc)
                if len(seg) > 1:
                    parts.append(f'<path d="{o.d_of(seg)}" fill="none" stroke-width="{m.f(w * 0.45)}" '
                                 f'stroke-linecap="round" stroke="#FFFFFF" stroke-opacity=".75"/>')
            acc += L
    parts.append(front)
    return wrap(parts, (x0, y0, W, H), ground)


def wrap(parts, box, ground):
    x0, y0, W, H = box
    head = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{m.f(x0)} {m.f(y0)} {m.f(W)} {m.f(H)}">'
    if ground == "circle":
        cx, cy, r = x0 + W / 2, y0 + H / 2, W / 2
        return (head + f'<defs><clipPath id="c"><circle cx="{m.f(cx)}" cy="{m.f(cy)}" r="{m.f(r)}"/></clipPath></defs>'
                + '<g clip-path="url(#c)">' + "".join(parts) + "</g></svg>\n")
    if ground == "tile":
        return (head + f'<defs><clipPath id="c"><rect x="{x0}" y="{y0}" width="{W}" height="{H}" rx="90"/></clipPath></defs>'
                + '<g clip-path="url(#c)">' + "".join(parts) + "</g></svg>\n")
    return head + "".join(parts) + "</svg>\n"


def render(frames_svg, out_stem, px, fps=30, gif=True, mp4=True, gif_colors=128, loop=True):
    """Rasterise SVG frames and encode GIF and MP4 next to out_stem."""
    out_stem = pathlib.Path(out_stem)
    out_stem.parent.mkdir(parents=True, exist_ok=True)
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="seed-anim-"))
    try:
        for i, svg in enumerate(frames_svg):
            f = tmp / f"f{i:04d}.svg"
            f.write_text(svg)
            subprocess.run(["rsvg-convert", "-w", str(px), str(f), "-o", str(tmp / f"f{i:04d}.png")], check=True)
        pattern = str(tmp / "f%04d.png")
        outs = []
        if gif:
            pal = tmp / "pal.png"
            subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-framerate", str(fps), "-i", pattern,
                            "-vf", f"palettegen=max_colors={gif_colors}:reserve_transparent=1", str(pal)], check=True)
            g = out_stem.with_suffix(".gif")
            subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-framerate", str(fps), "-i", pattern, "-i", str(pal),
                            "-lavfi", "paletteuse=dither=bayer:bayer_scale=5:alpha_threshold=128",
                            "-loop", "0" if loop else "-1", str(g)], check=True)
            outs.append(g)
        if mp4:
            v = out_stem.with_suffix(".mp4")
            subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-framerate", str(fps), "-i", pattern,
                            "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2,format=yuv420p", "-c:v", "libx264",
                            "-preset", "slow", "-crf", "18", "-movflags", "+faststart", str(v)], check=True)
            outs.append(v)
        return outs
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def logo_loop(w, seconds=4, fps=30, **kw):
    n = int(seconds * fps)
    return [frame(i / n, w, **kw) for i in range(n)]


def draw_on(w, seconds=2.4, hold=1.2, fps=30, **kw):
    n, h = int(seconds * fps), int(hold * fps)
    ease = lambda t: 1 - (1 - t) ** 3  # noqa: E731
    return ([frame(0.0, w, draw=ease(i / (n - 1)), pulse=False, **kw) for i in range(n)]
            + [frame(0.0, w, pulse=False, **kw)] * h)


def ring_length():
    """The ring's centre line, Ramanujan's ellipse perimeter."""
    rx, ry = m.RING["rx"], m.RING["ry"]
    h = ((rx - ry) / (rx + ry)) ** 2
    return math.pi * (rx + ry) * (1 + 3 * h / (10 + math.sqrt(4 - 3 * h)))


def ring_point(frac):
    """A point `frac` of the way round the ring from its left end, in the flag frame."""
    R = m.RING
    t = math.pi + 2 * math.pi * frac
    x, y = R["cx"] + R["rx"] * math.cos(t), R["cy"] + R["ry"] * math.sin(t)
    a = math.radians(R["rot"])
    dx, dy = x - R["cx"], y - R["cy"]
    return R["cx"] + dx * math.cos(a) - dy * math.sin(a), R["cy"] + dx * math.sin(a) + dy * math.cos(a)


def emblem_svg(phase=None, band=()):
    """The in-game emblem (COI-3893). band is ((width, opacity, share, colour), ...), a light
    running round the ring from `phase`. It sits under the planet, which hides its near half
    as it hides the ring's."""
    # The dark logo: the spiral in the field it cuts through to, a periwinkle crescent.
    e = m.emblem(crescent=m.PERIWINKLE, spiral=m.P1)
    if phase is None or not band:
        return e
    i = e.index("</g>") + 4
    L = ring_length()
    out = []
    for width, op, share, colour in band:
        seg = L * share
        out.append(f'<g transform="{m.ring_rot()}"><path d="{m.ring_d()}" fill="none" stroke="{colour}" '
                   f'stroke-opacity="{op}" stroke-width="{m.f(m.RING["w"] * width)}" stroke-linecap="round" '
                   f'stroke-dasharray="{m.f(seg)} {m.f(L - seg)}" stroke-dashoffset="{m.f(-(phase % 1) * L)}"/></g>')
    return e[:i] + "".join(out) + e[i:]
