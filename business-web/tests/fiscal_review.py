"""BUC-FIS-NFSE-REVIEW using a synthetic company on local HTTPS, Go and disposable PostGIS."""
import argparse
import hashlib
import os
import secrets
import subprocess
import tempfile
import uuid
from datetime import date
from pathlib import Path
from zipfile import ZipFile

from browser import EXPORT_STORAGE, answer_json, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_goods import exercise_goods
from fiscal_print import A4, closed, many_pages, open_by_keyboard, representation
from fiscal_product import exercise_products
from panels import open_section
from playwright.sync_api import expect


def capture(page, directory, panel_id="review", file_label="conferencia"):
    directory.mkdir(parents=True, exist_ok=True)
    panel = page.locator("#fiscal-" + panel_id)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
        page.set_viewport_size({"width": width, "height": panel.evaluate("el => el.offsetHeight") + top + 80})
        panel.evaluate("(el, top) => scrollBy(0, el.getBoundingClientRect().top - top)", top)
        box = panel.bounding_box()
        assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
        page.screenshot(path=directory / f"empresas-fiscal-{file_label}-{width}.png", clip={
            "x": box["x"] - 10, "y": box["y"] - 10, "width": box["width"] + 20, "height": box["height"] + 20})


def check_xsd(archive, raw):
    # Only expand the reviewed dependency closure. Never include document
    # bytes or a validator diagnostic in a browser report.
    assert archive.stat().st_size < 4 << 20
    assert hashlib.sha256(archive.read_bytes()).hexdigest() == "1674752917cda3f7d7ba318c4550e2dd9a1c5af93009680f24f42616db4529e3"
    with tempfile.TemporaryDirectory() as folder, ZipFile(archive) as z:
        for name in ("DPS_v1.02.xsd", "tiposComplexos_v1.02.xsd", "tiposSimples_v1.02.xsd", "xmldsig-core-schema.xsd"):
            (Path(folder) / name).write_bytes(z.read("1.02/" + name))
        command = ["xmllint", "--nonet", "--nocatalogs", "--noout", "--schema", str(Path(folder) / "DPS_v1.02.xsd"), "-"]
        for payload, expected in ((raw, 0), (raw.replace(b'versao="1.02"', b'versao="1.01"', 1), 3)):
            assert subprocess.run(command, input=payload, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                                  timeout=10, check=False).returncode == expected
    print("PASS: exact browser DPS validated offline against pinned 1.02 XSD and wrong version rejected", flush=True)


def variants(page, base, field, archive, screenshots):
    print("Checking the service variants, refused combinations and their unsigned DPS", flush=True)
    cpf = "52998224725"

    def send(fields, expected, shown):
        field("confirm").check()
        with page.expect_response(base + "drafts/preview") as seen:
            field("submit").click()
        assert seen.value.status == 200
        request, xml = seen.value.request.post_data_json, answer_json(seen.value)["xml"]
        assert request["profile"] == "DOMESTIC_SIMPLES_SERVICE_V1" and request["variant"] == fields
        assert answer_json(seen.value)["amount_centavos"] == 16500 and xml.count("<vServ>165.00</vServ>") == 1
        for part in expected:
            assert xml.count(part) == 1
        if archive:
            check_xsd(archive, xml.encode())
        expect(field("result")).to_be_visible()
        for part in shown:
            expect(field("summary")).to_contain_text(part)

    field("withheld-rate").fill("201")
    field("discount").fill("16,50")
    expect(field("profile")).to_contain_text("com o ISS retido pelo tomador")
    send({"buyer_cpf": "", "iss_withheld_basis_points": 201, "unconditional_discount_centavos": 1650},
         ("<vDescIncond>16.50</vDescIncond>", "<tpRetISSQN>2</tpRetISSQN><pAliq>2.01</pAliq>"),
         ("Base do ISS R$\xa0148,50", "ISS retido pelo tomador a 2,01%"))
    if screenshots:
        capture(page, screenshots, "preview", "previa-retencao")
    # Neither a person nor a company elsewhere withholds in this rehearsal.
    for name, value in (("buyer-kind", "PERSON"), ("buyer-city", "3550308")):
        field(name).select_option(value) if name == "buyer-kind" else field(name).fill(value)
        expect(field("result")).to_be_hidden()
        assert not field("withheld-rate").evaluate("el => el.validity.valid")
    field("withheld-rate").fill("")
    field("discount").fill("165,00")
    assert not field("discount").evaluate("el => el.validity.valid")
    field("discount").fill("")
    expect(field("buyer-cnpj")).to_be_hidden()
    expect(field("profile")).to_contain_text("tomador pessoa física")
    field("buyer-cpf").fill(cpf)
    # The second request changes no field. Controls the panel enabled again
    # after the first one must not block it.
    for _ in range(2):
        send({"buyer_cpf": cpf, "iss_withheld_basis_points": 0, "unconditional_discount_centavos": 0},
             ("<toma><CPF>" + cpf + "</CPF>", "<cMun>3550308</cMun>"), ("R$\xa0165,00",))
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    field("buyer-kind").select_option("COMPANY")
    field("buyer-city").fill("5107925")
    expect(field("buyer-cpf")).to_be_hidden()
    expect(field("result")).to_be_hidden()


