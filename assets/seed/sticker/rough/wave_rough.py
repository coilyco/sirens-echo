"""Rough wave options: the B4 coil whale rides a wave. 320px, transparent ground. Scratch only."""
import math, pathlib, subprocess, sys, tempfile, shutil
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import apng
from shimmer_rough import whale, DEFS, TEAL, VIOLET, DEEP, sparkle

VB = (-16.421, -19.791, 132.843, 132.843)
X0, Y0, W, H = VB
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
            f'<linearGradient id="fade" x1="0" x2="1"><stop offset="0" stop-color="#fff" stop-opacity="0"/><stop offset=".18" stop-color="#fff"/>'
            f'<stop offset=".82" stop-color="#fff"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>'
            f'<mask id="edge" maskUnits="userSpaceOnUse" x="{X0}" y="{Y0}" width="{W}" height="{H}">'
            f'<rect x="{X0}" y="{Y0}" width="{W}" height="{H}" fill="url(#fade)"/></mask>')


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


def render(name, fn, seconds=2.4, fps=25, out=pathlib.Path(".")):
    n = int(seconds * fps)
    tmp = pathlib.Path(tempfile.mkdtemp())
    frames = []
    for i in range(n):
        (tmp / f"{i:03d}.svg").write_text(fn(i, n))
        subprocess.run(["rsvg-convert", "-w", "320", "-h", "320", tmp / f"{i:03d}.svg", "-o", tmp / f"{i:03d}.png"], check=True)
        frames.append(str(tmp / f"{i:03d}.png"))
    size = apng.write(fps, str(out / f"{name}.png"), frames)
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=0x313338:s=320x320", "-framerate", str(fps), "-i", tmp / "%03d.png",
                    "-filter_complex", f"[0][1]overlay=shortest=1,select='not(mod(n,{max(1, n // 12)}))',scale=120:120,tile=6x2:padding=4:color=0x313338",
                    "-frames:v", "1", out / f"{name}-sheet.png"], check=True)
    shutil.rmtree(tmp)
    print(name, size, "bytes")


if __name__ == "__main__":
    for name, fn in (("W1-swell", opt_swell), ("W2-breaker", opt_curl), ("W3-oneline", opt_surf)):
        render(name, fn)
