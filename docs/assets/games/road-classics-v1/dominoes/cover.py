"""Cover art for the games page: single tiles drawn by tile() of index.html at the full size of the sprites, transparent, no shadow, cropped to the tile.
cover.py   writes cover-1.png (6-6) and cover-2.png (5-3)"""
import io, pathlib
from PIL import Image
from playwright.sync_api import sync_playwright
here = pathlib.Path(__file__).resolve().parent; S = 200          # pixels per half tile, as in tiles.py
with sync_playwright() as p:
    b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--allow-file-access-from-files", "--force-color-profile=srgb"])
    for n, (hi, lo) in ((1, (6, 6)), (2, (5, 3))):
        pg = b.new_page(viewport={"width": 412, "height": 915}); pg.goto((here / 'index.html').as_uri())
        pg.evaluate(f"document.documentElement.style.background=document.body.style.background='transparent';document.body.innerHTML=tile({hi},{lo},100,100,1,2,{S})")
        pg.wait_for_function("[...document.images].every(i=>i.complete&&i.naturalWidth)")
        im = Image.open(io.BytesIO(pg.screenshot(omit_background=True))).convert('RGBA'); pg.close()
        im = im.crop(im.getchannel('A').point(lambda a: 255 if a > 2 else 0).getbbox()); im.save(here / f'cover-{n}.png'); print(f'cover-{n}.png', im.size)
    b.close()
