"""Test product declarations through the local company panel using synthetic data only."""
import sys
import tempfile
import uuid
from pathlib import Path
from xml.etree import ElementTree as ET

from playwright.sync_api import expect

from browser import answer_json


def check_goods(archive, response):
    # Local pinned schemas only. Never parse a user XML or sign the fixture.
    sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts/fiscal_schemas"))
    try:
        import synthetic
        import verify
    finally:
        sys.path.pop(0)
    profile, draft = response["profile"], response["draft"]
    model, amount = draft["model"], draft["amount_centavos"]
    assert response["issuance"] == "BLOCKED" and draft["quantity_milli"] == 1000 and response["unit"] == "UN"
    money = f"{amount // 100}.{amount % 100:02}"
    root = ET.fromstring(synthetic.fixture(model))
    ns = synthetic.NFE
    for key, value in {
            "xProd": profile["description"], "NCM": profile["ncm"], "orig": profile["origin"],
            "cEAN": profile["gtin"], "cEANTrib": profile["gtin"], "cProd": response["sku"],
            "uCom": response["unit"], "uTrib": response["unit"], "qCom": "1.0000", "qTrib": "1.0000",
            "vUnCom": money, "vUnTrib": money, "vProd": money, "vPag": money, "vNF": money}.items():
        fields = list(root.iter(ns + key))
        assert len(fields) == (2 if key == "vProd" else 1)
        for field in fields:
            field.text = value
    if profile["cest"]:
        prod = next(root.iter(ns + "prod"))
        field = ET.Element(ns + "CEST")
        field.text = profile["cest"]
        prod.insert(list(prod).index(prod.find(ns + "NCM")) + 1, field)
    document = ET.tostring(root, encoding="utf-8")
    synthetic.guard(document, model)
    with tempfile.TemporaryDirectory() as scratch:
        schema = verify.extract(verify.local(archive), Path(scratch))
        verify.expect(schema, document, valid=True)
        for key, invalid in (("NCM", "8421230"), ("orig", "9"), ("cEAN", "01234"), ("xProd", "x" * 121)):
            bad = ET.fromstring(document)
            next(bad.iter(ns + key)).text = invalid
            verify.expect(schema, ET.tostring(bad, encoding="utf-8"), valid=False)
    print(f"PASS: model {model}, browser profile in a synthetic fixture and four negative XSD controls", flush=True)


