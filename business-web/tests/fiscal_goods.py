"""Private synthetic goods rehearsals through the live loopback API and Chrome."""
import hashlib
import secrets
import sys
import tempfile
from pathlib import Path
from xml.etree import ElementTree as ET

from fiscal_print import A4, ROLL58, ROLL80, closed, open_by_keyboard, representation
from browser import answer_json
from panels import open_section
from playwright.sync_api import expect


TEST_CPF = "52998224725"  # Published example number, not a person.


def check_envelope(archive, text, model):
    # Never load uploaded or real documents. Keep the exact bytes returned
    # to this synthetic local browser and isolate the fixture in the test.
    sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts/fiscal_schemas"))
    try:
        import synthetic
        import verify
    finally:
        sys.path.pop(0)
    raw = text.encode()
    assert "Signature" not in text
    root = ET.fromstring(raw)
    assert root.tag == synthetic.NFE + "NFe" and len(root) == (2 if model == "65" else 1)
    identifier = root[0].attrib["Id"]
    stem = "512612ZZTEST00000101" + model + "001000000007148261537"
    check = 11 - sum((ord(char) - 48) * (i % 8 + 2) for i, char in enumerate(reversed(stem))) % 11
    assert identifier == "NFe" + stem + str(check if check < 10 else 0)
    if model == "65":
        supplement = ("<infNFeSupl><qrCode>https://example.invalid/qr?p=" + identifier[3:] +
                      "|3|2</qrCode><urlChave>https://example.invalid/consulta</urlChave></infNFeSupl>")
        assert text.endswith("</infNFe>" + supplement + "</NFe>") and text.count("<infNFeSupl>") == 1
    else:
        assert text.endswith("</infNFe></NFe>") and "infNFeSupl" not in text
    if archive is None:
        return
    fixture = synthetic.fixture(model)
    placeholder = fixture[fixture.index(b"<Signature "):fixture.index(b"</Signature>") + len(b"</Signature>")]
    placeholder = placeholder.replace(("NFe" + synthetic.identity(model)[1]).encode(), identifier.encode())
    assert identifier.encode() in placeholder
    wrapped = raw.removesuffix(b"</NFe>") + placeholder + b"</NFe>"
    with tempfile.TemporaryDirectory() as scratch:
        schema = verify.extract(verify.local(archive), Path(scratch))
        verify.expect(schema, raw, valid=False)
        verify.expect(schema, wrapped, valid=True)
        for good, bad in ((b"<tpAmb>2", b"<tpAmb>3"), (b"<NCM>94033000", b"<NCM>9403300"),
                          (b"</qCom>", b"01</qCom>"), (b"</vUnCom>", b"1</vUnCom>")):
            assert wrapped.count(good) == 1
            verify.expect(schema, wrapped.replace(good, bad), valid=False)
    print(f"PASS: {model} unsigned envelope rejected, intact content with test placeholder accepted, four controls rejected", flush=True)