def codes(page, base, screenshots):
    print("Checking that a code search lists candidates and changes nothing else", flush=True)

    def field(name):
        return page.locator("#fiscal-codes" + name)

    before = page.locator("#fiscal-review-code").input_value(), page.locator("#fiscal-review-summary").text_content()
    page.locator("#fiscal-codes > summary").click()
    for table, query, first, count in (("NATIONAL_SERVICE", "restauracao motores", "140101", "1 candidato."),
                                       ("NBS", "1.2001.20", "120012000", "1 candidato."),
                                       ("IBGE_CITY", "sorriso mt", "5107925", "1 candidato."),
                                       ("NATIONAL_SERVICE", "zzzz", None, "Nenhum candidato"),
                                       ("IBGE_CITY", "sao", None, "Primeiros 20 candidatos.")):
        field("-table").select_option(table)
        field("-query").fill(query)
        expect(field("-list").locator("li")).to_have_count(0)
        with page.expect_response(base + "codes/search") as seen:
            field("-submit").click()
        assert seen.value.status == 200 and seen.value.headers["cache-control"] == "no-store"
        assert seen.value.request.post_data_json == {"table": table, "query": query} and query not in seen.value.url
        expect(field("-found")).to_contain_text(count)
        if first:
            expect(field("-list").locator("li")).to_have_count(1)
            expect(field("-list")).to_contain_text(first)
            expect(field("-source")).to_contain_text("Ninguém conferiu")
        # A candidate is text. Nothing in the list can fill in a field.
        assert field("-list").locator("button, a, input").count() == 0
        assert before == (page.locator("#fiscal-review-code").input_value(), page.locator("#fiscal-review-summary").text_content())
        if screenshots and first == "140101":
            capture(page, screenshots, "codes", "codigos")
    page.locator("#fiscal-codes > summary").click()


def frozen_service_buyer(page, base, command, draft, field):
    """B-BR-FIS-234, 239, 265 and 266. Copy only a reviewed buyer, never both identifiers."""
    print("Checking a frozen service buyer in another municipality and a change of document kind", flush=True)
    person, company = "52998224725", "ZZBUYER0000140"
    for choice, (document, city) in enumerate((("", "5107925"), (person, "3550308"), (company, "5107925"))):
        party = str(uuid.uuid4())
        command("parties/save", party_id=party, expected_revision=0, privacy_nonce=str(uuid.uuid4()), party={
            "role": "CUSTOMER", "name": "Tomador sintético", "document": document, "ie_indicator": "9",
            "state_registration": "", "street": "Rua de teste", "street_number": "3", "complement": "",
            "district": "Centro", "postal_code": "78890000", "municipality_code": city, "supplier_id": ""})
        command("parties/choose", draft_id=draft, expected_choice=choice, party_id=party, party_revision=1)
        field("confirm").check()
        with page.expect_response(base + "parties/draft") as seen:
            field("buyer-fill").click()
        assert seen.value.status == 200
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")
        if not document:
            expect(field("buyer-note")).to_contain_text("CPF ou CNPJ")
            expect(field("buyer-cnpj")).to_have_value(company)
            expect(field("buyer-name")).to_have_value("Compradora sintética")
            continue
        individual = document == person
        expect(field("buyer-kind")).to_have_value("PERSON" if individual else "COMPANY")
        expect(field("buyer-cpf")).to_have_value(person if individual else "")
        expect(field("buyer-cnpj")).to_have_value("" if individual else company)
        expect(field("buyer-cpf" if individual else "buyer-cnpj")).to_be_focused()
        expect(field("buyer-city")).to_have_value(city)
        expect(field("buyer-name")).to_have_value("Tomador sintético")
        expect(field("confirm")).not_to_be_checked()
        expect(field("result")).to_be_hidden()
        field("confirm").check()
        with page.expect_response(base + "drafts/preview") as seen:
            field("submit").click()
        assert seen.value.status == 200
        sent = seen.value.request.post_data_json
        assert sent["buyer_city"] == city and sent["buyer_cnpj"] == ("" if individual else company)
        assert sent["variant"]["buyer_cpf"] == person if individual else "variant" not in sent
        expect(field("result")).to_be_visible()
    command("parties/choose", draft_id=draft, expected_choice=3)


