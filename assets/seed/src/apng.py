"""The plainest APNG a decoder can get, for Discord stickers.

Every frame is full canvas, dispose none, blend source, the first frame is also the
default image, and nothing else rides along. The prior Sirens shimmer sticker broke on
Discord and was built with 1x1 placeholder sub-frames, so this writer never makes them.

Frames share one palette with per-entry alpha, so edges stay soft on any ground. The
palette comes from quantising every frame at once as one tall strip.
"""
import struct
import zlib

from PIL import Image


def _chunk(t, d):
    return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)


def write(frames, out, fps=25, colors=256):
    """frames: RGBA PIL images of one size. Returns the byte count written."""
    w, h = frames[0].size
    strip = Image.new("RGBA", (w, h * len(frames)))
    for i, f in enumerate(frames):
        assert f.size == (w, h), "frames differ in size"
        strip.paste(f.convert("RGBA"), (0, i * h))
    q = strip.quantize(colors=colors, method=Image.Quantize.FASTOCTREE, dither=Image.Dither.NONE)
    pal = q.getpalette(rawmode="RGBA")
    assert pal is not None
    n = len(pal) // 4
    rgb = b"".join(bytes(pal[i * 4:i * 4 + 3]) for i in range(n))
    alpha = bytes(pal[i * 4 + 3] for i in range(n))
    idx = q.tobytes()
    png = b"\x89PNG\r\n\x1a\n" + _chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 3, 0, 0, 0))
    png += _chunk(b"acTL", struct.pack(">II", len(frames), 0))
    png += _chunk(b"PLTE", rgb) + _chunk(b"tRNS", alpha.rstrip(b"\xff") or b"\xff")
    seq = 0
    for i in range(len(frames)):
        rows = idx[i * w * h:(i + 1) * w * h]
        z = zlib.compress(b"".join(b"\x00" + rows[y * w:(y + 1) * w] for y in range(h)), 9)
        png += _chunk(b"fcTL", struct.pack(">IIIIIHHBB", seq, w, h, 0, 0, 1, fps, 0, 0))
        seq += 1
        if i == 0:
            png += _chunk(b"IDAT", z)
        else:
            png += _chunk(b"fdAT", struct.pack(">I", seq) + z)
            seq += 1
    png += _chunk(b"IEND", b"")
    with open(out, "wb") as fh:
        fh.write(png)
    return len(png)
