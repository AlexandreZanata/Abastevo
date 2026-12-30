#!/usr/bin/env python3
"""shot.py page.html out.png [w h dpr] - draw one page to PNG with the system Chrome."""
import sys, pathlib
from playwright.sync_api import sync_playwright
page_path, out = sys.argv[1], sys.argv[2]
w, h = (int(sys.argv[3]), int(sys.argv[4])) if len(sys.argv) > 4 else (412, 915)
dpr = float(sys.argv[5]) if len(sys.argv) > 5 else 2.625
with sync_playwright() as p:
    b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--allow-file-access-from-files", "--force-color-profile=srgb"])
    pg = b.new_page(viewport={"width": w, "height": h}, device_scale_factor=dpr)
    pg.on("console", lambda m: print("console:", m.text))
    pg.on("pageerror", lambda e: print("PAGE ERROR:", e))
    pg.goto(pathlib.Path(page_path).resolve().as_uri())
    pg.evaluate("document.fonts.ready")
    pg.wait_for_timeout(300)
    r = pg.evaluate("[document.documentElement.scrollWidth, document.documentElement.scrollHeight]")
    if r[0] > w or r[1] > h: print("OVERFLOW", r, "viewport", (w, h))
    pg.screenshot(path=out)
    b.close()
print("ok", out)