def preview(page, base, headers, draft, sale, again, archive, screenshots, command):
    print("Checking legal provider, declared profile and unsigned DPS after partial collection", flush=True)
    legal = base.removesuffix("fiscal/") + "legal-entities/"
    created = page.context.request.post(legal + "create", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "COMPANY",
        "legal_name": "Oficina sintética", "identifier": "ZZTEST00000101",
        "establishment": {"declared_role": "HEAD_OFFICE", "trade_name": "Unidade de teste", "municipality_code": "5107925"}})
    assert created.status == 201
    entity, place = (created.json()[key] for key in ("legal_entity_id", "establishment_id"))

    def field(name):
        return page.locator("#fiscal-preview-" + name)

    field("open").click()
    field("entity").select_option(entity)
    field("place").select_option(place)
    expect(field("confirm")).not_to_be_checked()
    for key, limit in (("provider-im", 15), ("buyer-name", 300), ("description", 2000)):
        text = "x" * (limit - 1) + "\U0001f310"
        entry = field(key)
        entry.fill(text)
        assert entry.input_value() == text and entry.evaluate("el => el.validity.valid")
        entry.fill(text + "x")
        assert entry.input_value() == text + "x" and not entry.evaluate("el => el.validity.valid")
        entry.fill("")
    for name, value in {
            "issued-at": "2026-11-02T08:00", "series": "1", "number": "7", "simples-basis-points": "607",
            "description": "Manutenção <teste> & revisão", "buyer-name": "Compradora sintética",
            "buyer-cnpj": "ZZBUYER0000140", "buyer-postal-code": "78890000", "buyer-street": "Rua Sintética",
            "buyer-number": "2", "buyer-district": "Bairro de teste", "nbs": "120012000", "operation": "050101",
            "cst": "000", "classification": "000001"}.items():
        if name == "buyer-name" and screenshots:
            # Only the synthetic provider, service and simulated sequence.
            # Do not capture a recipient, certificate or document content.
            capture(page, screenshots, "preview", "previa")
        field(name).fill(value)
    expect(field("date-help")).to_contain_text("2 de novembro de 2026")
    expect(field("date-help")).to_contain_text("08:00")
    field("confirm").check()
    with page.expect_response(base + "drafts/preview") as seen:
        field("submit").click()
    response = seen.value
    assert response.status == 200 and response.headers["cache-control"] == "no-store"
    request = response.request.post_data_json
    assert response.request.method == "POST" and request["issued_at"] == "2026-11-02T08:00:00-04:00"
    assert request["draft_id"] == draft and request["sale_id"] == sale and request["service_code"] == "140101"
    assert "amount_centavos" not in request and "provider_cnpj" not in request
    result = answer_json(response)
    xml = result["xml"]
    assert result["legal_entity_id"] == entity and result["establishment_id"] == place and result["amount_centavos"] == 16500
    assert result["issuance"] == "BLOCKED" and result["signed"] is False and result["reserved"] is False
    assert result["environment"] == 2 and result["layout"] == "1.02"
    assert hashlib.sha256(xml.encode()).hexdigest() == result["sha256"]
    for expected in ("<tpAmb>2</tpAmb>", "<prest><CNPJ>ZZTEST00000101</CNPJ>", "<toma><CNPJ>ZZBUYER0000140</CNPJ>",
                     "<vServ>165.00</vServ>", "<pTotTribSN>6.07</pTotTribSN>", "<cIndOp>050101</cIndOp>",
                     "Manutenção &lt;teste&gt; &amp; revisão"):
        assert xml.count(expected) == 1
    assert "Signature" not in xml
    if archive:
        check_xsd(archive, xml.encode())
    expect(field("result")).to_be_visible()
    assert field("xml").text_content() == xml and field("xml").locator("*").count() == 0
    assert result["sha256"] in field("sha").text_content()
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    representation(page, "#fiscal-preview", {None: (A4, "danfse", (
        "DANFSe v2.0", "NFS-e SEM VALIDADE JURÍDICA", "Manutenção <teste> & revisão", "Compradora sintética",
        "R$ 165,00", "QR Code omitido na prévia"))}, (result["sha256"], entity, place, draft, sale), screenshots)
    field("description").fill("Outra descrição")
    closed(page, "#fiscal-preview")
    expect(field("result")).to_be_hidden()
    expect(field("xml")).to_have_text("")
    variants(page, base, field, archive, screenshots)
    field("buyer-cnpj").fill("ZZBUYER0000140")
    frozen_service_buyer(page, base, command, draft, field)
    # Another section must print its own page, so leaving closes the representation (B-BR-FIS-184).
    field("confirm").check()
    field("submit").click()
    expect(field("result")).to_be_visible()
    open_by_keyboard(page, "#fiscal-preview")
    expect(page.locator("#fiscal-print-root")).to_have_count(1)
    open_section(page, "suppliers")
    closed(page, "#fiscal-preview")
    open_section(page, "fiscal")
    expect(page.locator("#fiscal-review")).to_be_hidden()
    expect(field("xml")).to_have_text("")
    again()
    field("open").click()
    field("entity").select_option(entity)
    field("place").select_option(place)
    field("issued-at").fill("2026-11-02T08:00")
    # Leave something in every buyer and value field. The closed form must keep none.
    field("discount").fill("1,00")
    field("withheld-rate").fill("201")
    field("buyer-cnpj").fill("ZZBUYER0000140")
    field("buyer-kind").select_option("PERSON")
    field("buyer-cpf").fill("52998224725")
    field("close").click()
    expect(field("form")).to_be_hidden()
    for name in ("buyer-cnpj", "buyer-cpf", "discount", "withheld-rate"):
        expect(field(name)).to_have_value("")
    expect(field("date-help")).to_have_text("")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    return (entity, place), xml


