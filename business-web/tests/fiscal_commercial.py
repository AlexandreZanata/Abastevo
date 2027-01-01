"""Exercise commercial sales with Chrome and the real loopback API on disposable PostGIS."""
import argparse
import hashlib
import os
import uuid
from functools import partial
from pathlib import Path

from browser import EXPORT_STORAGE, answer_json, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_print import closed, on_screen, open_by_keyboard
from fiscal_review import capture
from playwright.sync_api import expect


def exercise(page, origin, dsn, shots):
    with page.expect_response(origin + "/v1/org-access/contexts/read") as context:
        base, headers = setup(page, origin, dsn)
    current = answer_json(context.value)
    assert {"fiscal.ledger.manage", "fin.payment.record"}.issubset(current["permissions"])
    assert current["fiscal_document_preparation"] is True and "fiscal.document.prepare" not in current["permissions"]

    def command(path, status=200, **fields):
        answer = page.context.request.post(path, headers=headers, max_redirects=0,
                                           data=dict(fields, schema_version=1, operation_id=str(uuid.uuid4())))
        assert answer.status == status
        return answer_json(answer)

    legal = command(base.removesuffix("fiscal/") + "legal-entities/create", 201, kind="COMPANY",
                    legal_name="Oficina sintética", identifier="ZZTEST00000101",
                    establishment={"declared_role": "HEAD_OFFICE", "trade_name": "Unidade de teste", "municipality_code": "5107925"})
    for sku in ("MESA-01", "MESA-02"):
        command(base + "entries/post", kind="PURCHASE", sku=sku, unit="UN", quantity_milli=15000, amount_centavos=600)
        command(base + "products/save", sku=sku, expected_revision=0, profile={
            "description": "Exemplo " + sku, "ncm": "94033000", "origin": "0", "cest": "", "gtin": "SEM GTIN"})

    def field(key):
        return page.locator("#fiscal-" + key)

    def ready():
        expect(field("panel")).to_have_attribute("aria-busy", "false")

    def expand(name):
        section = field(name)
        expect(section).to_be_visible()
        if not section.evaluate("el => el.open"):
            section.locator(":scope > summary").click()

    field("load").click()
    expect(field("status")).to_have_text("Dados atualizados.")
    ready()
    for model, freight, paid in (("55", "0,05", "1,95"), ("65", "0", "1,90")):
        print("Checking commercial model", model, flush=True)
        expand("commercial")
        box = field("commercial-form")
        field("commercial-number").fill("81" + model)
        field("commercial-model").select_option(model)
        field("commercial-discount").fill("0,10")
        field("commercial-freight").fill(freight)
        for index, sku in enumerate(("MESA-01", "MESA-02", "MESA-01")):
            if index:
                field("commercial-add-item").click()
            item = box.get_by_role("group", name=f"Produto {index+1}", exact=True)
            item.get_by_label("Código do produto").fill(sku)
            item.get_by_label("Unidade").select_option("UN")
            item.get_by_label("Quantidade").fill("1")
            item.get_by_label("Valor bruto").fill("1" if index != 1 else "2")
        for index, (method, amount) in enumerate((("PIX", "2"), ("DEBIT_CARD", paid))):
            if index:
                field("commercial-add-payment").click()
            row = box.get_by_role("group", name=f"Pagamento {index+1}", exact=True)
            row.get_by_label("Meio de pagamento").select_option(method)
            row.get_by_label("Valor recebido").fill(amount)
        field("commercial-add-item").click()
        box.get_by_role("button", name="Remover Produto 4").click()
        expect(field("commercial-shares").locator("li")).to_have_count(3)
        page.emulate_media(media="print")
        expect(box).to_be_hidden()
        page.emulate_media(media="screen")
        for width in (390, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            added = field("commercial-add-item").bounding_box()
            label = box.get_by_text("Desconto total (R$)", exact=True).bounding_box()
            assert label["y"] - added["y"] - added["height"] >= 12, "The next field starts away from the button"
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if shots and model == "55":
            capture(page, shots, "commercial", "venda-comercial")
        with page.expect_event("dialog") as consent, page.expect_response(base + "entries/post") as sent:
            field("commercial-post").click()
        assert "MESA-01" in consent.value.message and "MESA-02" in consent.value.message and "Pix" in consent.value.message
        assert sent.value.status == 200, sent.value.status
        body = sent.value.request.post_data_json
        assert body["kind"] == "COMMERCIAL" and len(body["document"]["items"]) == 3
        ready()
        sale = body["operation_id"]
        expect(field("sale").locator(f'option[value="{sale}"]')).to_have_count(0)
        expand("history")
        lines = field("entries").locator("li").filter(has_text="Documento comercial " + sale)
        expect(lines).to_have_count(3)
        expect(lines.get_by_role("button", name="Devolução do cliente")).to_have_count(3)
        expect(lines.get_by_role("button")).to_have_count(3)
        expand("documents")
        row = field("drafts").locator("li").filter(has_text=sale)
        expect(row).to_have_count(1)
        expect(row.get_by_role("button", name="Trocar para")).to_have_count(0)
        print("Checking the ordered profiles and preview", model, flush=True)
        with page.expect_response(base + "products/read") as product:
            row.locator("button[data-draft-id]").click()
        assert product.value.status == 200
        doc = answer_json(product.value)["draft"]["document"]
        assert doc["total_centavos"] == (395 if model == "55" else 390)
        expect(field("product-summary")).to_contain_text("MESA-02")
        expect(field("product-summary")).to_contain_text("Cartão de débito")
        if shots and model == "55":
            capture(page, shots, "product-summary", "produtos-comerciais")
        field("goods-open").click()
        field("goods-entity").select_option(legal["legal_entity_id"])
        field("goods-place").select_option(legal["establishment_id"])
        field("goods-scenario").select_option("SIMPLES_RESALE_CASH_2026")
        inputs = {"issued-at": "2026-12-22T11:00", "series": "1", "number": "7", "numeric-code": "48261537",
                  "issuer-ie": "000000001", "issuer-postal-code": "78890000", "issuer-street": "Rua de teste",
                  "issuer-number": "1", "issuer-district": "Centro"}
        if model == "55":
            inputs.update({"buyer-cnpj": "ZZBUYER0000140", "buyer-postal-code": "78890000",
                           "buyer-street": "Rua do comprador", "buyer-number": "2", "buyer-district": "Centro"})
        for key, value in inputs.items():
            field("goods-" + key).fill(value)
        field("goods-confirm").check()
        with page.expect_response(base + "drafts/goods-preview") as preview:
            field("goods-submit").click()
        assert preview.value.status == 200, preview.value.status
        assert preview.value.request.post_data_json["document_items"] == [
            {k: item[k] for k in ("sale_id", "sku", "product_revision")} for item in doc["items"]]
        result = answer_json(preview.value)
        assert result["issuance"] == "BLOCKED" and not result["signed"] and not result["reserved"]
        assert result["document"] == doc and result["amount_centavos"] == doc["total_centavos"]
        xml = result["xml"]
        assert xml.count("<det ") == 3 and xml.count("<detPag>") == 2
        assert hashlib.sha256(xml.encode()).hexdigest() == result["sha256"]
        expect(field("goods-result")).to_be_visible()
        assert field("goods-xml").text_content() == xml
        assert field("goods-result").locator("a,img,svg,canvas,iframe,object").count() == 0
        closed(page, "#fiscal-goods")
        open_by_keyboard(page, "#fiscal-goods")
        expect(field("goods-print-sheets")).to_contain_text("SEM VALOR FISCAL")
        expect(field("goods-print-sheets")).to_contain_text("3,95" if model == "55" else "3,90")
        on_screen(page, "#fiscal-goods")
        field("goods-close").click()
        closed(page, "#fiscal-goods")
        field("load").click()
        ready()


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
    scenario = partial(exercise, shots=args.screenshots)
    with disposable_database() as dsn:
        run(dsn, partial(checks, channel="chrome" if args.chrome else None, scenario=scenario))
    print("PASS: commercial sale, repeated SKU, allocation, split payments, one draft and complete preview in both models")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Commercial check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
