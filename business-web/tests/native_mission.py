"""Optional Chromium half of TestMissionNativeSourceFixture. Local synthetic inputs only."""
import json
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from panels import open_section

HOST = "api.anpfuel.example.invalid"
ORIGIN = "https://" + HOST
DIST = Path(__file__).resolve().parents[1] / "dist"


def serve_panel(route):
    path = urlsplit(route.request.url).path
    if path == "/empresas/":
        return route.fulfill(path=DIST / "index.html")
    if re.fullmatch(r"/empresas/assets/[A-Za-z0-9_.-]+", path):
        return route.fulfill(path=DIST / path.removeprefix("/empresas/"))
    route.abort()


def plan(page, data, title, destination, reason, start):
    print("Web planning", title, flush=True)
    if not page.locator("#mission-create").evaluate("e => e.open"):
        page.locator("#mission-create summary").click()
    page.locator("#mission-title").fill(title)
    page.locator("#mission-vehicle").select_option(data["asset"])
    for field, offset in [("start", start), ("end", start + 2)]:
        local = page.evaluate("""h => {
            const d = new Date(Date.now()+h*3600000);
            return new Date(+d-d.getTimezoneOffset()*60000).toISOString().slice(0,16)
        }""", offset)
        page.locator("#mission-" + field).fill(local)
    page.locator("#mission-create-submit").click()
    expect(page.locator("#mission-detail-title")).to_have_text(title)
    print("Web created draft", flush=True)
    page.locator("#plan-destination").fill(destination)
    page.locator("#plan-reason").fill(reason)
    page.locator("#mission-plan-submit").click()
    expect(page.locator("#mission-fields")).to_contain_text("Planejada")
    print("Web saved plan", flush=True)
    page.locator("#assign-employee").select_option(data["employee"])
    page.locator("#mission-assign-submit").click()
    expect(page.locator("#mission-fields")).to_contain_text("aguardando resposta")


TOLL_REASON = "Conferir o valor do pedágio"


def return_expense(page):
    open_section(page, "expenses")
    page.locator("#expenses-load").click()
    expect(page.locator("#expenses-list button")).to_have_count(1)
    page.locator("#expenses-list button").click()
    expect(page.locator("#expenses-fields")).to_contain_text("12,50")
    page.locator("#expenses-begin").click()
    page.locator("#expenses-action").select_option("RETURN")
    page.locator("#expenses-reason").fill(TOLL_REASON)
    page.once("dialog", lambda dialog: dialog.accept())
    page.locator("#expenses-decision button").click()
    expect(page.locator("#expenses-history")).to_contain_text(TOLL_REASON)
    print("PASS web returned the first expense revision", flush=True)


PUMP_REASON = "A bomba mostra 48 litros"


def return_fueling(page):
    open_section(page, "fuels")
    page.locator("#fuels-load").click()
    expect(page.locator("#fuels-list button")).to_have_count(2)
    print("Web listed both purchases", flush=True)
    page.locator("#fuels-list li").filter(has_text="324,50").locator("button").click()
    expect(page.locator("#fuels-fields")).to_contain_text("50 L")
    expect(page.locator("#fuels-fields")).to_contain_text("Possível duplicidade")
    print("Web opened the first purchase as a possible duplicate", flush=True)
    page.locator("#fuels-begin").click()
    page.locator("#fuels-action").select_option("RETURN")
    page.locator("#fuels-reason").fill(PUMP_REASON)
    page.once("dialog", lambda dialog: dialog.accept())
    page.locator("#fuels-decision button").click()
    expect(page.locator("#fuels-history")).to_contain_text(PUMP_REASON)
    print("PASS web returned the first fueling revision", flush=True)


def check_photo(page, selector):
    with page.expect_download() as downloaded:
        page.locator(selector).click()
    artifact = downloaded.value
    with Path(artifact.path()).open("rb") as stream:
        assert stream.read(2) == bytes([255, 216])
    artifact.delete()