def exercise_products(page, base, headers, command, sku, goods, first, service, archive, capture):
    print("Checking depleted stock and two open merchandise drafts", flush=True)
    code = sku["sku"]
    request = page.context.request
    read = base + "products/read"
    save = base + "products/save"
    panel = page.locator("#fiscal-product")
    assert request.post(read, data={"draft_id": service}, headers=headers, max_redirects=0).status == 404

    def field(key):
        return page.locator("#fiscal-product-" + key)

    def select(button, lookup, revision):
        with page.expect_response(read) as seen:
            button.click()
        reply = seen.value
        assert reply.status == 200 and reply.request.post_data_json == lookup and reply.headers["cache-control"] == "no-store"
        assert answer_json(reply)["issuance"] == "BLOCKED" and answer_json(reply)["revision"] == revision
        expect(panel).to_be_visible()
        expect(panel).to_contain_text("Emissão bloqueada")
        expect(field("status")).to_contain_text(f"Revisão {revision}")
        expect(field("confirm")).not_to_be_checked()
        return answer_json(reply)

    def draft_button(key):
        return page.locator(f'#fiscal-drafts button[data-draft-id="{key}"]')

    def load():
        page.locator("#fiscal-load").click()
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")

    def expanded(name):
        section = page.locator("#fiscal-" + name)
        if not section.evaluate("el => el.open"):
            section.locator("summary").first.click()

    expanded("inventory")
    stock = page.locator(f'#fiscal-items button[data-sku="{code}"]')
    missing = select(stock, {"sku": code}, 0)
    assert missing == {"sku": code, "unit": "UN", "revision": 0, "status": "MISSING", "issuance": "BLOCKED"}
    profile = {"description": "Filtro de óleo & acessórios (teste)", "origin": "0", "ncm": "84212300", "gtin": "SEM GTIN", "cest": ""}
    expect(field("origin")).to_have_value("")
    expect(field("save")).to_be_disabled()
    field("description").fill(profile["description"])
    field("origin").select_option("0")
    for name, invalid in (("ncm", "00000000"), ("cest", "123"), ("gtin", "00000018")):
        field(name).fill(invalid)
        assert not field(name).evaluate("el => el.validity.valid")
        field(name).fill("")
    field("ncm").fill(profile["ncm"])
    field("no-gtin").check()
    expect(field("gtin")).to_be_disabled()
    field("confirm").check()
    field("cest").fill("0100100")
    expect(field("confirm")).not_to_be_checked()
    expect(field("fields")).to_contain_text("0100100")
    field("cest").fill("")
    field("confirm").check()
    with page.expect_response(save) as receipt, page.expect_response(read) as updated:
        field("save").click()
    sent = receipt.value.request.post_data_json
    assert receipt.value.status == 200 and receipt.value.headers["cache-control"] == "no-store"
    assert sent == {"schema_version": 1, "operation_id": str(uuid.UUID(sent["operation_id"])), "sku": code,
                    "expected_revision": 0, "profile": profile}
    assert answer_json(updated.value)["profile"] == profile and answer_json(updated.value)["revision"] == 1
    expect(field("status")).to_contain_text("Revisão 1")
    expect(field("confirm")).not_to_be_checked()
    field("close").click()
    expect(field("description")).to_have_value("")
    command("cash/record", kind="SETTLE", entry_id=goods, revision=1, amount_centavos=500, method="CASH",
            reference="TEST-" + uuid.uuid4().hex[:12].upper())
    command("entries/post", kind="PURCHASE", amount_centavos=1300, **sku)
    sale = command("entries/post", kind="SALE", amount_centavos=2900, **sku)
    second = command("drafts/create", sale_id=sale, model="65")
    load()
    expanded("documents")
    expect(page.locator("#fiscal-drafts button[data-draft-id]")).to_have_count(2)
    actual = select(draft_button(first), {"draft_id": first}, 1)
    assert actual["profile"] == profile and actual["draft"] == {
        "draft_id": first, "model": "55", "sale_id": goods, "quantity_milli": 1000, "amount_centavos": 2500}
    expect(field("summary")).to_contain_text("R$ 25,00")
    expect(field("no-gtin")).to_be_checked()
    assert actual["ncm_reference"] == {"edition": "2026-12-10", "listed": True}
    expect(field("summary")).to_contain_text("NCM na lista do MDIC de 10/12/2026")
    expect(field("summary")).to_contain_text("Consta na lista")
    expect(field("fields")).not_to_contain_text("MDIC")
    if archive:
        check_goods(archive, actual)
    if capture:
        capture(page)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")

    print("Checking stale editor after another company member updates the profile", flush=True)
    changed = dict(profile, ncm="01234567", description="Filtro revisado", gtin="00000017", cest="0100100")
    command("products/save", sku=code, expected_revision=1, profile=changed)
    field("description").fill("Tentativa desatualizada")
    field("confirm").check()
    with page.expect_response(save) as stale:
        field("save").click()
    assert stale.value.status == 409 and answer_json(stale.value)["error"]["code"] == "CONFLICT"
    expect(page.locator("#fiscal-status")).to_contain_text("declaração do produto mudou")
    expect(panel).to_be_hidden()
    expect(field("description")).to_have_value("")
    expect(page.locator("#fiscal-retry")).to_be_hidden()
    load()
    expanded("documents")
    actual = select(draft_button(second), {"draft_id": second}, 2)
    assert actual["profile"] == changed and actual["draft"] == {
        "draft_id": second, "model": "65", "sale_id": sale, "quantity_milli": 1000, "amount_centavos": 2900}
    expect(field("summary")).to_contain_text("R$ 29,00")
    assert actual["ncm_reference"] == {"edition": "2026-12-10", "listed": False}
    expect(field("summary")).to_contain_text("Não consta na lista")
    expect(field("ncm")).to_have_value("01234567")
    expect(field("gtin")).to_have_value("00000017")
    expect(field("cest")).to_have_value("0100100")
    if archive:
        check_goods(archive, actual)
    field("close").click()
    # Correct an open sale while the browser is displaying its product.
    # The SKU update is independent and may commit before the draft reload.
    select(draft_button(second), {"draft_id": second}, 2)
    command("entries/post", kind="RETURN", original_id=sale)
    field("ncm").fill("84212300")
    field("confirm").check()
    with page.expect_response(save) as accepted, page.expect_response(read) as ended:
        field("save").click()
    assert accepted.value.status == 200 and ended.value.status == 404
    expect(page.locator("#fiscal-status")).to_contain_text("Declaração registrada. Rascunho indisponível")
    expect(panel).to_be_hidden()
    expect(page.locator("#fiscal-retry")).to_be_hidden()
    load()
    expanded("inventory")
    actual = select(stock, {"sku": code}, 3)
    assert actual["profile"]["ncm"] == "84212300" and actual["ncm_reference"]["listed"] is True
    field("close").click()
    expanded("documents")
    command("entries/post", kind="RETURN", original_id=goods)
    with page.expect_response(read) as gone:
        draft_button(first).click()
    assert gone.value.status == 404 and answer_json(gone.value)["error"]["code"] == "NOT_FOUND"
    expect(panel).to_be_hidden()
    expect(page.locator("#fiscal-status")).to_contain_text("Produto ou rascunho indisponível")
    expect(field("summary")).to_have_text("")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    print("PASS: product profile, conflict, gross revenue, leading zeros and stale draft", flush=True)
