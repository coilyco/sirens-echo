"""The SEED clinic ingredient sheet, in the Sirens SEED guide's infographic style.

The rows are the clinic's market buy orders as Kai screenshotted them in #gaming-seed on
2026-11-28 (COI-3873), kept in guide/clinic-ingredients.tsv: resource, refill to, max price
per unit, reserved, status. The sheet shows the first three. Colours are the SEED pack's six
slots from mark.py (COI-3893), with tints mixed from them, and the type follows the guide.
"""
import html
import pathlib
import re

import mark as m

GROUPS = (
    ("Wood", "var(--navy)", ("Wood Pole", "Wood Peg", "Wood Planks", "Sanded Wood", "Lumber", "Wood Joint")),
    ("Metal", "var(--violet)", ("Iron Rod", "Iron Bolt", "Iron Plate", "Copper Wire", "Copper Pipe", "Steel Pipe",
                          "Steel Bracket")),
    ("Pantry", "var(--teal)", ("Herbs", "Berries", "Mushroom", "Raw Algae", "Sugar", "Salt")),
    ("Crafted", "var(--lilac)", ("Flaxa", "Flaxa Thread", "Fabric", "Plaxin", "Plaxin Sheet", "Glass")),
    ("Chemistry and care", "var(--deep)", ("Ethanol", "Antiseptics", "Surgical Knife", "Saline Drip", "Nutrient Drip")),
)

