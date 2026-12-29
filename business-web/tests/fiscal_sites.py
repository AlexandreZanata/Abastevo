"""Work in two establishments through Chrome, the real local Go API and disposable PostGIS."""
import argparse
import os
import uuid
from pathlib import Path

from browser import EXPORT_STORAGE, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_review import capture
from playwright.sync_api import expect

# Synthetic identifiers. No real company has a letter in these positions.
HEAD, BRANCH, OTHER = "ZZTEST00000101", "ZZTEST00000292", "ZZOTHER0000104"
SKU = "OLEO-SITE"


def start(page, origin, dsn):
    base, headers = setup(page, origin, dsn)

    def send(path, expected=200, **body):
        reply = page.context.request.post(base.removesuffix("fiscal/") + path, headers=headers, max_redirects=0,
                                          data={"schema_version": 1, "operation_id": str(uuid.uuid4()), **body})
        assert reply.status == expected, f"{path} returned HTTP {reply.status}"
        return reply.json()

    def company(identifier, name):
        made = send("legal-entities/create", 201, kind="COMPANY", legal_name=name, identifier=identifier,
                    establishment={"declared_role": "HEAD_OFFICE", "municipality_code": "5107925", "trade_name": name})
        return made["legal_entity_id"], made["establishment_id"]

    def branch(entity):
        return send("legal-entities/" + entity + "/establishments/create", 201, revision=1, cnpj=BRANCH, trade_name="Filial Norte",
                    declared_role="BRANCH", municipality_code="5107925")["establishment_id"]

    return base, send, company, branch


def exercise(page, origin, dsn, shots):
    base, send, company, branch = start(page, origin, dsn)

    def field(key):
        return page.locator("#fiscal-" + key)

    def ready(text):
        expect(field("status")).to_have_text(text)
        expect(field("panel")).to_have_attribute("aria-busy", "false")

    seen = []
    page.on("request", lambda r: seen.append((r.url.removeprefix(base), r.post_data_json)) if r.url.startswith(base) else None)

    def post(kind, quantity=None, amount=None, **choices):
        field("kind").select_option(kind)
        for key, value in choices.items():
            field(key).select_option(value)
        if quantity:
            field("sku").fill(SKU)
            field("quantity").fill(quantity)
        if amount:
            field("amount").fill(amount)
        with page.expect_event("dialog") as asked:
            field("post").click()
        ready("Lançamento registrado.")
        return asked.value.message

    print("One establishment: no selector, no list and no new field", flush=True)
    field("load").click()
    ready("Dados atualizados.")
    expect(field("site")).to_be_hidden()
    entity, head = company(HEAD, "Oficina Centro")
    post("PURCHASE", "10", "100,00", unit="L")
    assert all("establishment_id" not in body for _, body in seen) and all("establishments" not in path for path, _ in seen)
    expect(field("kind").locator("option[value=TRANSFER]")).to_have_count(0)

    print("A second one: the panel opens the default and separates the balances", flush=True)
    north = branch(entity)
    _, foreign = company(OTHER, "Outra empresa")
    seen.clear()
    field("load").click()
    ready("Dados atualizados.")
    assert [path for path, _ in seen] == ["overview/read", "establishments/read", "overview/read"]
    expect(field("site")).to_be_visible()
    expect(field("site")).to_have_value(head)
    expect(field("site").locator("option")).to_have_count(3)
    expect(field("items")).to_contain_text("10 L")
    assert HEAD not in page.content() and BRANCH not in page.content()
    field("site").select_option(north)
    ready("Estabelecimento trocado.")
    expect(field("items")).not_to_contain_text(SKU)
    asked = post("PURCHASE", "2", "40,00", unit="L")
    assert "Filial Norte · CNPJ final 0002-92" in asked
    field("site").select_option(head)
    ready("Estabelecimento trocado.")
    expect(field("items")).to_contain_text("10 L")

    print("A transfer moves quantity and value and leaves both results alone", flush=True)
    field("kind").select_option("TRANSFER")
    # Another legal entity cannot receive it.
    expect(field("destination").locator("option")).to_have_count(2)
    expect(field("amount")).to_be_hidden()
    field("sku").fill("NAO-VISTO")
    expect(field("available")).to_contain_text("Buscar saldo")
    field("sku").fill(SKU)
    expect(field("available")).to_contain_text("10 L")
    if shots:
        capture(page, shots, "create", "transferencia")
    asked = post("TRANSFER", "4", destination=north)
    assert "para Filial Norte" in asked and "4 L" in asked and "10 L" in asked and "Oficina Centro" in asked
    expect(field("items")).to_contain_text("6 L")
    expect(field("items")).to_contain_text("60,00")
    expect(field("entries").locator("li").first).to_contain_text("Transferência entre estabelecimentos · Saída")
    page.locator(f'#fiscal-items button[data-stock-sku="{SKU}"]').or_(page.locator("#fiscal-inventory > summary")).first.click()
    page.locator(f'#fiscal-items button[data-stock-sku="{SKU}"]').click()
    expect(page.locator("#fiscal-stock-movements > li").first).to_contain_text("Transferência entre estabelecimentos")
    field("site").select_option(north)
    ready("Estabelecimento trocado.")
    expect(field("items")).to_contain_text("6 L")
    expect(field("items")).to_contain_text("80,00")
    post("SALE", "1", "50,00")

    print("The company total equals the sum of the establishments", flush=True)
    month = page.evaluate("new Intl.DateTimeFormat('en-CA',{timeZone:'America/Cuiaba',year:'numeric',month:'2-digit'}).format(new Date()).slice(0,7)")
    field("monthly").locator("summary").click()

    def report():
        field("month").fill(month)
        with page.expect_response(base + "report/read") as read:
            field("report-load").click()
        ready("Relatório mensal do Fiscal atualizado.")
        return read.value.json()

    parts = [report()]
    expect(field("report-title")).to_contain_text("Filial Norte")
    field("site").select_option(head)
    ready("Estabelecimento trocado.")
    parts.append(report())
    field("site").select_option(foreign)
    ready("Estabelecimento trocado.")
    parts.append(report())
    field("site-range").select_option("ALL")
    expect(field("report-title")).to_be_hidden()
    total = report()
    expect(field("report-title")).to_contain_text("toda a empresa")
    for key in ("revenue_centavos", "cost_centavos", "expense_centavos", "adjustment_centavos", "result_centavos", "entries", "sales"):
        assert int(total[key]) == sum(int(part[key]) for part in parts), key
    assert total["revenue_centavos"] == "5000" and total["cost_centavos"] == "1333"

    print("Undo needs both pools untouched, and a move back is a new transfer", flush=True)
    field("site").select_option(head)
    ready("Estabelecimento trocado.")
    expect(field("site-range")).to_have_value("")
    field("history").locator("summary").first.click()
    with page.expect_event("dialog") as consent:
        field("entries").locator("li").first.get_by_text("Estornar lançamento").click()
    assert "nos dois estabelecimentos" in consent.value.message
    expect(field("status")).to_contain_text("outro lançamento")
    expect(field("site")).to_be_hidden()
    field("load").click()
    ready("Dados atualizados.")
    expect(field("site")).to_have_value(head)
    expect(field("items")).to_contain_text("6 L")

    print("The layout holds on small screens", flush=True)
    for width in (360, 390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), f"overflow at {width}"
        box = field("site").bounding_box()
        assert box["height"] >= 44 and box["x"] + box["width"] <= width
    if shots:
        capture(page, shots, "sites", "estabelecimentos")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


