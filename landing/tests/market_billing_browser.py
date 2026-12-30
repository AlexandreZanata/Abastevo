"""Exercise a disposable local Mercado Pro API and compiled landing with Chromium.

The browser sees the site's exact HTTPS origin. Every network request is
intercepted, and the only upstream is a loopback development API with sales off.
No traces, screenshots, response bodies or account credentials are recorded.
"""

import argparse
import http.client
import json
import os
import secrets
import shutil
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

SITE = "https://abastevo.com.br"
PRO = "/v1/market/pro/"
ALLOWED = {
    "/v1/accounts/keys",
    "/v1/accounts/keys/login",
    *(PRO + op for op in ("catalog", "status", "opportunities", "compare", "logout")),
}


def simulated_sales(page):
    """Only synthetic local responses. Never visit a payment link."""
    now = datetime.now(timezone.utc)
    end = (now + timedelta(days=28)).isoformat()
    status = {
        "state": "free",
        "active": False,
        "cancelling": False,
        "can_manage": False,
        "free_limit": 10,
        "free_used": 0,
        "free_remaining": 10,
        "free_renews_at": end,
        "start": "",
        "end": "",
    }
    requests = []
    proof = {"family_id": "synthetic", "access_token": "synthetic"}
    checkout = "https://checkout.stripe.com/c/pay/cs_test_example"
    portal = "https://billing.stripe.com/p/session/synthetic"

    def simulate(route):
        req = route.request
        path = urlsplit(req.url).path
        if path == "/v1/accounts/keys/login":
            return route.fulfill(
                json={
                    "account": {"account_id": "example"},
                    "session": {
                        **proof,
                        "account_id": "example",
                        "access_expires_at": end,
                    },
                }
            )
        if path == PRO + "catalog":
            return route.fulfill(
                json={
                    "sales": True,
                    "amount_centavos": 4990,
                    "interval": "month",
                    "currency": "BRL",
                    "free_limit": 10,
                }
            )
        if path == "/v1/usage/web":
            return route.fulfill(status=204)
        assert req.method == "POST" and req.post_data_json == proof
        requests.append(path)
        if path == PRO + "status":
            return route.fulfill(json=status)
        if path == PRO + "logout":
            return route.fulfill(status=204)
        assert path in (PRO + "checkout", PRO + "portal")
        return route.fulfill(
            json={"url": checkout if path == PRO + "checkout" else portal}
        )

    page.route(SITE + "/v1/**", simulate)
    page.goto(SITE + "/mercado/pro/?pagamento=sucesso")
    account = page.locator("#conta")
    expect(account).to_contain_text("Se já pagou")
    expect(page).to_have_url(SITE + "/mercado/pro/")
    account.get_by_label("Chave da conta").fill("a" * 32)
    account.get_by_text("Entrar com a chave").click()
    buy = account.get_by_role("button", name="Assinar Mercado Pro")
    buy.click()
    expect(account).to_contain_text("Confirme o valor")
    assert requests == [PRO + "status"]
    expect(account.locator('a[href="/termos/#mercado-pro"]')).to_be_visible()
    expect(account.locator('a[href="/privacidade/#mercado-pro"]')).to_be_visible()
    account.get_by_label("Aceito a cobrança").check()
    buy.click()
    handoff = account.locator(".ma-handoff")
    expect(handoff).to_have_attribute("href", checkout)
    expect(handoff).to_have_attribute("rel", "noopener noreferrer")
    expect(account).to_contain_text("Saldo de 10 de 10")
    status.update(
        state="active", active=True, can_manage=True, start=now.isoformat(), end=end
    )
    account.get_by_text("Atualizar status").click()
    expect(account).to_contain_text("Mercado Pro ativo")
    expect(account).not_to_contain_text("Faça 10 análises")
    expect(handoff).not_to_have_attribute("href", checkout)
    expect(buy).to_be_hidden()
    account.get_by_text("Gerenciar assinatura").click()
    expect(handoff).to_have_attribute("href", portal)
    status.update(cancelling=True)
    account.get_by_text("Atualizar status").click()
    expect(account).to_contain_text("sem renovação")
    expect(handoff).to_be_hidden()
    assert requests.count(PRO + "checkout") == requests.count(PRO + "portal") == 1
    account.get_by_role("button", name="Sair", exact=True).click()


