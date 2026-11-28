"""The SEED clinic ingredient sheet, in the Sirens SEED guide's infographic style.

The rows are the clinic's market buy orders as Kai screenshotted them in #gaming-seed on
2026-11-28 (COI-3873), kept in guide/clinic-ingredients.tsv: resource, refill to, max price
per unit, reserved, status. The sheet shows the first three. The palette and type follow
coilyco/website's src/sass/seed-ig.scss, so it sits beside the guide's own sheets.
"""
import html
import pathlib

GROUPS = (
    ("Wood", "#c98a4b", ("Wood Pole", "Wood Peg", "Wood Planks", "Sanded Wood", "Lumber", "Wood Joint")),
    ("Metal", "#2a9fd6", ("Iron Rod", "Iron Bolt", "Iron Plate", "Copper Wire", "Copper Pipe", "Steel Pipe",
                          "Steel Bracket")),
    ("Pantry", "#4ccdd2", ("Herbs", "Berries", "Mushroom", "Raw Algae", "Sugar", "Salt")),
    ("Crafted", "#a58cff", ("Flaxa", "Flaxa Thread", "Fabric", "Plaxin", "Plaxin Sheet", "Glass")),
    ("Chemistry and care", "#6a3bf2", ("Ethanol", "Antiseptics", "Surgical Knife", "Saline Drip", "Nutrient Drip")),
)

WHALE = ('<svg class="whale" viewBox="-6 -10 112 112" aria-hidden="true"><g transform="rotate(90 50 46.63)">'
         '<circle cx="50.001" cy="55.555" r="31.45" fill="#4b5a8a"/>'
         '<g fill="none" stroke="#fff" stroke-width="12.25" stroke-linecap="round" stroke-linejoin="round">'
         '<path d="M50 6.26V42.17A13.12 13.12 0 1 1 24.89 36.83"/>'
         '<path d="M60.16 45.21A9.35 9.35 0 0 1 77.77 40.79A31.45 31.45 0 1 1 39.25 26.00C43.47 24.46 50.00 10.75 50.00 6.26"/>'
         '</g><circle cx="43.37" cy="72.63" r="4" fill="#4b5a8a"/></g></svg>')

CSS = """
*{box-sizing:border-box}
body{margin:0;background:#fff;color:#17132f;font-family:"Roboto",sans-serif}
.sheet{width:2000px;background:radial-gradient(circle at 7% 88%,rgba(76,205,210,.16) 0 90px,transparent 92px),
 radial-gradient(circle at 94% 62%,rgba(106,59,242,.1) 0 120px,transparent 122px),linear-gradient(180deg,#e6f7f7,#ece6fb)}
header{display:grid;grid-template-columns:560px 1fr 470px;align-items:center;gap:40px;padding:28px 56px;
 background:linear-gradient(100deg,#1b2a4a 0%,#2a1460 60%,#3b0896 100%);border-bottom:8px solid #4ccdd2}
.brand{display:flex;align-items:center;gap:24px}
.whale{width:130px;height:130px}
.word{font:700 88px/1 "Chakra Petch",sans-serif;background:linear-gradient(90deg,#4ccdd2,#a58cff);-webkit-background-clip:text;color:transparent}
.tag{font:700 22px/1.25 "Chakra Petch",sans-serif;letter-spacing:.2em;text-transform:uppercase;color:#4ccdd2;margin-top:10px}
.title{border:4px solid #4ccdd2;border-radius:26px;background:#120d2e;padding:26px 30px 22px;text-align:center}
.title h1{margin:0;font:700 66px/1.05 "Chakra Petch",sans-serif;color:#fff}
.title p{margin:14px 0 0;font:700 22px "Chakra Petch",sans-serif;letter-spacing:.08em;color:#4ccdd2;text-transform:uppercase}
.aside{font:700 40px/1.15 "Caveat",cursive;color:#a58cff;transform:rotate(-3deg)}
main{padding:36px 56px 40px;display:grid;gap:30px}
.intro{background:rgba(165,140,255,.18);border-radius:22px;padding:18px 28px;text-align:center;font-size:31px;color:#3b0896}
.grid{display:grid;grid-template-columns:repeat(3,1fr);gap:28px;align-items:start}
.card{background:#fff;border:5px solid var(--c);border-radius:30px;padding:22px 30px 18px}
.card h2{margin:0 0 6px;display:flex;align-items:center;gap:14px;font:700 44px "Chakra Petch",sans-serif}
.card h2 i{width:22px;height:22px;border-radius:50%;background:var(--c)}
.cols,.row{display:grid;grid-template-columns:1fr 120px 150px;align-items:baseline}
.cols{font:700 18px "Chakra Petch",sans-serif;letter-spacing:.1em;text-transform:uppercase;color:#6c6890;padding:6px 0;border-bottom:2px solid #ebe5fd}
.row{padding:9px 0;border-bottom:1px solid #f0edf9;font-size:31px}
.row:last-child{border-bottom:0}
.cols span+span,.row span+span{text-align:right;font-variant-numeric:tabular-nums}
.keep{color:#6c6890}
.pay{font:700 34px "Chakra Petch",sans-serif;color:#3b0896}
.note{border:3px dashed #6a3bf2;border-radius:26px;padding:22px 28px;display:grid;gap:10px;align-content:start;background:rgba(255,255,255,.55)}
.note p{margin:0;font:700 40px/1.15 "Caveat",cursive;color:#3b0896}
footer{margin:0 56px 40px;border-radius:30px;background:linear-gradient(100deg,#120d2e,#3b0896);color:#fff;
 display:grid;grid-template-columns:110px 1fr auto;gap:28px;align-items:center;padding:26px 40px}
footer .whale{width:100px;height:100px}
footer h3{margin:0;font:700 34px "Chakra Petch",sans-serif;color:#4ccdd2}
footer ul{margin:8px 0 0;padding-left:28px;font-size:27px;line-height:1.4}
footer .ver{margin-top:8px;color:#a58cff;font-size:24px}
footer .hand{font:700 46px "Caveat",cursive;color:#a58cff}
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
<link rel="stylesheet" href="{fonts}"><style>{CSS}</style></head><body><div class="sheet" id="sheet">
<header><div class="brand">{WHALE}<div><div class="word">Sirens</div><div class="tag">One trade each. Trade for the rest.</div></div></div>
<div class="title"><h1>Clinic Ingredients</h1><p>What the clinic buys for common medicine</p></div>
<div class="aside">Keeps is the stock the clinic refills to. Pays up to is the most it pays, in coins, for one.</div></header>
<main><div class="intro">The clinic buys these at the market, up to the price shown, until it has as many as it keeps.</div>
<div class="grid">{"".join(cards)}</div></main>
<footer>{WHALE}<div><h3>From the clinic's buy orders</h3><ul><li>{len(data)} ingredients, all on the COILYCO wallet.</li></ul>
<div class="ver">SEED clinic // buy orders as of 2026-11-28</div></div><div class="hand">Stock the clinic, heal the town.</div></footer>
</div></body></html>
"""
