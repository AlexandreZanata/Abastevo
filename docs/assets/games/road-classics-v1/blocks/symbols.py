"""Draws symbols.html once on a clear ground and cuts it into sprites/sym_<name>.png (masks for crate.py)."""
import pathlib, io
from playwright.sync_api import sync_playwright
from PIL import Image
D = pathlib.Path(__file__).resolve().parent
with sync_playwright() as p:
    b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--force-color-profile=srgb"])
    pg = b.new_page(viewport={"width": 1536, "height": 1536}); pg.goto((D/'symbols.html').as_uri())
    im = Image.open(io.BytesIO(pg.screenshot(omit_background=True))); b.close()
for i, n in enumerate('sun drop leaf star diamond heart flower moon wheel'.split()):
    x, y = i % 3*512, i//3*512; im.crop((x, y, x+512, y+512)).save(D/'sprites'/f'sym_{n}.png')
bg = Image.new('RGBA', im.size, '#777'); bg.alpha_composite(im); bg.resize((768, 768)).save(D/'sheet_symbols.png')