def exercise(page, origin, dsn, screenshots, archive, goods_archive):
    base, headers = setup(page, origin, dsn)
    endpoint = base + "drafts/review"

    def command(action, **fields):
        op = str(uuid.uuid4())
        response = page.context.request.post(base + action, headers=headers, max_redirects=0,
                                             data=dict(fields, schema_version=1, operation_id=op))
        assert response.status == 200 and answer_json(response) == {"operation_id": op, "replayed": False}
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
        field("code").fill("140101")

    def review(draft_id, status=200):
        with page.expect_response(endpoint) as seen:
            field("submit").click()
        response = seen.value
        assert response.request.method == "POST" and response.status == status
        assert response.headers.get("cache-control") == "no-store"
        assert response.request.post_data_json == {
            "draft_id": draft_id, "competence": "2026-11-01", "regime": "SIMPLES_ME_EPP",
            "provider_city": "5107925", "service_city": "5107925", "service_code": "140101"}
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")
        return answer_json(response)

    sale = command("entries/post", kind="SERVICE", amount_centavos=16500)
    draft = command("drafts/create", sale_id=sale, model="NFSE")
    command("cash/record", kind="SETTLE", entry_id=sale, revision=1, amount_centavos=5500, method="PIX",
            reference="TEST-" + secrets.token_hex(8).upper())
    other = command("entries/post", kind="SERVICE", amount_centavos=2300)
    another = command("drafts/create", sale_id=other, model="NFSE")
    product = {"sku": "FILTRO-01", "unit": "UN", "quantity_milli": 1000}
    command("entries/post", kind="PURCHASE", amount_centavos=1000, **product)
    goods = command("entries/post", kind="SALE", amount_centavos=2500, **product)
    first_goods = command("drafts/create", sale_id=goods, model="55")

    print("Checking explicit inputs and gross service revenue after partial collection", flush=True)
    page.locator("#fiscal-load").click()
    page.locator("#fiscal-documents > summary").click()
    expect(page.locator("#fiscal-drafts li")).to_have_count(3)
    expect(page.locator('#fiscal-drafts button[aria-controls="fiscal-review"]')).to_have_count(2)
    expect(page.locator("#fiscal-drafts li").filter(has_text=goods).locator('button[aria-controls="fiscal-review"]')).to_have_count(0)
    choose(sale)
    for day in ("1999-12-31", "2100-01-01"):
        field("competence").fill(day)
        assert not field("competence").evaluate("el => el.validity.valid")
    fill()
    field("code").fill("000000")
    field("submit").click()
    assert not field("code").evaluate("el => el.validity.valid")
    field("code").fill("140101")
    result = review(draft)
    day = date.fromisoformat(result["review_day"])
    first = "NATIONAL_REVIEW" if day >= date(2026, 11, 1) else "FUTURE_COMPETENCE"
    assert result == {
        "draft_id": draft, "sale_id": sale, "amount_centavos": 16500, "review_day": day.isoformat(),
        "issuance": "BLOCKED", "findings": [first, "VERIFY_CLASSIFICATION", "VERIFY_TAX_RULES", "VERIFY_CREDENTIALS"]}
    expect(field("outcome")).to_be_visible()
    expect(field("outcome")).to_have_text("Emissão bloqueada · SEM VALOR FISCAL")
    expect(field("summary")).to_contain_text("R$ 165,00")
    expect(field("summary")).to_contain_text(day.strftime("%d/%m/%Y"))
    expect(field("findings").locator("li")).to_have_count(4)
    if screenshots:
        capture(page, screenshots)
    codes(page, base, screenshots)
    provider = None
    if first == "NATIONAL_REVIEW":
        def again():
            choose(sale)
            fill()
            assert review(draft) == result

        provider, service = preview(page, base, headers, draft, sale, again, archive, screenshots, command)
    elif archive:
        raise AssertionError("A post-cutover clock is required to exercise the restricted XSD")

    # B-BR-FIS-104. The clock of this database is still before 2027. Replace
    # only the review answer in this browser to show the later competences.
    if provider:
        def later(route):
            answer = dict(result, review_day="2027-03-31", findings=["NATIONAL_REVIEW", *result["findings"][1:]])
            route.fulfill(status=200, json=answer, headers={"Cache-Control": "no-store"})
        page.route(endpoint, later)
        for competence, conflict, required in (("2026-12-31", False, False), ("2027-01-01", True, False),
                                               ("2027-02-28", True, False), ("2027-03-01", False, True)):
            field("competence").fill(competence)
            with page.expect_response(endpoint):
                field("submit").click()
            page.locator("#fiscal-preview-open").click()
            page.locator("#fiscal-preview-entity").select_option(provider[0])
            page.locator("#fiscal-preview-place").select_option(provider[1])
            warning = page.locator("#fiscal-preview-rtc-conflict")
            if conflict:
                expect(warning).to_be_visible()
                expect(warning).to_contain_text("Ato Conjunto RFB/CGIBS 27/2026")
                if screenshots and competence == "2027-01-01":
                    capture(page, screenshots, "preview", "previa-2027")
            else:
                expect(warning).to_be_hidden()
            assert page.locator("#fiscal-preview-operation").evaluate("el => el.required") == required
            page.locator("#fiscal-preview-close").click()
        page.unroute(endpoint, later)
        fill()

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

    def shot(current):
        capture(current, screenshots, "product", "produto")

    def goods_shot(current, notice=False):
        if not notice:
            capture(current, screenshots, "goods", "mercadoria")
            return
        # Only the notice and synthetic totals, never the digest, XML or key.
        for width in (390, 1440):
            current.set_viewport_size({"width": width, "height": 900})
            result = current.locator("#fiscal-goods-result")
            heading = result.locator("h5").first
            top = round(current.locator(".portal-bar").bounding_box()["height"]) + 24
            heading.evaluate("(el, top) => scrollBy(0, el.getBoundingClientRect().top - top)", top)
            start = heading.bounding_box()
            end = current.locator("#fiscal-goods-qr").bounding_box()
            bottom = end["y"] + end["height"]
            assert 0 < start["y"] < bottom < current.locator("#fiscal-goods-sha").bounding_box()["y"]
            current.screenshot(path=screenshots / f"empresas-fiscal-qr-{width}.png", clip={
                "x": start["x"] - 6, "y": start["y"], "width": start["width"] + 12,
                "height": bottom - start["y"]})

    exercise_products(page, base, headers, command, product, goods, first_goods, draft,
                      goods_archive, shot if screenshots else None)
    if provider:
        documents = exercise_goods(page, base, command, provider, goods_archive, goods_shot if screenshots else None, screenshots)
        many_pages(page, origin, documents["55"], documents["65"], service, screenshots)
    elif goods_archive:
        raise AssertionError("The restricted preview test requires a post-cutover test clock")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--xsd-zip", type=Path, help="Validate the unsigned preview with the pinned official restricted ZIP")
    parser.add_argument("--nfe-zip", type=Path, help="Apply declared fields to offline synthetic 55/65 schema fixtures")
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE"} for key in os.environ):
        raise SystemExit("Require clean local settings, tracing off, disposable PostGIS and assertions enabled")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None,
                                       lambda page, origin, target: exercise(page, origin, target, args.screenshots, args.xsd_zip, args.nfe_zip)))
    print("PASS: private service draft review, explicit fields, gross revenue, reset and concurrent correction")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - prevent browser or database diagnostics leaking inputs
        trace, lines = exc.__traceback__, []
        while trace:
            name = Path(trace.tb_frame.f_code.co_filename).name
            if name in ("fiscal_review.py", "fiscal_product.py", "fiscal_goods.py", "fiscal_print.py"):
                lines.append(f"{name}#{trace.tb_lineno}")
            trace = trace.tb_next
        raise SystemExit(f"Draft review failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
