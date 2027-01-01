"""BUC-FIS-230 to 239 in Chrome, the real Go API and one disposable PostGIS database.

Every person, company and address here is synthetic. Build business-web first.
"""
import argparse
import os
import uuid
from pathlib import Path

from browser import EXPORT_STORAGE, answer_json, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_goods import TEST_CPF
from fiscal_review import capture
from panels import open_section
from playwright.sync_api import expect

COMPANY = "ZZBUYER0000140"


def exercise(page, origin, dsn, screenshots):
    base, headers = setup(page, origin, dsn)
    request = page.context.request

    def command(action, **fields):
        op = str(uuid.uuid4())
        response = request.post(base + action, headers=headers, max_redirects=0, data=dict(fields, schema_version=1, operation_id=op))
        assert response.status == 200 and answer_json(response) == {"operation_id": op, "replayed": False}, action
        return op

    def field(name):
        return page.locator("#parties-" + name)

    def goods(name):
        return page.locator("#fiscal-goods-" + name)

    def post(action, click, status=200):
        with page.expect_response(base + "parties/" + action) as seen:
            click()
        answer = seen.value
        assert answer.status == status and answer.headers["cache-control"] == "no-store", (action, answer.status)
        assert base.rstrip("/") + "/parties/" + action == answer.url
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return answer

    def find(text):
        field("query").fill(text)
        return answer_json(post("list", field("find").click))["items"]

    def fill(**values):
        for name, value in values.items():
            entry = field(name.replace("_", "-"))
            if entry.evaluate("el => el.tagName") == "SELECT":
                entry.select_option(value)
            else:
                entry.fill(value)

    def save(status=200):
        answer = post("save", field("save").click, status)
        sent = answer.request.post_data_json
        assert set(sent) == {"schema_version", "operation_id", "privacy_nonce", "party_id", "expected_revision", "party"}
        assert len({sent["operation_id"], sent["privacy_nonce"], sent["party_id"]}) == 3
        return sent

    legal = base.removesuffix("fiscal/") + "legal-entities/"
    created = request.post(legal + "create", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "COMPANY", "legal_name": "Oficina sintética",
        "identifier": "ZZTEST00000101",
        "establishment": {"declared_role": "HEAD_OFFICE", "trade_name": "Unidade de teste", "municipality_code": "5107925"}})
    assert created.status == 201
    entity, place = (created.json()[key] for key in ("legal_entity_id", "establishment_id"))
    item = {"sku": "MESA-01", "unit": "UN", "quantity_milli": 1000}
    command("entries/post", kind="PURCHASE", amount_centavos=1000, **item)
    command("products/save", sku="MESA-01", expected_revision=0,
            profile={"description": "Mesa de teste", "ncm": "94033000", "origin": "0", "cest": "", "gtin": "SEM GTIN"})
    sale = command("entries/post", kind="SALE", amount_centavos=2000, **item)
    draft = command("drafts/create", sale_id=sale, model="55")

    print("Checking the private registry: create, mask, search and one party for each document", flush=True)
    asked = []
    page.on("request", lambda r: asked.append(r.url) if "/fiscal/parties/" in r.url else None)
    page.locator("#fiscal-load").click()
    summary = page.locator("#fiscal-parties > summary")
    expect(summary).to_be_visible()
    summary.click()
    expect(field("draft")).to_be_hidden()
    expect(field("form")).to_be_hidden()
    assert not asked, "The registry was read before the member asked"
    assert find("") == []
    expect(field("status")).to_have_text("Nenhum cadastro ativo encontrado.")
    field("new").click()
    expect(field("form-title")).to_be_focused()
    fill(name="Pessoa Sintética", document="52998224724")
    assert not field("document").evaluate("el => el.validity.valid")
    fill(document=TEST_CPF)
    sent = save()
    person = sent["party_id"]
    assert sent["expected_revision"] == 0 and sent["party"] == {
        "role": "CUSTOMER", "name": "Pessoa Sintética", "document": TEST_CPF, "ie_indicator": "9", "state_registration": "",
        "street": "", "street_number": "", "complement": "", "district": "", "postal_code": "", "municipality_code": "", "supplier_id": ""}
    expect(field("form-title")).to_have_text("Cadastro · revisão 1")
    expect(field("status")).to_contain_text("Cadastro salvo")
    expect(field("rows")).to_contain_text("CPF ***.***.***-25")
    assert TEST_CPF not in field("rows").text_content()
    field("close").click()
    expect(field("form")).to_be_hidden()
    expect(field("document")).to_have_value("")
    field("new").click()
    fill(name="Outra Pessoa", document=TEST_CPF)
    save(409)
    expect(field("status")).to_contain_text("Outro cadastro ativo")
    expect(field("name")).to_have_value("Outra Pessoa")
    fill(role="BOTH", name="Compradora Sintética Ltda", document=COMPANY.lower(), street="Rua do comprador", street_number="2",
         district="Centro", postal_code="78890000")
    assert not field("municipality-code").evaluate("el => el.validity.valid")
    fill(municipality_code="5107925")
    expect(field("supplier")).to_be_visible()
    company = save()["party_id"]
    assert [row["name"] for row in find("529.982.247-25")] == ["Pessoa Sintética"]
    rows = find("compradora")
    assert [(row["party_id"], row["document_masked"]) for row in rows] == [(company, COMPANY)]
    assert [row["party_id"] for row in find("")] == [company, person]

    print("Checking the frozen customer of a draft and the comparison with a preview", flush=True)
    documents = page.locator("#fiscal-documents")
    documents.locator("summary").first.click()
    choice = page.locator(f'#fiscal-drafts button[data-party-draft="{draft}"]')
    answer = answer_json(post("draft", choice.click))
    assert answer == {"draft_id": draft, "model": "55", "choice": 0, "reserved": False}
    expect(field("draft-title")).to_be_focused()
    expect(field("draft-facts")).to_contain_text("Nenhum cliente escolhido")
    use = field("rows").locator(f'button[data-choose="{company}"]')
    sent = post("choose", use.click).request.post_data_json
    assert sent["party_id"] == company and sent["party_revision"] == 1 and sent["expected_choice"] == 0
    expect(field("draft-facts")).to_have_text(f"Compradora Sintética Ltda · CNPJ {COMPANY} · revisão 1")
    expect(field("draft-note")).to_have_text("")
    expect(use).to_be_hidden()
    if screenshots:
        capture(page, screenshots, "parties", "cadastro")
    for width in (360, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    assert not page.locator("#fiscal-parties").evaluate("el => [...el.querySelectorAll('input,select')].some(e => !e.labels.length)")

    # A later revision never reaches the draft.
    post("read", field("rows").locator("li", has_text="Compradora").get_by_role("button", name="Abrir cadastro").click)
    fill(street="Rua nova")
    assert save()["expected_revision"] == 1
    assert page.locator(f'#fiscal-drafts button[data-draft-id="{draft}"]').count() == 1
    page.locator(f'#fiscal-drafts button[data-draft-id="{draft}"]').click()
    goods("open").click()
    goods("entity").select_option(entity)
    goods("place").select_option(place)
    expect(goods("buyer-cnpj")).to_have_value("")
    post("draft", goods("buyer-fill").click)
    expect(goods("buyer-note")).to_contain_text("preenchidos")
    expect(goods("buyer-cnpj")).to_have_value(COMPANY)
    expect(goods("buyer-cnpj")).to_be_focused()
    expect(goods("buyer-street")).to_have_value("Rua do comprador")
    for name, value in {"scenario": "SIMPLES_RESALE_CASH_2026", "issued-at": "2026-12-22T11:00", "series": "1", "number": "7",
                        "numeric-code": "48261537", "issuer-ie": "000000001", "issuer-postal-code": "78890000",
                        "issuer-street": "Rua do emitente", "issuer-number": "1", "issuer-district": "Centro"}.items():
        (goods(name).select_option if name == "scenario" else goods(name).fill)(value)

    def preview(status):
        goods("confirm").check()
        with page.expect_response(base + "drafts/goods-preview") as seen:
            goods("submit").click()
        assert seen.value.status == status
        return answer_json(seen.value)

    goods("buyer-street").fill("Rua trocada")
    refused = preview(422)["error"]
    assert refused["details"] == [{"field": "buyer", "code": "DIFFERS_FROM_PARTY"}] and "Rua" not in str(refused)
    expect(goods("error")).to_contain_text("diferente do cliente escolhido")
    # The refusal keeps everything typed. Only the buyer needs a decision.
    expect(goods("issuer-street")).to_have_value("Rua do emitente")
    post("draft", goods("buyer-fill").click)
    expect(goods("buyer-street")).to_have_value("Rua do comprador")
    expect(goods("confirm")).not_to_be_checked()
    assert "<xLgr>Rua do comprador</xLgr>" in preview(200)["xml"]
    expect(goods("xml")).to_be_visible()

    print("Checking the permanent erasure and what leaves the page", flush=True)
    post("read", field("rows").locator("li", has_text="Compradora").get_by_role("button", name="Abrir cadastro").click)
    sent = post("erase", field("erase").click).request.post_data_json
    assert set(sent) == {"schema_version", "operation_id", "party_id", "expected_revision"} and sent["expected_revision"] == 2
    expect(field("status")).to_contain_text("Dados apagados")
    expect(field("draft-facts")).to_contain_text("apagados")
    expect(field("form")).to_be_hidden()
    assert "Compradora" not in page.locator("#fiscal-parties").text_content()
    refused = preview(422)["error"]
    assert refused["details"] == [{"field": "buyer", "code": "PARTY_ERASED"}]
    expect(goods("error")).to_contain_text("apagados")
    sent = post("choose", field("draft-remove").click).request.post_data_json
    assert "party_id" not in sent and sent["expected_choice"] == 1
    expect(field("draft-facts")).to_contain_text("Nenhum cliente escolhido")
    preview(200)
    field("draft-close").click()
    expect(choice).to_be_focused()
    open_section(page, "suppliers")
    open_section(page, "fiscal")
    expect(page.locator("#fiscal-parties")).not_to_have_attribute("open", "")
    expect(field("rows").locator("li")).to_have_count(0)
    summary.click()
    expect(field("query")).to_have_value("")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert "Sintética" not in page.title() and not any("?" in url or person in url or company in url for url in asked)
    assert "Pessoa" not in page.url and TEST_CPF not in page.url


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
    print("PASS: party registry, masked list, frozen customer, refused buyer and permanent erasure")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - prevent browser or database diagnostics leaking inputs
        trace, lines = exc.__traceback__, []
        while trace:
            lines.append(f"{Path(trace.tb_frame.f_code.co_filename).name}:{trace.tb_lineno}")
            trace = trace.tb_next
        raise SystemExit(f"{type(exc).__name__} at {' < '.join(reversed(lines))}") from None
