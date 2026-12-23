"""One accessibility and layout walk over every panel the signed-in member can see.

Imported by browser.py with the actual API, so each panel carries real records.
It is not a certification: it fixes the regressions a person notices first.
"""
from playwright.sync_api import expect

VIEWS = [(360, "light"), (360, "dark"), (768, "dark"), (768, "light"), (1440, "light"), (1440, "dark")]
PANELS = "#workspace section[id$='-panel'], #employee-access, #mission-board"

# Text contrast, names, labels, heading order and clipped text of one panel.
AUDIT = r"""panel => {
  const found = [];
  const shown = e => e.checkVisibility({opacityProperty: true, visibilityProperty: true}) && e.getClientRects().length > 0;
  const name = e => (e.id ? '#' + e.id : e.tagName.toLowerCase()) ;
  const canvas = Object.assign(document.createElement('canvas'), {width: 1, height: 1}).getContext('2d', {willReadFrequently: true});
  const rgba = value => { canvas.clearRect(0, 0, 1, 1); canvas.fillStyle = value; canvas.fillRect(0, 0, 1, 1); return [...canvas.getImageData(0, 0, 1, 1).data]; };
  const light = ([r, g, b]) => [r, g, b].map(c => { c /= 255; return c <= .04045 ? c / 12.92 : ((c + .055) / 1.055) ** 2.4; })
    .reduce((sum, c, i) => sum + c * [.2126, .7152, .0722][i], 0);
  const behind = e => {
    const layers = [];
    for (let at = e; at; at = at.parentElement) {
      const colour = rgba(getComputedStyle(at).backgroundColor);
      if (colour[3]) layers.push(colour);
      if (colour[3] === 255) break;
    }
    return layers.reverse().reduce((base, c) => base.map((v, i) => v + (c[i] - v) * c[3] / 255), [255, 255, 255]);
  };
  const heading = document.getElementById(panel.getAttribute('aria-labelledby') || '');
  if (!heading?.textContent.trim()) found.push('panel without a heading');
  let level = 0;
  for (const e of panel.querySelectorAll('h1,h2,h3,h4,h5,h6')) {
    if (!shown(e)) continue;
    const next = Number(e.tagName[1]);
    if (level && next > level + 1) found.push('heading jumps from h' + level + ' to h' + next + ' at ' + (e.id || e.textContent.trim().slice(0, 40)));
    level = next;
  }
  for (const e of panel.querySelectorAll('input, select, textarea')) if (!e.labels?.length && !e.getAttribute('aria-label')) found.push('no label ' + name(e));
  for (const e of panel.querySelectorAll('button, a[href], summary')) {
    if (!shown(e)) continue;
    if (!e.textContent.trim() && !e.getAttribute('aria-label')) found.push('no name ' + name(e));
    const box = e.getBoundingClientRect();
    if (e.tagName === 'BUTTON' && (box.height < 43.5 || box.width < 43.5)) found.push('small target ' + name(e) + ' ' + Math.round(box.width) + 'x' + Math.round(box.height));
  }
  const walker = document.createTreeWalker(panel, NodeFilter.SHOW_TEXT);
  const seen = new Set();
  while (walker.nextNode()) {
    const e = walker.currentNode.parentElement;
    if (!walker.currentNode.textContent.trim() || seen.has(e) || !shown(e) || e.closest('[disabled], [aria-disabled=true], option, script, style')) continue;
    seen.add(e);
    const style = getComputedStyle(e), back = behind(e), ink = rgba(style.color);
    const front = back.map((v, i) => v + (ink[i] - v) * ink[3] / 255);
    const [a, b] = [light(front), light(back)].sort((x, y) => y - x);
    const size = parseFloat(style.fontSize), big = size >= 24 || size >= 18.66 && Number(style.fontWeight) >= 700;
    const ratio = (a + .05) / (b + .05);
    if (ratio < (big ? 3 : 4.5)) found.push('contrast ' + ratio.toFixed(2) + ' ' + name(e) + ' "' + walker.currentNode.textContent.trim().slice(0, 30) + '"');
    // A one-pixel box is text kept for screen readers only.
    if (e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1 && ['hidden', 'clip'].includes(style.overflowX)) found.push('clipped text ' + name(e));
  }
  return found;
}"""
GROW = """panel => {
  const all = [panel, ...panel.querySelectorAll('*')], sizes = all.map(e => parseFloat(getComputedStyle(e).fontSize));
  all.forEach((e, i) => e.style.fontSize = sizes[i] * 2 + 'px');
}"""
SHRINK = "panel => [panel, ...panel.querySelectorAll('*')].forEach(e => e.style.removeProperty('font-size'))"
WIDE = "panel => panel.scrollWidth > panel.clientWidth || panel.getBoundingClientRect().right > innerWidth || document.documentElement.scrollWidth > innerWidth"


