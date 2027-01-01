"""Audit a synthetic stock card in Chrome over loopback HTTPS and disposable PostGIS."""
import argparse
import os
import uuid
from pathlib import Path

from browser import EXPORT_STORAGE, answer_json, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_review import capture
from playwright.sync_api import expect


def exercise(page, origin, dsn, shots):
    base, headers = setup(page, origin, dsn)
    card = page.locator("#fiscal-stock-card")
    rows = page.locator("#fiscal-stock-movements > li")
    inventory = page.locator("#fiscal-inventory")
    sku = "FILTRO-AR-01"
    bulk = "FILTRO-02"

    def field(key):
        return page.locator("#fiscal-stock-" + key)

    def item(key):
        return page.locator(f'#fiscal-items button[data-stock-sku="{key}"]')

    def post(kind, **fields):
        op = str(uuid.uuid4())
        body = dict(fields, kind=kind, operation_id=op, schema_version=1)
        r = page.context.request.post(base + "entries/post", headers=headers, data=body, max_redirects=0)
        assert r.status == 200 and answer_json(r) == {"operation_id": op, "replayed": False}
        return op

    def refresh():
        with page.expect_response(base + "overview/read") as view:
            page.locator("#fiscal-load").click()
        assert view.value.status == 200
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")
        if not inventory.evaluate("host => host.open"):
            inventory.locator("summary").first.click()

    def read(trigger, code, revision, cursor=""):
        with page.expect_response(base + "stock/history") as seen:
            trigger.click()
        r = seen.value
        assert r.status == 200 and r.request.method == "POST" and r.headers.get("cache-control") == "no-store"
        query = {"sku": code, "revision": revision}
        if cursor:
            query["cursor"] = cursor
        assert r.request.post_data_json == query
        assert code not in page.url
        result = answer_json(r)
        expect(card).to_be_visible()
        expect(field("title")).to_contain_text(code)
        expect(field("title")).to_be_focused()
        expect(rows).to_have_count(len(result["movements"]))
        assert rows.evaluate_all("els => els.map(el => Number(el.dataset.revision))") == [m["revision"] for m in result["movements"]]
        return result

    print("Checking a full return after a purchase changed the average cost", flush=True)
    post("PURCHASE", sku=sku, unit="UN", quantity_milli=10000, amount_centavos=32000)
    sale = post("SALE", sku=sku, unit="UN", quantity_milli=2000, amount_centavos=13000)
    post("PURCHASE", sku=sku, unit="UN", quantity_milli=2000, amount_centavos=8400)
    post("RETURN", original_id=sale)
    refresh()
    data = read(item(sku), sku, 4)
    assert data["closing_quantity_milli"] == 12000 and data["closing_value_centavos"] == 40400
    assert data["movements"][0]["cost_centavos"] == -6400
    expect(rows.first).to_contain_text("Devolução de venda")
    expect(rows.first).to_contain_text(sale)
    expect(field("closing")).to_contain_text("404,00")
    expect(field("older")).to_be_hidden()
    expect(field("newer")).to_be_hidden()
    if shots:
        capture(page, shots, "stock-card", "extrato")
    for width in (360, 390, 1440):
        page.set_viewport_size({"width": width, "height": 860})
        assert card.evaluate("c => c.scrollWidth <= c.clientWidth + 1")
    page.emulate_media(media="print")
    expect(card).to_be_hidden()
    page.emulate_media(media="screen")
    field("close").click()
    expect(item(sku)).to_be_focused()
    expect(rows).to_have_count(0)

    print("Verifying older and newer windows across another purchase", flush=True)
    post("PURCHASE", sku=bulk, unit="UN", quantity_milli=3000, amount_centavos=300)
    sold = post("SALE", sku=bulk, unit="UN", quantity_milli=1000, amount_centavos=250)
    post("PURCHASE", sku=bulk, unit="UN", quantity_milli=1000, amount_centavos=700)
    post("RETURN", original_id=sold)
    for revision in range(4, 53):
        post("COUNT", sku=bulk, unit="UN", quantity_milli=4000, expected_revision=revision)
    refresh()
    first = read(item(bulk), bulk, 53)
    assert first["more"] and first["opening_value_centavos"] == 900
    expect(rows).to_have_count(50)
    expect(rows.last).to_contain_text(sold)
    post("PURCHASE", sku=bulk, unit="UN", quantity_milli=1000, amount_centavos=500)
    second = read(field("older"), bulk, 53, first["next_cursor"])
    assert second["closing_value_centavos"] == first["opening_value_centavos"] and not second["more"]
    expect(field("page")).to_contain_text("Página 2")
    expect(field("older")).to_be_hidden()
    expect(rows).to_have_count(3)
    back = read(field("newer"), bulk, 53)
    assert first["movements"] == back["movements"]
    expect(field("page")).to_contain_text("Página 1")
    refresh()
    expect(card).to_be_hidden()
    expect(rows).to_have_count(0)
    current = read(item(bulk), bulk, 54)
    assert current["closing_value_centavos"] == 1500
    inventory.locator("summary").first.click()
    expect(rows).to_have_count(0)
    print("Checking an exact SKU beyond the first 100 items and a known zero", flush=True)
    # This item sorts after the two stock cards above and 98 other SKUs.
    lookup = "VEDACAO-101"
    for i in range(98):
        post("PURCHASE", sku=f"BASE-{i:03d}", unit="UN", quantity_milli=1000, amount_centavos=100)
    post("PURCHASE", sku=lookup, unit="KG", quantity_milli=2500, amount_centavos=12500)
    post("SALE", sku=lookup, unit="KG", quantity_milli=2500, amount_centavos=15000)
    refresh()
    expect(item(lookup)).to_have_count(0)
    expect(inventory.locator("summary").first).to_contain_text("100 nesta página")
    screen = page.locator("#fiscal-items")
    expect(screen.locator("button[data-stock-sku]")).to_have_count(100)
    inventory_text = screen.inner_text()
    search = field("sku")
    found = field("found")

    def control(name):
        return page.locator("#fiscal-" + name)

    def seek(box, code, status=200):
        box.fill(code)
        calls = []

        def observe(req):
            if req.url.startswith(base):
                calls.append(req.url)

        page.on("request", observe)
        try:
            with page.expect_response(base + "stock/read") as seen:
                box.press("Enter")
            r = seen.value
            expect(control("panel")).to_have_attribute("aria-busy", "false")
            assert calls == [base + "stock/read"]
            assert r.status == status and r.request.method == "POST" and r.headers.get("cache-control") == "no-store"
            assert r.request.post_data_json == {"sku": code}
            assert code not in page.url
            return answer_json(r)
        finally:
            page.remove_listener("request", observe)

    assert seek(search, "NAO-CADASTRADO", 404)["error"]["code"] == "NOT_FOUND"
    expect(field("status")).to_contain_text("Produto não encontrado")
    empty = {"sku": lookup, "unit": "KG", "quantity_milli": 0, "value_centavos": 0, "revision": 2}
    assert seek(search, lookup) == empty
    assert screen.inner_text() == inventory_text
    expect(found).to_contain_text(lookup)
    button = found.locator(f'button[data-stock-sku="{lookup}"]')
    assert read(button, lookup, 2)["closing_quantity_milli"] == 0
    field("close").click()
    expect(button).to_be_focused()
    field("count").click()
    expect(control("quantity")).to_be_focused()
    expect(control("kind")).to_have_value("COUNT")
    expect(control("unit")).to_have_value("KG")
    expect(control("unit")).to_be_disabled()
    expect(control("initial")).to_be_hidden()
    expect(control("available")).to_contain_text("revisão 2")

    # Simulate incoming stock on a second session between lookup and count.
    post("PURCHASE", sku=lookup, unit="KG", quantity_milli=3000, amount_centavos=15000)
    control("quantity").fill("0")
    with page.expect_response(base + "entries/post") as refused:
        control("post").click()
    assert refused.value.status == 409 and answer_json(refused.value)["error"]["code"] == "STOCK_CHANGED"
    assert refused.value.request.post_data_json["expected_revision"] == 2
    expect(control("status")).to_contain_text("Atualize")
    expect(control("retry")).to_be_hidden()
    refresh()
    expect(item(lookup)).to_have_count(0)
    current = {**empty, "quantity_milli": 3000, "value_centavos": 15000, "revision": 3}
    assert seek(search, lookup) == current
    page.emulate_media(media="print")
    expect(found).to_be_hidden()
    expect(field("search")).to_be_hidden()
    page.emulate_media(media="screen")
    for width in (360, 390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert found.evaluate("c => c.scrollWidth <= c.clientWidth + 1")
        if shots and width != 360:
            # Include the search form, omit all surrounding records.
            top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
            inventory.evaluate("(el, top) => scrollBy(0, el.getBoundingClientRect().top - top)", top)
            box, result = inventory.bounding_box(), found.bounding_box()
            bottom = result["y"] + result["height"]
            assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
            assert bottom + 10 <= 900
            page.screenshot(path=shots / f"empresas-fiscal-busca-{width}.png", clip={
                "x": box["x"] - 10, "y": box["y"], "width": box["width"] + 20,
                "height": bottom - box["y"] + 10})
    control("kind").select_option("COUNT")
    assert seek(control("sku"), lookup) == current
    expect(control("available")).to_contain_text("revisão 3")
    expect(control("unit")).to_have_value("KG")
    expect(control("initial")).to_be_hidden()
    assert read(control("count-card"), lookup, 3)["closing_quantity_milli"] == 3000
    field("close").click()
    expect(control("count-card")).to_be_focused()
    expect(control("available")).to_contain_text("revisão 3")
    control("quantity").fill("2")
    with page.expect_response(base + "entries/post") as counted, page.expect_response(base + "overview/read") as updated:
        control("post").click()
    command = counted.value.request.post_data_json
    assert counted.value.status == 200 and command["kind"] == "COUNT" and command["sku"] == lookup
    assert command["quantity_milli"] == 2000 and command["unit"] == "KG" and command["expected_revision"] == 3
    assert updated.value.status == 200
    expect(control("panel")).to_have_attribute("aria-busy", "false")
    if not inventory.evaluate("host => host.open"):
        inventory.locator("summary").first.click()
    assert seek(search, lookup) == {**current, "quantity_milli": 2000, "value_centavos": 10000, "revision": 4}
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE"} for key in os.environ):
        raise SystemExit("Require clean local settings, tracing off, disposable PostGIS and assertions enabled")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None,
                                       lambda page, origin, target: exercise(page, origin, target, args.screenshots)))
    print("PASS: merchandise stock, historical valuation, navigation, off-page lookup, known zero and concurrent count")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - keep credentials and private responses out of diagnostics
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Stock check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
