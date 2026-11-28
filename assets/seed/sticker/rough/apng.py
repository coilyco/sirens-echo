"""The plainest APNG a decoder can get: every frame full canvas, dispose none, blend source,
the first frame also the default image, no ancillary chunks. Every frame is an RGBA image of one size.

usage: apng.py FPS OUT.png FRAME.png...
"""
import struct, subprocess, sys, zlib


def chunk(t, d):
    return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)


def rgba(path):
    out = subprocess.run(["ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", path],
                         capture_output=True, text=True, check=True).stdout.strip().split(",")
    w, h = int(out[0]), int(out[1])
    raw = subprocess.run(["ffmpeg", "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "rgba", "-"],
                         capture_output=True, check=True).stdout
    return w, h, raw


def write(fps, out, frames):
    data = [rgba(f) for f in frames]
    w, h = data[0][:2]
    assert all(d[:2] == (w, h) for d in data), "frames differ in size"
    stride = w * 4
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0))
    png += chunk(b"acTL", struct.pack(">II", len(data), 0))
    seq = 0
    for i, (_, _, raw) in enumerate(data):
        z = zlib.compress(b"".join(b"\x00" + raw[y * stride:(y + 1) * stride] for y in range(h)), 9)
        png += chunk(b"fcTL", struct.pack(">IIIIIHHBB", seq, w, h, 0, 0, 1, fps, 0, 0))
        seq += 1
        if i == 0:
            png += chunk(b"IDAT", z)
        else:
            png += chunk(b"fdAT", struct.pack(">I", seq) + z)
            seq += 1
    png += chunk(b"IEND", b"")
    open(out, "wb").write(png)
    return len(png)


if __name__ == "__main__":
    print(write(int(sys.argv[1]), sys.argv[2], sys.argv[3:]), "bytes")
