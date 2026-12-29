"""BUC-FIS-NFSE-REVIEW using a synthetic company on local HTTPS, Go and disposable PostGIS."""
import argparse
import os
import secrets
import uuid
from datetime import date
from pathlib import Path

from browser import EXPORT_STORAGE, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from playwright.sync_api import expect


def capture(page, directory):
    directory.mkdir(parents=True, exist_ok=True)
    panel = page.locator("#fiscal-review")
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
        page.set_viewport_size({"width": width, "height": panel.evaluate("el => el.offsetHeight") + top + 80})
        panel.evaluate("(el, top) => scrollBy(0, el.getBoundingClientRect().top - top)", top)
        box = panel.bounding_box()
        assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
        page.screenshot(path=directory / f"empresas-fiscal-conferencia-{width}.png", clip={
            "x": box["x"] - 10, "y": box["y"] - 10, "width": box["width"] + 20, "height": box["height"] + 20})


def exercise(page, origin, dsn, screenshots):
    base, headers = setup(page, origin, dsn)
    endpoint = base + "drafts/review"

    def command(action, **fields):
        op = str(uuid.uuid4())
        response = page.context.request.post(base + action, headers=headers, max_redirects=0,
                                             data=dict(fields, schema_version=1, operation_id=op))
        assert response.status == 200 and response.json() == {"operation_id": op, "replayed": False}
        return op

    def field(name):
        return page.locator("#fiscal-review-" + name)

    def choose(sale):
        page.locator("#fiscal-drafts li").filter(has_text=sale).get_by_role("button", name="Conferir NFS-e").click()
        for name in ("competence", "regime", "provider", "service", "code"):
            expect(field(name)).to_have_value("")
        expect(field("result")).to_be_hidden()
        expect(field("summary")).to_have_text("")
        expect(field("findings")).to_have_text("")
        expect(field("day")).to_have_text("")

    def fill():
        field("competence").fill("2026-11-01")
        expect(field("day")).to_contain_text("1 de novembro de 2026")
        field("regime").select_option("SIMPLES_ME_EPP")
        field("provider").fill("5107925")
        field("service").fill("5107925")
        field("code").fill("010101")

    def review(draft_id, status=200):
        with page.expect_response(endpoint) as seen:
            field("submit").click()
        response = seen.value
        assert response.request.method == "POST" and response.status == status
        assert response.headers.get("cache-control") == "no-store"
        assert response.request.post_data_json == dict(draft_id=draft_id, competence="2026-11-01", regime="SIMPLES_ME_EPP",
                                                       provider_city="5107925", service_city="5107925", service_code="010101")
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")
        return response.json()

    sale = command("entries/post", kind="SERVICE", amount_centavos=16500)
    draft = command("drafts/create", sale_id=sale, model="NFSE")
    command("cash/record", kind="SETTLE", entry_id=sale, revision=1, amount_centavos=5500, method="PIX",
            reference="TEST-" + secrets.token_hex(8).upper())
    other = command("entries/post", kind="SERVICE", amount_centavos=2300)
    another = command("drafts/create", sale_id=other, model="NFSE")
    product = dict(sku="FILTRO-01", unit="UN", quantity_milli=1000)
    command("entries/post", kind="PURCHASE", amount_centavos=1000, **product)
    goods = command("entries/post", kind="SALE", amount_centavos=2500, **product)
    command("drafts/create", sale_id=goods, model="55")

    print("Checking explicit inputs and gross service revenue after partial collection", flush=True)
    page.locator("#fiscal-load").click()
    page.locator("#fiscal-documents > summary").click()
    expect(page.locator("#fiscal-drafts li")).to_have_count(3)
    expect(page.locator("#fiscal-drafts button")).to_have_count(2)
    expect(page.locator("#fiscal-drafts li").filter(has_text=goods).locator("button")).to_have_count(0)
    choose(sale)
    for day in ("1999-12-31", "2100-01-01"):
        field("competence").fill(day)
        assert not field("competence").evaluate("el => el.validity.valid")
    fill()
    field("code").fill("000000")
    field("submit").click()
    assert not field("code").evaluate("el => el.validity.valid")
    field("code").fill("010101")
    result = review(draft)
    day = date.fromisoformat(result["review_day"])
    first = "NATIONAL_REVIEW" if day >= date(2026, 11, 1) else "FUTURE_COMPETENCE"
    assert result == dict(draft_id=draft, sale_id=sale, amount_centavos=16500, review_day=day.isoformat(), issuance="BLOCKED",
                          findings=[first, "VERIFY_CLASSIFICATION", "VERIFY_TAX_RULES", "VERIFY_CREDENTIALS"])
    expect(field("outcome")).to_be_visible()
    expect(field("outcome")).to_have_text("Emissão bloqueada · SEM VALOR FISCAL")
    expect(field("summary")).to_contain_text("R$ 165,00")
    expect(field("summary")).to_contain_text(day.strftime("%d/%m/%Y"))
    expect(field("findings").locator("li")).to_have_count(4)
    if screenshots:
        capture(page, screenshots)

    print("Checking edits, switching drafts and an independent concurrent correction", flush=True)
    field("service").fill("5103403")
    expect(field("result")).to_be_hidden()
    expect(field("summary")).to_have_text("")
    expect(field("findings")).to_have_text("")
    field("service").fill("5107925")
    assert review(draft) == result
    choose(other)
    fill()
    assert review(another)["amount_centavos"] == 2300
    expect(field("summary")).to_contain_text("R$ 23,00")
    field("close").click()
    expect(page.locator("#fiscal-review")).to_be_hidden()
    choose(other)
    fill()
    command("entries/post", kind="REVERSAL", original_id=other)
    assert review(another, 404)["error"]["code"] == "NOT_FOUND"
    expect(page.locator("#fiscal-status")).to_contain_text("Rascunho indisponível")
    expect(page.locator("#fiscal-status")).to_contain_text("SEM VALOR FISCAL")
    expect(page.locator("#fiscal-retry")).to_be_hidden()
    expect(field("provider")).to_have_value("")
    expect(field("summary")).to_have_text("")
    page.locator("#fiscal-load").click()
    expect(page.locator("#fiscal-drafts li")).to_have_count(2)
    expect(page.locator("#fiscal-drafts li").filter(has_text=other)).to_have_count(0)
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
    print("PASS: private service draft review, explicit fields, gross revenue, reset and concurrent correction")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Draft review failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
