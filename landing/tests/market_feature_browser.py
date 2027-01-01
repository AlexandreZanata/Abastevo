"""Exercise the homepage SVG against the original Senatran edition."""

import gzip
import json
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect

ROOT = Path(__file__).resolve().parents[2]


def check_homepage(browser, origin):
    directory = ROOT / "backend/internal/modules/market/snapshot/data"
    edition = json.loads((directory / "manifest.json").read_bytes())
    with gzip.open(directory / (edition["sha256"] + ".json.gz")) as file:
        places = json.load(file)["places"]
    year, month = edition["month"].split("-")
    months = "janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro"
    source = f"Senatran · {months.split()[int(month) - 1]} de {year}"
    mesh = json.loads((ROOT / "landing/content/market-geometry/BR.json").read_bytes())
    errors = []

    def check(page, code):
        state = places[code]
        annual = state["annual"]
        growth = annual["percent"]
        change = f"{abs(growth):.2f}".rstrip("0").rstrip(".").replace(".", ",")
        prefix = "+" if growth > 0 else "−" if growth < 0 else ""
        direction = "up" if growth > 0 else "down" if growth < 0 else "flat"
        info = page.locator(".mf-panel")
        expect(info.locator(".mf-title")).to_contain_text(state["name"])
        expect(info.locator(".mf-total strong")).to_have_text(
            f"{state['total']:,}".replace(",", ".")
        )
        expect(info.locator(".mf-total b")).to_have_text(prefix + change + "%")
        expect(info.locator(".mf-total [data-direction]")).to_have_attribute(
            "data-direction", direction
        )
        expect(info.locator(".mf-source")).to_have_text(source)
        expect(info.locator("select")).to_have_value(code)

    def interact(width, height):
        touch = width < 600
        page = browser.new_page(
            base_url=origin,
            has_touch=touch,
            is_mobile=touch,
            viewport={"width": width, "height": height},
            reduced_motion="reduce" if touch else "no-preference",
        )
        page.on("pageerror", lambda error: errors.append(str(error)))
        requests = []
        page.on("request", lambda req: requests.append(urlsplit(req.url).path))
        page.goto("/")
        page.evaluate("document.fonts.ready")
        stage = page.locator(".mf-stage")
        page.locator(".market-feature").evaluate(
            "el=>el.scrollIntoView({block:'center',behavior:'instant'})"
        )
        expect(stage).to_be_visible(timeout=15000)
        stage.evaluate("el=>el.scrollIntoView({block:'center',behavior:'instant'})")
        paths = page.locator("#mf-land path")
        assert (
            paths.evaluate_all(
                "ps=>Object.fromEntries(ps.map(p=>[p.id.slice(3), p.getAttribute('d')]))"
            )
            == mesh["paths"]
        )
        assert sum("market-geo-" in path for path in requests) == 1
        assert not any(
            "market-pro." in path or "/v1/market/" in path for path in requests
        )
        requests.clear()
        select = page.get_by_label("Brasil ou estado")
        pin = page.locator(".mf-pin")
        check(page, "BR")
        if width > 912:
            expect(page.locator(".mf-choice")).to_contain_text("Brasil")
            expect(page.locator(".mf-click")).to_be_visible()
            expect(page.locator(".mf-tools button")).to_be_hidden()
            panel_height = page.locator(".mf-panel").bounding_box()["height"]
        expect(pin).to_be_hidden()
        assert page.evaluate("document.documentElement.scrollWidth<=innerWidth")
        # Collect points from the marker, then use actual hit testing and pointer
        # events. A synthetic dispatch on a path would miss intercepting layers.
        points = {}
        for code in mesh["paths"]:
            select.select_option(code)
            check(page, code)
            if width > 912:
                expect(page.locator(".mf-choice")).to_contain_text(code)
                expect(page.locator(".mf-click")).to_be_hidden()
                expect(page.locator(".mf-tools button")).to_be_visible()
                assert page.locator(".mf-panel").bounding_box()["height"] == panel_height
            expect(page.locator(".mf-selected")).to_have_attribute(
                "href", "#mf-" + code
            )
            points[code] = pin.evaluate(
                """(el,id)=>{
              const q=new DOMPoint(0,0).matrixTransform(el.getScreenCTM());
              const path=document.getElementById('mf-'+id);
              const local=q.matrixTransform(path.getScreenCTM().inverse());return [local.x,local.y,path.isPointInFill(local)];
            }""",
                code,
            )
            assert points[code][2], code
        select.select_option("BR")
        stage.evaluate("el=>el.scrollIntoView({block:'center',behavior:'instant'})")
        offset = page.evaluate("scrollY")

        # Reproject after select_option scrolls the native control into view.
        def hit(code, point=None):
            x, y = page.locator(".mf-map").evaluate(
                """(el,pt)=>{
              const p=new DOMPoint(...pt).matrixTransform(el.getScreenCTM());
              return [p.x,p.y]
            }""",
                point or points[code][:2],
            )
            assert (
                page.evaluate("p=>document.elementFromPoint(...p)?.id", [x, y])
                == "mf-" + code
            ), code
            if touch:
                page.touchscreen.tap(x, y)
            else:
                page.mouse.click(x, y)
            check(page, code)
            assert page.evaluate("scrollY") == offset

        for code in ("MT", "SP", "DF"):
            hit(code)
        page.locator(".mf-tools button").click()
        check(page, "BR")
        expect(pin).to_be_hidden()
        expect(page.locator(".mf-tip")).to_be_hidden()
        stage.evaluate("el=>el.scrollIntoView({block:'center',behavior:'instant'})")
        offset = page.evaluate("scrollY")
        if not touch:
            xy = page.locator(".mf-map").evaluate(
                """(el,pt)=>{
              const p=new DOMPoint(...pt).matrixTransform(el.getScreenCTM());return [p.x,p.y]
            }""",
                points["MT"][:2],
            )
            page.mouse.move(*xy)
            expect(page.locator(".mf-tip")).to_have_text("Mato Grosso · MT")
            check(page, "BR")
        for code in [*mesh["paths"], "MT", "SP", "SP", "DF"]:
            hit(code)
        hit("GO", [1008, 866])
        page.locator(".mf-df").click()
        check(page, "DF")
        select.focus()
        select.press("Home")
        check(page, "BR")
        select.press("ArrowDown")
        check(page, "AC")
        assert not [
            path for path in requests if path.startswith("/v1/") or "market" in path
        ], requests
        if width > 912:
            page.reload()
            expect(select).to_have_value("BR")
            check(page, "BR")
            expect(pin).to_be_hidden()
        page.close()

    interact(1440, 900)
    interact(320, 740)

    for fault in ("offline", "month", "total", "path", "script"):
        page = browser.new_page(base_url=origin, java_script_enabled=fault != "script")
        page.on("pageerror", lambda error: errors.append(str(error)))

        def intercept(route, fault=fault):
            if fault == "offline":
                return route.abort()
            data = route.fetch().json()
            if fault == "month":
                data["month"] = "invalid"
            elif fault == "total":
                data["rows"][0]["total"] += 1
            else:
                del data["paths"]["DF"]
            route.fulfill(json=data)

        page.route("**/market-geo-BR.*.json", intercept)
        page.goto("/")
        page.locator(".market-feature").scroll_into_view_if_needed()
        expect(page.locator(".mf-links a")).to_have_count(2)
        if fault == "script":
            expect(page.locator(".mf-tools")).to_be_hidden()
            expect(page.locator(".mf-stage")).to_be_hidden()
            expect(page.locator(".mf-source")).to_have_text(source)
        else:
            expect(page.locator(".mf-stage")).to_have_count(0, timeout=15000)
            check(page, "BR")
            page.locator(".mf-tools select").select_option("MT")
            check(page, "MT")
        page.close()
    assert not errors, errors
    print(
        "Home map and selector, 27 states, touch, keyboard and fallbacks passed.",
        flush=True,
    )