def verify_field(page, correction, linked, incident, fueling):
    open_section(page, "checks")
    page.locator("#checks-load").click()
    expect(page.locator("#checks-runs button")).to_have_count(1)
    page.locator("#checks-runs button").click()
    expect(page.locator("#checks-fields")).to_contain_text("Concluído sem pendências")
    print("PASS web verified the departure checklist", flush=True)
    if incident:
        expect(page.locator("#checks-reports button")).to_have_count(1)
        page.locator("#checks-reports button").click()
        expect(page.locator("#checks-fields")).to_contain_text("Registrada durante uma viagem")
        expect(page.locator("#checks-description")).to_have_text("Risco superficial na porta")
        expect(page.locator("#checks-fields")).to_contain_text("Porta direita")
        expect(page.locator("#checks-attachments")).to_contain_text("Foto 1 anexada · Armazenada")
        check_photo(page, "#checks-attachments button")
        page.locator("#decide-action").select_option("ACKNOWLEDGE")
        page.locator("#checks-decide-submit").click()
        expect(page.locator("#checks-history")).to_contain_text("Ciente")
        page.locator("#decide-action").select_option("RESOLVE")
        page.locator("#decide-note").fill("Reparo sintético conferido")
        page.locator("#checks-decide-submit").click()
        expect(page.locator("#checks-history")).to_contain_text("Reparo sintético conferido")
        expect(page.locator("#checks-decide-form")).to_be_hidden()
        print("PASS web checked the incident evidence and resolved the reported damage", flush=True)
    for area, amount, decision in [("fuels", "311,52" if fueling else "324,50", "Aprovado"), ("expenses", "12,50", "Aprovada")]:
        prefix = "#" + area + "-"
        open_section(page, area)
        page.locator(prefix + "load").click()
        expect(page.locator(prefix + "list button")).to_have_count(1)
        page.locator(prefix + "list button").click()
        expect(page.locator(prefix + "fields")).to_contain_text(amount)
        expect(page.locator(prefix + "fields")).to_contain_text("Vínculo confirmado" if linked else "Sem vínculo confirmado")
        if area == "expenses" and correction:
            expect(page.locator("#expenses-fields")).to_contain_text("10,00")
            expect(page.locator("#expenses-history")).to_contain_text(TOLL_REASON)
            print("PASS web received the corrected company share for the same toll", flush=True)
        if area == "fuels" and fueling:
            expect(page.locator("#fuels-heading")).to_contain_text("versão 2")
            expect(page.locator("#fuels-fields")).to_contain_text("48 L")
            expect(page.locator("#fuels-fields")).to_contain_text("Sem suspeita pendente")
            history = page.locator("#fuels-history li")
            expect(history).to_have_count(4)
            expect(history.first).to_contain_text("324,50")
            expect(page.locator("#fuels-history")).to_contain_text(PUMP_REASON)
            print("PASS web received the signed correction beside the original purchase", flush=True)
        print("Web opened", area, flush=True)
        check_photo(page, prefix + "attachments button:last-of-type")
        print("Web checked synthetic receipt", area, flush=True)
        page.locator(prefix + "begin").click()
        page.locator(prefix + "action").select_option("APPROVE")
        # Exact diesel quantity, unit price, total and odometer are unexceptional.
        if area == "fuels":
            expect(page.locator("#fuels-notes input")).to_have_count(0)
        page.once("dialog", lambda dialog: dialog.accept())
        page.locator(prefix + "decision button").click()
        expect(page.locator(prefix + "fields")).to_contain_text(decision)
        print("PASS web approved", area, flush=True)


def review(page, phase):
    reason = "Conferir o encerramento da viagem"
    returning = phase == "return"
    open_section(page, "trips")
    page.locator("#trips-load").click()
    expect(page.locator("#trips-list button")).to_have_count(1)
    page.locator("#trips-list button").click()
    expect(page.locator("#trips-heading")).to_contain_text("revisão 1" if returning else "revisão 2")
    print("Web opened the submitted trip", flush=True)
    if not returning:
        expect(page.locator("#trips-history")).to_contain_text(reason)
        expect(page.locator("#trips-history")).to_contain_text("Reenviado")
    page.locator("#trips-action").select_option("RETURN" if returning else "APPROVE")
    if returning:
        page.locator("#trips-reason").fill(reason)
    page.once("dialog", lambda dialog: dialog.accept())
    page.locator("#trips-decision button").click()
    expect(page.locator("#trips-decision")).to_be_hidden()
    expect(page.locator("#trips-fields")).to_contain_text("Devolvida para correção" if returning else "Aprovada")
    expect(page.locator("#trips-history li")).to_have_count(3 if returning else 6)
    expect(page.locator("#trips-history")).to_contain_text(reason)
    print("PASS web returned revision one" if returning else "PASS web approved revision two", flush=True)


