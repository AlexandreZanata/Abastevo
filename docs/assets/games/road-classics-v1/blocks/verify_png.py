"""Reads a delivered picture back and prints what it SHOWS as one line of JSON. It knows no rules and no position:
check.mjs plays the game again and compares. Usage: verify_png.py <picture.png>
 grid: crates of the well (placed and falling), outline: sides of cells that carry the cream landing line, next: crates of
 the next piece, texts: the score cells of the page that draws the picture (check.mjs proves that page and picture are the same)."""
import sys, json, pathlib
from PIL import Image, ImageChops, ImageStat
from playwright.sync_api import sync_playwright
D = pathlib.Path(__file__).resolve().parent; S = 2.625; X, C = 48, 35
TOP = 34+60+79+72   # status + top bar + score + start of the well inside the table
im = Image.open(sys.argv[1]).convert('RGB')
K = dict(i='I3', l='L3', I='I4', O='O4', L='L4', J='J4', T='T4', S='S4', Z='Z4')

def sprites(size, ground):
    """The nine crates at `size` pixels, without their outer edge."""
    e, r = size//11, {}
    for ch, k in K.items():
        a = Image.open(D/'sprites'/f'crate_{k}.png').convert('RGBA').resize((size, size), Image.LANCZOS)
        b = Image.new('RGBA', a.size, ground); b.alpha_composite(a); r[ch] = b.convert('RGB').crop((e, e, size-e, size-e))
    return r
def read(x, y, size, sp, near=0):
    """Which crate is at x, y; '.' when none of them fits. near: also try the places up to so many pixels away."""
    e, d = size//11, {}
    for dx in range(-near, near+1):
        for dy in range(-near, near+1):
            cell = im.crop((x+dx+e, y+dy+e, x+dx+size-e, y+dy+size-e))
            for ch, s in sp.items(): d[ch] = min(d.get(ch, 999), sum(ImageStat.Stat(ImageChops.difference(cell, s)).mean))
    best = min(d, key=d.get)
    return best if d[best] < 25 else '.'

n = round(C*S); sp = sprites(n, '#1c110a')
grid = [''.join(read(round((X+c*C)*S), round((TOP+r*C)*S), n, sp) for c in range(9)) for r in range(14)]

# landing line: solid #FFF1C9, its middle runs 2 px inside the cells. A side counts when 9 points along its middle part have that colour.
def cream(x, y): return all(abs(a-b) < 14 for a, b in zip(im.getpixel((round(x*S), round(y*S))), (255, 241, 201)))
outline = []
for r in range(14):
    for c in range(9):
        x, y = X+c*C, TOP+r*C; t = [9+i*2.1 for i in range(9)]
        for side, pts in (('top', [(x+k, y+2) for k in t]), ('bottom', [(x+k, y+C-2) for k in t]), ('left', [(x+2, y+k) for k in t]), ('right', [(x+C-2, y+k) for k in t])):
            if all(cream(*p) for p in pts): outline.append(f'{r},{c},{side}')

# next piece: everything in its cell to the right of the word that is not the ground of the cell
x0, y0, x1, y1 = 842, 268, 1020, 404; part = im.crop((x0, y0, x1, y1))
box = ImageChops.difference(part, Image.new('RGB', part.size, '#1F1F1F')).convert('L').point(lambda v: 255 if v > 12 else 0).getbbox()
m = 23*S; w, h = round((box[2]-box[0])/m), round((box[3]-box[1])/m); sn = sprites(round(m), '#1F1F1F')
nxt = [''.join(read(round(x0+box[0]-.6+c*m), round(y0+box[1]-.6+r*m), round(m), sn, 1) for c in range(w)) for r in range(h)]

with sync_playwright() as p:
    b = p.chromium.launch(executable_path='/usr/bin/google-chrome', args=['--allow-file-access-from-files']); pg = b.new_page(viewport={'width': 412, 'height': 915})
    pg.goto((D/'index.html').as_uri()); texts = pg.evaluate("Object.fromEntries([...document.querySelectorAll('.score > div')].map(d => [d.querySelector('span').textContent, d.querySelector('b')?.textContent ?? null]))"); b.close()
right = max(sum(abs(a-b) for a, b in zip(im.getpixel((im.width-1, y)), im.getpixel((im.width-3, y)))) for y in range(480, 2080, 16))
print(json.dumps(dict(size=im.size, grid=grid, outline=outline, next=nxt, texts=texts, lastColumnStep=right), ensure_ascii=False))
