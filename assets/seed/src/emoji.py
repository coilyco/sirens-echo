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
    box = (170.0, 42.0, 428.0, 428.0)
    return anim.frame(0.08, BOLD, ground="circle", pulse=False, box=box)


def orbit_frames(n=36):
    """The moon zipping two laps with a motion trail while the rings thump."""
    box = (m.PLANET_C[0] - 300.0, m.PLANET_C[1] - 300.0, 600.0, 600.0)
    return [hype.hype_frame(i / n, BOLD, ground="circle", box=box, laps=2) for i in range(n)]


STATIC = {"seed_planet": planet}
ANIMATED = {"seed_orbit": (orbit_frames, 20)}