def check_account_layout(page):
    # A viewport resize can resolve while Chromium is still painting the
    # old desktop navigation. Measure the first complete responsive layout.
    for width, zoom in ((360, 1), (1280, 1), (320, 1), (720, 2), (768, 1), (1280, 1)):
        page.set_viewport_size({"width": width, "height": 940})
        page.evaluate("z => { document.documentElement.style.zoom = z }", zoom)
        page.evaluate("document.fonts.ready")
        page.evaluate(
            "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))"
        )
        size = page.evaluate("() => [innerWidth, document.documentElement.scrollWidth]")
        assert size[0] == width and size[1] <= size[0], (width, zoom, size)
        if width <= 768:
            menu = page.locator(".nav-button")
            expect(menu).to_be_in_viewport(ratio=1)
            assert menu.evaluate(
                "el => Math.min(el.offsetHeight, el.offsetWidth) >= 44"
            )


def verify(root, port):
    if not (root / "mercado/pro/index.html").is_file():
        raise SystemExit("Build the real-data landing first")
    recorded = []
    failures = []

    def api(method, path, body=None, headers=None):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=20)
        try:
            conn.request(method, path, body, headers or {})
            response = conn.getresponse()
            return response.status, response.read()
        finally:
            conn.close()

    code, body = api("GET", PRO + "catalog")
    plan = json.loads(body)
    assert code == 200 and plan["sales"] is False and plan["free_limit"] == 10

    def local(route):
        req = route.request
        url = urlsplit(req.url)
        if url.scheme != "https" or url.netloc != "abastevo.com.br":
            failures.append("Unexpected origin")
            route.abort()
            return
        if url.path.startswith("/v1/"):
            if url.path == "/v1/usage/web":
                route.fulfill(status=204)
                return
            if url.path not in ALLOWED or url.query:
                failures.append("Unexpected API path")
                route.abort()
                return
            headers = {
                k: v
                for k, v in req.all_headers().items()
                if k in {"origin", "authorization", "content-type", "x-abastevo-family"}
            }
            status, payload = api(req.method, url.path, req.post_data_buffer, headers)
            recorded.append((url.path, status))
            route.fulfill(status=status, body=payload, content_type="application/json")
            return
        target = (root / url.path.lstrip("/")).resolve()
        if target.is_dir():
            target = target / "index.html"
        if target.is_relative_to(root) and target.is_file():
            route.fulfill(path=target)
        else:
            route.fulfill(status=404)

    with sync_playwright() as client:
        chrome = os.getenv("CHROME_BIN")
        if not chrome and not os.getenv("PANEL_PYTHON"):
            chrome = shutil.which("google-chrome")
        browser = client.chromium.launch(
            executable_path=chrome,
            args=[
                "--disable-background-networking",
                "--host-resolver-rules=MAP * ~NOTFOUND",
            ],
        )
        context = browser.new_context(service_workers="block", reduced_motion="reduce")
        context.route("**/*", local)
        page = context.new_page()
        page.set_default_timeout(25000)
        expect.set_options(timeout=25000)
        page.on("pageerror", lambda _: failures.append("Page error"))
        assert page.goto(SITE + "/mercado/pro/").ok
        form = page.locator("#mapa form")
        region = form.locator('select[name="uf"]')
        submit = form.locator('button[type="submit"]')
        feedback = page.locator(".mp-feedback")
        panel = page.locator("#conta")
        balance = panel.locator(".ma-balance")
        expect(submit).to_be_visible()
        expect(panel).to_contain_text("Novas assinaturas estão pausadas")
        region.select_option("MT")
        submit.click()
        expect(feedback).to_contain_text("Nenhuma análise usada")
        assert not any(path == PRO + "opportunities" for path, _ in recorded)
        panel.get_by_role("button", name="Criar conta", exact=True).click()
        panel.get_by_label("Nome de usuário").fill("teste" + secrets.token_hex(6))
        panel.get_by_role("checkbox", name="Li e aceito", exact=False).check()
        panel.get_by_role("button", name="Criar conta grátis").click()
        panel.get_by_role("checkbox", name="Guardei minha chave", exact=False).check()
        panel.get_by_role("button", name="Entrar e testar grátis").click()
        expect(balance).to_contain_text("10 de 10")
        assert ("/v1/accounts/keys", 201) in recorded
        assert ("/v1/accounts/keys/login", 200) in recorded
        assert not panel.get_by_role("button", name="Assinar Mercado Pro").is_visible()
        check_account_layout(page)

        def run(uf, remaining, expected=200):
            region.select_option(uf)
            with page.expect_response(
                lambda r: r.url == SITE + PRO + "opportunities"
            ) as received:
                submit.click()
            assert received.value.status == expected, (uf, received.value.status)
            if expected == 429:
                expect(feedback).to_contain_text("10 análises grátis")
            else:
                expect(feedback).to_contain_text("Consulta concluída")
                expect(page.locator("#mapa [data-title]")).to_contain_text(uf)
            expect(balance).to_contain_text(f"Saldo de {remaining} de 10")

        segment = page.locator('#mapa [name="type"]')
        region.select_option("AM")
        expect(page.locator("#mapa [data-title]")).to_contain_text("Amazonas")
        expect(page.locator("#regions path")).to_have_count(62)
        expect(balance).to_contain_text("Saldo de 10 de 10")
        segment.select_option(label="Automóvel")
        assert not any(path == PRO + "opportunities" for path, _ in recorded)
        run("AC", 9)
        run("AC", 9)
        segment.select_option(label="Caminhão")
        run("AC", 8)
        page.locator("#metric").select_option("growth")
        expect(page.locator(".mp-detail")).not_to_contain_text("—")
        segment.select_option(index=0)
        page.locator(".mp-tabs button").last.click()
        page.locator("#comparacao input").fill("Cuiaba")
        page.locator(".mp-matches button").first.click()

        def compare():
            with page.expect_response(
                lambda r: r.url == SITE + PRO + "compare"
            ) as received:
                page.locator('#comparacao [type="submit"]').click()
            assert received.value.status == 200
            expect(balance).to_contain_text("Saldo de 7 de 10")
            expect(page.locator(".mp-comparison")).to_contain_text("Cuiabá")
            expect(page.locator(".mp-comparison")).to_contain_text("Sorriso")

        compare()
        page.locator(".mp-chips button").first.click()
        page.locator("#comparacao input").fill("Sorriso")
        page.locator(".mp-matches button").first.click()
        compare()
        page.locator(".mp-tabs button").first.click()
        segment.select_option(label="Automóvel")
        for i, uf in enumerate(("AL", "AP", "AM", "ES", "RO", "RR", "SE")):
            run(uf, 6 - i)
        run("GO", 0, 429)
        run("AC", 0)
        segment.select_option(index=0)
        region.select_option("BR")
        expect(page.locator("#regions path")).to_have_count(27)
        expect(balance).to_contain_text("Saldo de 0 de 10")
        assert len([p for p, _ in recorded if p == PRO + "opportunities"]) == 12
        with page.expect_response(lambda r: r.url == SITE + PRO + "logout") as response:
            panel.get_by_role("button", name="Sair", exact=True).click()
        assert response.value.status == 204
        expect(panel.get_by_role("button", name="Entrar com a chave")).to_be_visible()
        expect(page.locator("#mapa [data-title]")).to_have_text("Frota em Mato Grosso")
        simulated_sales(page)
        assert not failures, failures
        context.close()
        browser.close()
    print(
        "Passed local signup, login, 10 analyses, replays, refusal, logout and simulated billing UI."
    )


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("--port", required=True, type=int)
    args.add_argument(
        "--dist", type=Path, default=Path(__file__).resolve().parents[1] / "dist"
    )
    options = args.parse_args()
    verify(options.dist.resolve(), options.port)
