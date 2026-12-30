"""The distance from the breadcrumb to the page, measured in every page family (B-BR-SEO-78)."""
import json
import re
import sys
import threading
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import sync_playwright

LANDING = Path(__file__).resolve().parents[1]
DIST = LANDING / "dist"
CONTRACT = json.loads((LANDING / "page-contract.json").read_text())
LEAD = CONTRACT["lead"]

# From the last line of the breadcrumb to the first thing a reader sees below
# it: a text, a picture, a control or a painted box.
MEASURE = r"""() => {
  const nav = [...document.querySelectorAll('main nav')].find((n) => n.querySelector('[aria-current="page"]'));
  if (!nav) return null;
  const lines = [];
  const texts = document.createTreeWalker(nav, NodeFilter.SHOW_TEXT);
  for (let node; (node = texts.nextNode());) {
    const range = document.createRange();
    range.selectNodeContents(node);
    if (node.data.trim()) lines.push(...[...range.getClientRects()].map((box) => box.bottom));
  }
  const bottom = Math.max(...lines);
  let first = Infinity;
  for (const node of document.querySelectorAll('main *')) {
    if (nav.contains(node) || node.contains(nav)) continue;
    const box = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    // A picture beside the breadcrumb starts above its last line.
    if (box.width < 2 || box.height < 2 || style.visibility === 'hidden' || box.top < bottom) continue;
    const text = [...node.childNodes].some((child) => child.nodeType === 3 && child.data.trim());
    const painted = style.backgroundColor !== 'rgba(0, 0, 0, 0)' || style.backgroundImage !== 'none' || parseFloat(style.borderTopWidth) > 0;
    if (text || painted || /^(img|svg|picture|video|input|select|button)$/i.test(node.tagName)) first = Math.min(first, box.top);
  }
  return Math.round(first - bottom);
}"""


def families():
    """One group for each combination of body, stylesheets and opening tags."""
    groups = defaultdict(list)
    for file in sorted(DIST.rglob("*.html")):
        relative = file.relative_to(DIST)
        route = "/" + str(relative).removesuffix("index.html")
        if relative.parts[0] in {"admin", "empresas"} or route in CONTRACT["withoutBreadcrumb"]:
            continue
        html = file.read_text(encoding="utf-8")
        body = re.search(r"<body[^>]*>", html)[0]
        styles = tuple(re.findall(r'<link rel="stylesheet" href="([^"]+)"', html))
        after = html.split('aria-current="page"', 1)[-1].split("</nav>", 1)[-1]
        opening = tuple(re.findall(r'<\w+(?: class="[^"]*")?', after)[:4])
        groups[body, styles, opening].append(route)
    return [[routes[0], routes[-1]] if len(routes) > 1 else routes for routes in groups.values()]


class Quiet(SimpleHTTPRequestHandler):
    def log_message(self, *_):
        pass


def measure(address, routes, width):
    problems = []
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch()
        page = browser.new_page(viewport={"width": width, "height": 900})
        for route in routes:
            page.goto(address + route, wait_until="load")
            gap = page.evaluate(MEASURE)
            if gap is None or not LEAD["min"] <= gap <= LEAD["max"]:
                problems.append(f"{route} at {width} px: {gap} px from the breadcrumb to the page, expected {LEAD['min']} to {LEAD['max']}")
        # The measure must see a page that brings its own space.
        page.goto(address + routes[0], wait_until="load")
        before = page.evaluate(MEASURE)
        page.add_style_tag(content="main nav + * { padding-top: 48px !important; }")
        if before is None or page.evaluate(MEASURE) < before + 40:
            problems.append(f"the measure missed 48 px added to {routes[0]} at {width} px")
        browser.close()
    return problems


def main():
    routes = [route for group in families() for route in group]
    with ThreadingHTTPServer(("127.0.0.1", 0), partial(Quiet, directory=DIST)) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        address = f"http://127.0.0.1:{server.server_port}"
        with ThreadPoolExecutor(len(LEAD["widths"])) as pool:
            problems = sum(pool.map(partial(measure, address, routes), LEAD["widths"]), [])
        server.shutdown()
    print("\n".join(problems) or f"{len(routes)} pages keep the standard distance at {LEAD['widths']} px")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