def exercise_goods(page, base, command, provider, archive, capture, screenshots=None):
    endpoint = base + "drafts/goods-preview"
    entity, place = provider
    profile = {"description": "Mesa <teste> & apoio", "ncm": "94033000", "origin": "0", "cest": "", "gtin": "SEM GTIN"}
    code = "MESA-01"
    command("entries/post", kind="PURCHASE", amount_centavos=1100, sku=code, unit="M", quantity_milli=6250)
    command("products/save", sku=code, expected_revision=0, profile=profile)

    def field(key):
        return page.locator("#fiscal-goods-" + key)

    def submit():
        with page.expect_response(endpoint) as response:
            field("submit").click()
        answer = response.value
        assert answer.request.method == "POST" and answer.headers.get("cache-control") == "no-store"
        return answer

    documents = {}
    for model, quantity, amount, line, price, total, consumer, leave in (
            ("55", 1250, 2561, "1.250", "20.4880000000", "25.61", "", False),
            ("55", 1000, 2000, "1.000", "20.0000000000", "20.00", "", True),
            ("65", 1000, 100000, "1.000", "1000.0000000000", "1000.00", TEST_CPF, False),
            ("65", 3000, 1000, "3.000", "3.3333333333", "10.00", "", False)):
        print(f"Checking merchandise preview {model} with a synthetic Sorriso establishment", flush=True)
        sale = command("entries/post", kind="SALE", amount_centavos=amount, quantity_milli=quantity, sku=code, unit="M")
        draft = command("drafts/create", sale_id=sale, model=model)
        command("cash/record", kind="SETTLE", entry_id=sale, revision=1, amount_centavos=100,
                method="CASH", reference="TEST-" + secrets.token_hex(8).upper())
        page.locator("#fiscal-load").click()
        expect(page.locator("#fiscal-panel")).to_have_attribute("aria-busy", "false")
        section = page.locator("#fiscal-documents")
        if not section.evaluate("el => el.open"):
            section.locator("summary").first.click()
        page.locator(f'#fiscal-drafts button[data-draft-id="{draft}"]').click()
        field("open").click()
        field("entity").select_option(entity)
        field("place").select_option(place)
        expect(field("scenario")).to_have_value("")
        expect(field("confirm")).not_to_be_checked()
        # B-BR-FIS-100. The limits follow the chosen scenario.
        assert [field("issued-at").get_attribute(key) for key in ("min", "max")] == ["2026-01-01T00:00:00", "2027-02-28T23:59:59"]
        for scenario, day, reason in (("", "2027-03-01T00:00", "Nenhum cenário revisado"),
                                      ("SIMPLES_RESALE_CASH_2027_PRE_RTC", "2026-12-22T11:00", "outro cenário"),
                                      ("SIMPLES_RESALE_CASH_2026", "2025-12-31T23:59", "Nenhum cenário revisado")):
            field("scenario").select_option(scenario)
            field("issued-at").fill(day)
            assert reason in field("issued-at").evaluate("el => el.validationMessage")
        assert field("issued-at").get_attribute("max") == "2026-12-31T23:59:59"
        field("numeric-code").fill("12345678")
        assert not field("numeric-code").evaluate("el => el.validity.valid")
        for name, value in {"issued-at": "2026-12-22T11:00", "series": "1", "number": "7", "numeric-code": "48261537",
                            "issuer-ie": "000000001", "issuer-postal-code": "78890000", "issuer-street": "Rua <teste> & apoio",
                            "issuer-number": "1", "issuer-district": "Centro"}.items():
            field(name).fill(value)
        expect(field("date-help")).to_contain_text("22 de dezembro de 2026")
        if model == "55":
            expect(field("buyer")).to_be_visible()
            for name, value in {"cnpj": "ZZBUYER0000140", "postal-code": "78890000", "street": "Rua do comprador",
                                "number": "2", "district": "Centro"}.items():
                field("buyer-" + name).fill(value)
        else:
            expect(field("buyer")).to_be_hidden()
            expect(field("buyer-cnpj")).to_have_value("")
            document = field("consumer-document")
            expect(document).to_be_visible()
            assert document.evaluate("el => el.required") == bool(consumer)
            if consumer:
                assert not document.evaluate("el => el.validity.valid")
                document.fill("52998224724")
                assert "dígitos" in document.evaluate("el => el.validationMessage")
                document.fill(consumer)
            if capture and not consumer:
                capture(page)
        field("confirm").check()
        response = submit()
        assert response.status == 200
        sent = response.request.post_data_json
        if model == "65":
            assert len(sent) == (26 if consumer else 25) and sent["include_qr_preview"] is True
            assert sent.get("consumer_document", "") == consumer
        else:
            assert len(sent) == 24 and "include_qr_preview" not in sent
        assert sent["issued_at"] == "2026-12-22T11:00:00-04:00"
        assert sent["buyer_cnpj"] == ("ZZBUYER0000140" if model == "55" else "")
        assert not {"quantity_milli", "amount_centavos", "issuer_cnpj", "unit", "xml"}.intersection(sent)
        answer = answer_json(response)
        assert len(answer) == 19 and answer["environment"] == 2 and answer["layout"] == "4.00"
        assert answer["issuance"] == "BLOCKED" and answer["reserved"] is False and answer["signed"] is False
        for name, value in {"sku": code, "model": model, "sale_id": sale, "draft_id": draft, "product_revision": 1,
                            "legal_entity_id": entity, "entity_revision": 1, "establishment_id": place,
                            "establishment_revision": 1}.items():
            assert sent[name] == answer[name] == value
        assert answer["unit"] == "M" and answer["amount_centavos"] == amount and answer["quantity_milli"] == quantity
        xml = answer["xml"]
        assert hashlib.sha256(xml.encode()).hexdigest() == answer["sha256"]
        check_envelope(archive, xml, model)
        for part in ("<tpAmb>2</tpAmb>", "<CNPJ>ZZTEST00000101</CNPJ>", "<xNome>Oficina sintética</xNome>",
                     "<xLgr>Rua &lt;teste&gt; &amp; apoio</xLgr>", f"<qCom>{line}</qCom>", f"<vUnCom>{price}</vUnCom>",
                     f"<vNF>{total}</vNF>", f"<vPag>{total}</vPag>", "<CSOSN>102</CSOSN>", "<NCM>94033000</NCM>"):
            assert xml.count(part) == 1
        assert ("<dest>" in xml) == (model == "55" or bool(consumer))
        if consumer:
            assert ("</emit><dest><CPF>" + consumer + "</CPF><xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
                    "</xNome><indIEDest>9</indIEDest></dest><det ") in xml
        expect(field("result")).to_be_visible()
        assert field("xml").locator("*").count() == 0 and field("xml").text_content() == xml
        expect(field("sha")).to_contain_text(answer["sha256"])
        assert field("result").locator("a,img,svg,canvas,iframe,object").count() == 0
        if model == "65":
            expect(field("qr")).to_be_visible()
            expect(field("qr")).to_contain_text("QR Code v3 simulado")
            expect(field("qr")).to_contain_text("não permitem consulta à SEFAZ")
            if capture and not consumer:
                capture(page, notice=True)
        else:
            expect(field("qr")).to_be_hidden()
            expect(field("qr")).to_have_text("")
        for width in (390, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        page.emulate_media(media="print")
        expect(field("xml")).to_be_hidden()
        expect(field("issuer-street")).to_be_hidden()
        page.emulate_media(media="screen")
        expect(field("xml")).to_be_visible()
        if leave:
            # Leaving the section must discard an open representation too (B-BR-FIS-184).
            open_by_keyboard(page, "#fiscal-goods")
            expect(page.locator("#fiscal-print-root")).to_have_count(1)
            open_section(page, "suppliers")
            closed(page, "#fiscal-goods")
            open_section(page, "fiscal")
            expect(field("form")).to_be_hidden()
            expect(field("xml")).to_have_text("")
            continue
        documents[model] = xml
        amount_text = f"{amount / 100:,.2f}".replace(",", " ").replace(".", ",").replace(" ", ".")
        printed = {"55": {None: (A4, "danfe", ("DANFE", "Mesa <teste> & apoio", "ZZ.BUY.ER0/0001-40", "25,61", "Folha 1/1",
                                               "Código de barras omitido na prévia", "Não autorizada. Sem protocolo."))},
                   "65": {width: (size, "nfce" + width, ("DANFE NFC-e", "ZZ.TES.T00/0001-01", amount_text, "QR Code omitido na prévia",
                                                         "CONSUMIDOR CPF: 529.982.247-25" if consumer else "CONSUMIDOR NÃO IDENTIFICADO", "EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO"))
                          for width, size in (("80", ROLL80), ("58", ROLL58))}}[model]
        representation(page, "#fiscal-goods", printed, (answer["sha256"], entity, place, sale, draft), screenshots)
        field("issuer-number").fill("2")
        closed(page, "#fiscal-goods")
        expect(field("confirm")).not_to_be_checked()
        expect(field("xml")).to_have_text("")
        expect(field("result")).to_be_hidden()
        expect(field("qr")).to_have_text("")
        expect(field("sha")).to_have_text("")
        if model == "65" and not consumer:
            command("products/save", sku=code, profile=dict(profile, description="Nova proposta"), expected_revision=1)
            field("confirm").check()
            stale = submit()
            assert stale.status == 409 and answer_json(stale)["error"]["code"] == "CONFLICT"
            expect(page.locator("#fiscal-retry")).to_be_hidden()
        else:
            field("close").click()
        expect(field("form")).to_be_hidden()
        expect(field("issuer-street")).to_have_value("")
        expect(field("buyer-cnpj")).to_have_value("")
        expect(field("consumer-document")).to_have_value("")
        assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    print("PASS: committed sale, current declaration, fractional prices, no issuance or stale XML", flush=True)
    return documents
