"""Discord emoji for the Sirens SEED pack, 128x128: the mark itself, still and in orbit.

Each sits on a deep disc so the teal reads on Discord's light theme as well as its dark
one. Each name is what members type between colons.
"""
import anim
import hype
import mark as m

BOLD = 28.0


def planet():
    """The bleed icon at emoji size: a disc keeps it legible on both themes."""
    box = (m.PLANET_C[0] - 320.0, m.PLANET_C[1] - 320.0, 640.0, 640.0)
    x0, y0, W, H = box
    ground = f'<circle cx="{m.f(x0 + W / 2)}" cy="{m.f(y0 + H / 2)}" r="{m.f(W / 2)}" fill="{m.P3}"/>'
    return anim.wrap([ground, anim.emblem_svg()], box, "circle")


def orbit_frames(n=36):
    """The moon zipping two laps with a motion trail while the rings thump."""
    box = (m.PLANET_C[0] - 330.0, m.PLANET_C[1] - 330.0, 660.0, 660.0)
    return [hype.hype_frame(i / n, BOLD, ground="circle", box=box, laps=2) for i in range(n)]


STATIC = {"seed_planet": planet}
ANIMATED = {"seed_orbit": (orbit_frames, 20)}