def undecided(page, origin, dsn, shots):
    print("Two establishments and no default: nothing opens before the choice", flush=True)
    base, send, company, branch = start(page, origin, dsn)
    entity, head = company(HEAD, "Oficina Centro")
    north = branch(entity)
    page.locator("#fiscal-load").click()
    expect(page.locator("#fiscal-status")).to_have_text("Falta escolher o estabelecimento padrão.")
    expect(page.locator("#fiscal-create")).to_be_hidden()
    expect(page.locator("#fiscal-site")).to_be_hidden()
    if shots:
        capture(page, shots, "site-default", "estabelecimento-padrao")
    page.locator("#fiscal-site-home").select_option(north)
    with page.expect_event("dialog") as consent:
        page.locator("#fiscal-site-save").click()
    assert "Não é possível trocar depois" in consent.value.message
    expect(page.locator("#fiscal-status")).to_have_text("Estabelecimento padrão definido.")
    expect(page.locator("#fiscal-site")).to_have_value(north)
    expect(page.locator("#fiscal-site-default")).to_be_hidden()
    send("fiscal/establishments/default", 409, establishment_id=head)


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
    channel = "chrome" if args.chrome else None
    for scenario in (exercise, undecided):
        with disposable_database() as dsn:
            run(dsn, lambda host, db: checks(host, db, channel,
                                             lambda page, origin, target: scenario(page, origin, target, args.screenshots)))
    print("PASS: establishment choice, separate balances, transfer, company total, refused undo and one-time default")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - keep credentials and private responses out of diagnostics
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Establishment check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