def _mix(hex_, amount):
    """A slot mixed toward white, amount 0..1 of the slot."""
    rgb = [int(hex_[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join(f"{round(c * amount + 255 * (1 - amount)):02x}" for c in rgb)


def tokens():
    p = m.PALETTE
    roots = {k: v for k, v in p.items()}
    roots.update({"lilac": _mix(p["violet"], .55), "teal-16": _mix(p["teal"], .16), "violet-7": _mix(p["violet"], .07),
                  "violet-12": _mix(p["violet"], .12), "violet-14": _mix(p["violet"], .14)})
    return ":root{" + "".join(f"--{k}:{v};" for k, v in roots.items()) + "}"


LOGO = pathlib.Path(__file__).resolve().parent.parent / "logo"


def mark(cls):
    """The SEED planet mark from the pack, inline, sized by CSS through `cls`."""
    svg = (LOGO / "sirens-seed-mark.svg").read_text()
    svg = re.sub(r"<title>.*?</title>", "", svg)
    return re.sub(r'<svg ([^>]*?)width="[^"]*" height="[^"]*" role="img" aria-label="[^"]*"',
                  rf'<svg class="{cls}" \1aria-hidden="true"', svg, count=1)

CSS = """
*{box-sizing:border-box}
body{margin:0;background:#fff;color:var(--deepest);font-family:"Roboto",sans-serif}
.sheet{width:2000px;background:radial-gradient(circle at 7% 88%,var(--teal-16) 0 90px,transparent 92px),
 radial-gradient(circle at 94% 62%,var(--violet-12) 0 120px,transparent 122px),linear-gradient(180deg,var(--teal-16),var(--violet-14))}
header{display:grid;grid-template-columns:560px 1fr 470px;align-items:center;gap:40px;padding:28px 56px;
 background:linear-gradient(100deg,var(--navy) 0%,var(--deep) 60%,var(--violet) 100%);border-bottom:8px solid var(--teal)}
.brand{display:flex;align-items:center;gap:24px}
.planet{width:190px;height:auto}
.word{font:700 70px/1 "Chakra Petch",sans-serif;color:var(--periwinkle);white-space:nowrap}.word b{color:var(--green)}
.tag{font:700 22px/1.25 "Chakra Petch",sans-serif;letter-spacing:.2em;text-transform:uppercase;color:var(--teal);margin-top:10px}
.title{border:4px solid var(--teal);border-radius:26px;background:var(--deeper);padding:26px 30px 22px;text-align:center}
.title h1{margin:0;font:700 66px/1.05 "Chakra Petch",sans-serif;color:#fff}
.title p{margin:14px 0 0;font:700 22px "Chakra Petch",sans-serif;letter-spacing:.08em;color:var(--teal);text-transform:uppercase}
.aside{font:700 40px/1.15 "Caveat",cursive;color:var(--lilac);transform:rotate(-3deg)}
main{padding:36px 56px 40px;display:grid;gap:30px}
.intro{background:rgba(165,140,255,.18);border-radius:22px;padding:18px 28px;text-align:center;font-size:31px;color:var(--violet)}
.grid{display:grid;grid-template-columns:repeat(3,1fr);gap:28px;align-items:start}
.card{background:#fff;border:5px solid var(--c);border-radius:30px;padding:22px 30px 18px}
.card h2{margin:0 0 6px;display:flex;align-items:center;gap:14px;font:700 44px "Chakra Petch",sans-serif}
.card h2 i{width:22px;height:22px;border-radius:50%;background:var(--c)}
.cols,.row{display:grid;grid-template-columns:1fr 120px 150px;align-items:baseline}
.cols{font:700 18px "Chakra Petch",sans-serif;letter-spacing:.1em;text-transform:uppercase;color:var(--navy);padding:6px 0;border-bottom:2px solid var(--violet-12)}
.row{padding:9px 0;border-bottom:1px solid var(--violet-7);font-size:31px}
.row:last-child{border-bottom:0}
.cols span+span,.row span+span{text-align:right;font-variant-numeric:tabular-nums}
.keep{color:var(--navy)}
.pay{font:700 34px "Chakra Petch",sans-serif;color:var(--violet)}
.note{border:3px dashed var(--violet);border-radius:26px;padding:22px 28px;display:grid;gap:10px;align-content:start;background:rgba(255,255,255,.55)}
.note p{margin:0;font:700 40px/1.15 "Caveat",cursive;color:var(--violet)}
footer{margin:0 56px 40px;border-radius:30px;background:linear-gradient(100deg,var(--deeper),var(--violet));color:#fff;
 display:grid;grid-template-columns:130px 1fr auto;gap:28px;align-items:center;padding:26px 40px}
footer .planet{width:120px}
footer h3{margin:0;font:700 34px "Chakra Petch",sans-serif;color:var(--teal)}
footer ul{margin:8px 0 0;padding-left:28px;font-size:27px;line-height:1.4}
footer .ver{margin-top:8px;color:var(--lilac);font-size:24px}
footer .hand{font:700 46px "Caveat",cursive;color:var(--lilac)}
"""


def rows(tsv):
    out = {}
    for line in pathlib.Path(tsv).read_text().splitlines():
        name, refill, price, _reserved, _status = line.split("\t")
        out[name] = (refill, price)
    return out


def sheet(tsv):
    data = rows(tsv)
    listed = [n for _, _, names in GROUPS for n in names]
    missing = set(data) - set(listed)
    if missing or len(listed) != len(set(listed)) or set(listed) - set(data):
        raise SystemExit(f"clinic groups and the TSV disagree: {sorted(missing or set(listed) - set(data))}")
    cards = []
    for name, colour, names in GROUPS:
        body = "".join(f'<div class="row"><span>{html.escape(n)}</span><span class="keep">{data[n][0]}</span>'
                       f'<span class="pay">{data[n][1]}</span></div>' for n in names)
        cards.append(f'<section class="card" style="--c:{colour}"><h2><i></i>{html.escape(name)}</h2>'
                     f'<div class="cols"><span>Item</span><span>Keeps</span><span>Pays up to</span></div>{body}</section>')
    cards.append('<section class="note"><p>A surgical kit takes 10 iron rods.</p>'
                 '<p>About 50 medicines come from about 20 primary ingredients.</p></section>')
    fonts = ("https://fonts.googleapis.com/css2?family=Chakra+Petch:wght@700&family=Caveat:wght@700"
             "&family=Roboto:wght@400;700&display=block")
    return f"""<!doctype html><html lang="en"><head><meta charset="utf-8"><title>SEED clinic ingredients</title>
<link rel="stylesheet" href="{fonts}"><style>{tokens()}{CSS}</style></head><body><div class="sheet" id="sheet">
<header><div class="brand">{mark("planet")}<div><div class="word">Sirens <b>SEED</b></div><div class="tag">One trade each. Trade for the rest.</div></div></div>
<div class="title"><h1>Clinic Ingredients</h1><p>What the clinic buys for common medicine</p></div>
<div class="aside">Keeps is the stock the clinic refills to. Pays up to is the most it pays, in coins, for one.</div></header>
<main><div class="intro">The clinic buys these at the market, up to the price shown, until it has as many as it keeps.</div>
<div class="grid">{"".join(cards)}</div></main>
<footer>{mark("planet")}<div><h3>From the clinic's buy orders</h3><ul><li>{len(data)} ingredients, all on the COILYCO wallet.</li></ul>
<div class="ver">SEED clinic // buy orders as of 2026-11-28</div></div><div class="hand">Stock the clinic, heal the town.</div></footer>
</div></body></html>
"""