def main():
    data = json.load(sys.stdin)
    port = data["port"]
    assert isinstance(port, int) and 1024 < port <= 65535
    assert re.fullmatch("[A-Za-z0-9+/]{43}=", data["pin"])
    assert data["phase"] in ("plan", "verify", "return", "approve")
    with sync_playwright() as p:
        browser = p.chromium.launch(args=[
            "--no-proxy-server",
            f"--host-resolver-rules=MAP {HOST}:443 127.0.0.1:{port}, MAP * ~NOTFOUND",
            "--ignore-certificate-errors-spki-list=" + data["pin"],
        ])
        page = browser.new_page(service_workers="block")
        page.set_default_timeout(15000)
        expect.set_options(timeout=15000)
        page.route(ORIGIN + "/empresas/**", serve_panel)
        page.goto(ORIGIN + "/empresas/")
        expect(page.locator("#login-button")).to_be_enabled()
        print("Web loaded company bundle", flush=True)
        page.locator("#account-key").fill(data["key"])
        page.locator("#login-button").click()
        expect(page.locator("#login-view")).to_be_hidden()
        print("Web authenticated", flush=True)
        page.locator("#organization-select").select_option(data["org"])
        page.locator("#organization-open").click()
        if data["phase"] in ("plan", "verify"):
            open_section(page, "missions")
            page.locator("#missions-load").click()
        if data["phase"] in ("return", "approve"):
            review(page, data["phase"])
            if data["field"] and data["phase"] == "approve":
                verify_field(page, data["correction"], data["linked"], data["incident"], data["fueling"])
            if data["correction"] and data["phase"] == "return":
                return_expense(page)
                if data["fueling"]:
                    return_fueling(page)
        elif data["phase"] == "plan":
            expect(page.locator("#mission-create")).to_be_visible()
            if data["field"]:
                from templates import create_departure_template
                open_section(page, "templates")
                create_departure_template(page)
                open_section(page, "missions")
                print("PASS web created departure checklist", flush=True)
            plan(page, data, "Entrega Norte", "Cliente Norte, doca 3", "Entrega programada", 1)
            plan(page, data, "Coleta Sul", "Cliente Sul, portão 2", "Coleta programada", 4)
            print("PASS web manager planned and assigned both missions", flush=True)
        else:
            items = page.locator("#mission-list li")
            expect(items).to_have_count(2)
            expect(items.filter(has_text="Entrega Norte")).to_contain_text("Concluída")
            expect(items.filter(has_text="Coleta Sul")).to_contain_text("aguardando resposta")
            page.get_by_role("button", name="Abrir Entrega Norte").click()
            expect(page.locator("#mission-fields")).to_contain_text("Concluída")
            open_section(page, "overview")
            page.locator("#overview-load").click()
            expect(page.locator("#overview-summary")).to_contain_text("Missões concluídas1")
            print("PASS web manager confirmed one completed mission and one reassignment", flush=True)
            if data["field"]:
                open_section(page, "intel")
                activation = page.locator("#intel-activation")
                expect(activation).to_be_visible()
                expect(activation).to_contain_text("Missões concluídas1 de 2 criadas")
                expect(activation).to_contain_text("Da criação da empresa à primeira missão concluída")
                # Only the eligible submissions count. The inspection, incident,
                # correction and cancellation are outside the sync allowlist.
                expect(activation).to_contain_text("Envios aceitos" + ("10" if data["fueling"] else "9"))
                print("PASS web verified server-confirmed activation metrics", flush=True)
                fuel = "311,52" if data["fueling"] else "324,50"
                approved = "321,52" if data["fueling"] else "334,50" if data["correction"] else "337,00"
                totals = page.locator("#intel-kpi-list li")
                expect(totals.filter(has_text="Gasto com combustível")).to_contain_text(fuel)
                expect(totals.filter(has_text="Custo operacional total")).to_contain_text(approved)
                page.locator("#intel-dimension").select_option("ASSET")
                expect(activation).to_be_hidden()
                page.locator("#intel-target").select_option(data["asset"])
                expect(totals.filter(has_text="Custo operacional total")).to_contain_text(approved)
                print("PASS web verified approved fuel and toll totals for the assigned vehicle", flush=True)
        page.locator("#logout-button").click()
        expect(page.locator("#login-view")).to_be_visible()
        browser.close()


if __name__ == "__main__":
    # A Playwright failure can include typed credentials. Keep only the
    # fixed phase labels on stdout, even when the script runs on its own.
    try:
        main()
    except Exception:
        sys.exit("Synthetic company browser check failed")
