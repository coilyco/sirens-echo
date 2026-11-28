"""Turn a line of text into SVG path data with fontTools, so no artwork depends on an installed font."""
from fontTools.ttLib import TTFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.varLib import instancer
from fontTools.ttLib.removeOverlaps import removeOverlaps

_cache = {}


def load(path, axes=None):
    key = (path, tuple(sorted((axes or {}).items())))
    if key not in _cache:
        font = TTFont(path)
        if axes and "fvar" in font:
            font = instancer.instantiateVariableFont(font, axes)
            removeOverlaps(font)
        _cache[key] = font
    return _cache[key]


def text_path(path, text, size, x=0.0, y=0.0, tracking=0.0, axes=None):
    """Return (d, advance width) for text with its baseline at (x, y), size in px, tracking in em."""
    font = load(path, axes)
    upem = font["head"].unitsPerEm
    cmap = font.getBestCmap()
    gs = font.getGlyphSet()
    hmtx = font["hmtx"]
    kern = {}
    s = size / upem
    pen = SVGPathPen(gs)
    cx = 0.0
    prev = None
    for ch in text:
        gname = cmap.get(ord(ch))
        if gname is None:
            continue
        if prev and (prev, gname) in kern:
            cx += kern[(prev, gname)]
        tp = TransformPen(pen, (s, 0, 0, -s, x + cx * s, y))
        gs[gname].draw(tp)
        cx += hmtx[gname][0] + tracking * upem
        prev = gname
    width = (cx - tracking * upem) * s
    return pen.getCommands(), width
