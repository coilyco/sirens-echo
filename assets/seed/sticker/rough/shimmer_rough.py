"""Rough shimmer options on the B4 coil whale, 320px APNG, for Kai to react to. Scratch only."""
import math, pathlib, subprocess, sys, tempfile, shutil
from svgpathtools import parse_path

TEAL, VIOLET, DEEP = "#4ccdd2", "#6a3bf2", "#3b0896"
RING = "M60.16 45.21A9.35 9.35 0 0 1 77.77 40.79A31.45 31.45 0 1 1 39.25 26.00C43.47 24.46 50.00 10.75 50.00 6.26"
CURL = "M50 6.26V42.17A13.12 13.12 0 1 1 24.89 36.83"
CUT = "M22.23 40.78A31.45 31.45 0 0 1 28.15 32.93"
VB = "-16.421 -19.791 132.843 132.843"
LR, LC = parse_path(RING).length(), parse_path(CURL).length()
SW = 12.25
OUT = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".")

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


def band(d, L, head, length, width, op, mask=False):
    """A soft band of light along a path, its head at arc length `head`: three stacked dashes."""
    out = ""
    for k, (wf, of, lf) in enumerate(((1.0, .22, 1.0), (.7, .45, .7), (.35, .95, .4))):
        ln = length * lf
        start = head - ln
        out += (f'<path d="{d}" fill="none" stroke="#fff" stroke-opacity="{op * of:.3f}" stroke-width="{SW * wf:.2f}" '
                f'stroke-linecap="round" stroke-dasharray="{ln:.2f} {L * 3:.2f}" stroke-dashoffset="{-start:.2f}"'
                + (' mask="url(#cut)"' if mask else "") + "/>")
    return out


def sparkle(x, y, r, op):
    if op <= 0:
        return ""
    p = f"M{x} {y - r}Q{x} {y} {x + r} {y}Q{x} {y} {x} {y + r}Q{x} {y} {x - r} {y}Q{x} {y} {x} {y - r}Z"
    return f'<path d="{p}" fill="#fff" opacity="{op:.3f}"/>'


ease = lambda t: 0.5 - 0.5 * math.cos(math.pi * max(0, min(1, t)))


def opt_glint(i, n):
    """A: the mark sits still, a long soft glint runs ring then curl with no gap, a star pops at the flame tip."""
    t = i / n
    total = LR + LC
    head = ease(t / 0.8) * (total + 40)
    x = ""
    if head < LR + 30:
        x += band(RING, LR, head, 30, 1, 1)
    if head > LR - 10:
        x += band(CURL, LC, head - LR + 10, 22, 1, 1, mask=True)
    # flame tip in unrotated coords is ring start 60.16,45.21; star as the light leaves
    pop = max(0, 1 - abs(t - 0.86) / 0.1)
    x += sparkle(50.0, 2.0, 9 * pop, pop)
    return svg(whale(x))


def opt_foil(i, n):
    """B: foil sticker. A diagonal gloss sweeps the whole whale, clipped to the ink."""
    t = i / n
    pos = -60 + ease(t / 0.7) * 200
    g = (f'<linearGradient id="gl" gradientUnits="userSpaceOnUse" x1="{pos - 30}" y1="{pos - 30 - 20}" x2="{pos + 30}" y2="{pos + 30 - 20}">'
         '<stop offset="0" stop-color="#fff" stop-opacity="0"/><stop offset=".42" stop-color="#fff" stop-opacity=".15"/>'
         '<stop offset=".5" stop-color="#fff" stop-opacity=".9"/><stop offset=".58" stop-color="#fff" stop-opacity=".15"/>'
         '<stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>'
         '<mask id="ink" maskUnits="userSpaceOnUse" x="-20" y="-20" width="140" height="140">'
         f'<g transform="rotate(90 50 46.63)" fill="none" stroke="#fff" stroke-width="{SW}" stroke-linecap="round" stroke-linejoin="round">'
         f'<path d="{CURL}"/><path d="{RING}"/></g></mask>')
    sheen = f'<rect x="-20" y="-20" width="140" height="140" fill="url(#gl)" mask="url(#ink)"/>'
    pop = max(0, 1 - abs(t - 0.62) / 0.1)
    return svg(whale() + sheen + sparkle(78, 18, 8 * pop, pop), g)


def opt_ghost(i, n):
    """C: light without the mark. A comet paints the whale's path and the painting fades behind it."""
    t = i / n
    total = LR + LC
    head = (t / 0.85) * (total + 50)
    x = ""
    trail = 70
    for k in range(8):
        h = head - k * 7
        o = (1 - k / 8) ** 1.6
        if h < LR + 20:
            x += band(RING, LR, h, 10, 0.9, o)
        if h > LR - 10:
            x += band(CURL, LC, h - LR + 10, 10, 0.9, o, mask=True)
    # faint afterimage of the whole mark fading in then out with the loop
    ghost = 0.18 * math.sin(math.pi * t)
    w = (f'<g transform="rotate(90 50 46.63)" fill="none" stroke="{TEAL}" stroke-opacity="{ghost:.3f}" stroke-width="{SW}" '
         f'stroke-linecap="round"><path d="{RING}"/><path mask="url(#cut)" d="{CURL}"/></g>')
    return svg(w + '<g transform="rotate(90 50 46.63)">' + x + "</g>")


def svg(body, defs=""):
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{VB}" width="320" height="320"><defs>{DEFS}{defs}</defs>{body}</svg>'


def render(name, fn, seconds=2.4, fps=25):
    n = int(seconds * fps)
    tmp = pathlib.Path(tempfile.mkdtemp())
    for i in range(n):
        (tmp / f"{i:03d}.svg").write_text(fn(i, n))
        subprocess.run(["rsvg-convert", "-w", "320", "-h", "320", tmp / f"{i:03d}.svg", "-o", tmp / f"{i:03d}.png"], check=True)
    out = OUT / f"{name}.png"
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-framerate", str(fps), "-i", tmp / "%03d.png", "-plays", "0", "-f", "apng", out], check=True)
    sheet = OUT / f"{name}-sheet.png"
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=0x313338:s=320x320", "-framerate", str(fps), "-i", tmp / "%03d.png",
                    "-filter_complex", f"[0][1]overlay=shortest=1,select='not(mod(n,{max(1, n // 12)}))',scale=120:120,tile=6x2:padding=4:color=0x313338",
                    "-frames:v", "1", sheet], check=True)
    shutil.rmtree(tmp)
    print(name, out.stat().st_size, "bytes")


if __name__ == "__main__":
    for name, fn in (("A-glint", opt_glint), ("B-foil", opt_foil), ("C-ghost", opt_ghost)):
        render(name, fn)
