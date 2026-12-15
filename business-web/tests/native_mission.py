"""Optional Chromium half of TestMissionNativeSourceFixture. Local synthetic inputs only."""
import json
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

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


def review(page, phase):
    reason = "Conferir o encerramento da viagem"
    returning = phase == "return"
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
            page.locator("#missions-load").click()
        if data["phase"] in ("return", "approve"):
            review(page, data["phase"])
        elif data["phase"] == "plan":
            expect(page.locator("#mission-create")).to_be_visible()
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
            page.locator("#overview-load").click()
            expect(page.locator("#overview-summary")).to_contain_text("Missões concluídas1")
            print("PASS web manager confirmed one completed mission and one reassignment", flush=True)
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