def open_section(page, key):
    """Open one section from the black menu; the portal shows one at a time."""
    if key == "overview":
        page.locator("#home-section-link:not([hidden])").evaluate("link => link.click()")
        expect(page.locator("#workspace-state-card")).to_be_visible()
        return
    page.locator(f"#workspace-nav a[href='#{key}']:not([hidden])").evaluate("link => link.click()")
    expect(page.locator(f"#{key}-title")).to_be_visible()


def offered(page, key):
    """Whether the menu offers a section to this person in this company."""
    expect(page.locator("#workspace")).to_have_attribute("aria-busy", "false")
    return page.locator(f"#workspace-nav a[href='#{key}']:not([hidden])").count() == 1


def walk(page, screenshots=None):
    """Load every section of the menu once, then check it at each width and theme."""
    problems = []
    twice = page.evaluate("() => [...document.querySelectorAll('[id]')].map(e => e.id).filter((id, i, all) => all.indexOf(id) !== i)")
    problems += ["duplicate id " + name for name in twice]
    keys = page.locator("#workspace-nav a[data-view][href^='#']:not([hidden]):not(#home-section-link)").evaluate_all("links => links.map(link => link.hash.slice(1))")
    assert len(keys) > 12, keys
    places = []
    for key in keys:
        # An answer of the server may take a section out of the menu.
        if not offered(page, key):
            continue
        open_section(page, key)
        assert page.locator("#workspace > section:visible, #workspace > div:visible").count() == 1, ("one section per screen", key)
        for name in page.locator(PANELS).evaluate_all("all => all.filter(e => e.checkVisibility()).map(e => e.id)"):
            places.append((key, name))
            panel = page.locator("#" + name)
            load = panel.locator("button[id$='-load'], button[id$='-refresh']").first
            if load.count() and load.is_visible() and load.is_enabled():
                load.click()
                page.wait_for_load_state("networkidle")
            if panel.get_attribute("aria-busy") is not None:
                expect(panel).to_have_attribute("aria-busy", "false")
    for key, name in places:
        if not offered(page, key):
            continue
        open_section(page, key)
        panel = page.locator("#" + name)
        if not panel.is_visible():
            continue
        for width, scheme in VIEWS:
            page.set_viewport_size({"width": width, "height": 900})
            page.emulate_media(color_scheme=scheme)
            where = f"{name} {width} {scheme}: "
            problems += [where + found for found in panel.evaluate(AUDIT)]
            if panel.evaluate(WIDE):
                problems.append(where + "horizontal overflow")
            if screenshots:
                panel.screenshot(path=screenshots / f"{name}-{width}-{scheme}.png")
            panel.evaluate(GROW)
            if panel.evaluate(WIDE):
                problems.append(where + "horizontal overflow at 200% text")
            panel.evaluate(SHRINK)
    page.emulate_media(color_scheme="light")
    page.set_viewport_size({"width": 1440, "height": 1000})
    return [name for _, name in places], problems
