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
        browser = client.chromium.launch(
            executable_path=os.getenv("CHROME_BIN", "/usr/bin/google-chrome"),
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
        for width in (360, 1280):
            page.set_viewport_size({"width": width, "height": 940})
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")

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

        run("AC", 9)
        run("AC", 9)
        segment = page.locator('#mapa [name="type"]')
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
        for i, uf in enumerate(("AL", "AP", "AM", "ES", "RO", "RR", "SE")):
            run(uf, 6 - i)
        run("GO", 0, 429)
        run("AC", 0)
        with page.expect_response(lambda r: r.url == SITE + PRO + "logout") as response:
            panel.get_by_role("button", name="Sair", exact=True).click()
        assert response.value.status == 204
        expect(panel.get_by_role("button", name="Entrar com a chave")).to_be_visible()
        expect(page.locator("#mapa [data-title]")).to_have_text("Frota em Mato Grosso")
        assert not failures, failures
        context.close()
        browser.close()
    print(
        "Passed local signup, login, free example, 10 analyses, replays, refusal and logout."
    )


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("--port", required=True, type=int)
    args.add_argument(
        "--dist", type=Path, default=Path(__file__).resolve().parents[1] / "dist"
    )
    options = args.parse_args()
    verify(options.dist.resolve(), options.port)
