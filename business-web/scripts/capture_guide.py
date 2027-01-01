#!/usr/bin/env python3
"""Recreate the public company guide from local Chromium fixtures only."""
import argparse
import hashlib
import json
import os
import re
import sys
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import BrowserType, expect, sync_playwright

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "tests"))
from workspace import ACCOUNT, ORIGIN, Company, DIST
from panels import open_section
from checkpanel import Dist
import connections
import dispatchreview
import fieldops
import guide_company
import guide_operations
import finance


class Studio(Company):
    """One synthetic account with a full menu. Unloaded lists have no records."""
    def __init__(self):
        super().__init__()
        self.directory[0]["data_mode"] = "SYNTHETIC"
        self.permissions = re.findall(r"^  '([a-z._]+)':", (ROOT / "src/rolehelp.ts").read_text(), re.M)

    def route(self, route):
        path = urlparse(route.request.url).path
        assert route.request.url.startswith(ORIGIN + "/")
        if path.startswith("/empresas/") or path.endswith(("/contexts/list", "/setups/list", "/login", "/session/read")):
            return super().route(route)
        assert path.startswith("/v1/") and route.request.method == "POST", path
        when, end = "2026-11-21T12:00:00Z", "2026-12-21T12:00:00Z"
        data = dict(items=[], events=[], alerts=[], findings=[], plans=[], compliance=[], work_orders=[],
                    tanks=[], keys=[], grants=[], max_revision=0, next_cursor="", data_mode="SYNTHETIC")
        if path.endswith("/contexts/read"):
            data = dict(account_id=ACCOUNT, organization=self.directory[0], permissions=self.permissions,
                        time_zone="America/Sao_Paulo", invitation_validity_days=7, invitation_grants=[])
        elif path.endswith("/subscriptions/plan/read"):
            data = dict(observed_at=when, plans=[dict(product="fleet", name="Frota de demonstração", revision="2",
                        state="ACTIVE", term_start=when, term_end=end, term_current=True, confirmed_paid=False,
                        capabilities=["organizations"], limits={"active_vehicles": "12"})])
        elif path.endswith("/data/usage/read"):
            data.update(observed_at=when, enabled=True, datasets=[],
                        term=dict(start=when, end=end, used="15", ceiling="2500"))
        elif path.endswith("/kpis/overview"):
            data["overview"] = dict(dimension="ORG", include_pending=False, values=[])
        return route.fulfill(headers={"Cache-Control": "no-store"}, json=data)


class FiscalStudio(Studio):
    """The same account in a company that has the Fiscal beta. The other captures show a menu without it."""
    def route(self, route):
        path = urlparse(route.request.url).path
        if path.endswith("/contexts/read"):
            data = dict(account_id=ACCOUNT, organization=self.directory[0], permissions=self.permissions, features=["fiscal"],
                        time_zone="America/Sao_Paulo", invitation_validity_days=7, invitation_grants=[])
        elif path.endswith("/fiscal/overview/read"):
            when = "2026-11-20T13:05:00Z"
            zero = dict(original_id="", recorded_at=when, revenue_centavos=0, expense_centavos=0, cost_centavos=0, adjustment_centavos=0)
            data = dict(more=False, next_cursor="", drafts=[],
                billing=dict(state="DISABLED", can_write=True, sales=False, plan="", portal_url=""),
                items=[dict(sku="FILTRO-01", unit="UN", quantity_milli=18000, value_centavos=45000, revision=2)],
                entries=[
                    dict(zero, operation_id=f"{2:08x}-0000-4000-8000-000000000000", sku="FILTRO-01", unit="UN", kind="SALE",
                         quantity_delta_milli=-2000, value_delta_centavos=-5000, revenue_centavos=9000, cost_centavos=5000),
                    dict(zero, operation_id=f"{1:08x}-0000-4000-8000-000000000000", sku="FILTRO-01", unit="UN", kind="PURCHASE",
                         quantity_delta_milli=20000, value_delta_centavos=50000)])
        else:
            return super().route(route)
        return route.fulfill(headers={"Cache-Control": "no-store"}, json=data)


def speak_portuguese():
    """Date and file fields follow the language of the browser, not of the page.

    The areas start their own browsers, so this sets it for all of them. It
    needs the full Chromium: the headless shell writes these fields in English.
    """
    os.environ.update(LANG="pt_BR.UTF-8", LANGUAGE="pt_BR:pt", LC_ALL="pt_BR.UTF-8")
    launch = BrowserType.launch
    BrowserType.launch = lambda self, **options: launch(self, **{"channel": "chromium", "args": ["--lang=pt-BR"], **options})


def photograph(page, name, selector, folder):
    assert urlparse(page.url).hostname == "127.0.0.1" and re.fullmatch("[a-z0-9-]+", name)
    target = page.locator(selector).first if isinstance(selector, str) else selector
    expect(target).to_be_visible()
    page.evaluate("document.fonts.ready")
    target.evaluate("e => e.scrollIntoView({block:'center',inline:'nearest',behavior:'instant'})")
    page.wait_for_timeout(180)
    box = target.evaluate("""e => {
      const r = e.getBoundingClientRect();
      const outline = document.createElement('div');
      outline.id = 'guide-annotation';
      Object.assign(outline.style, {position:'fixed',pointerEvents:'none',zIndex:'2147483647',
        left:(r.x-6)+'px',top:(r.y-6)+'px',width:(r.width+12)+'px',height:(r.height+12)+'px',
        boxSizing:'border-box',border:'4px solid #e00013',boxShadow:'0 0 0 2px white',borderRadius:'4px'});
      document.body.append(outline);
      return [r.x,r.y,r.right,r.bottom,innerWidth,innerHeight].map(Math.round);
    }""")
    try:
        x, y, right, bottom, width, height = box
        assert x >= 5 and y >= 5 and right <= width-5 and bottom <= height-5, (name, box)
        page.screenshot(path=folder / (name+".jpg"), type="jpeg", quality=86, animations="disabled", caret="hide")
        print(name, box)
        return [(x+right)//2, (y+bottom)//2]
    finally:
        page.locator("#guide-annotation").evaluate("e=>e.remove()")


def panels(browser, capture):
    api = Studio()
    page = browser.new_page(viewport={"width":1360,"height":830}, locale="pt-BR",
                            timezone_id="America/Sao_Paulo", reduced_motion="reduce")
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.route("**/*", api.route)
    page.clock.set_fixed_time("2026-11-21T12:00:00Z")
    page.goto(ORIGIN+"/empresas/")
    q = page.locator
    expect(q("#login-button")).to_be_enabled()
    capture(page, "login", "#account-key")
    q("#account-key").fill("a"*32)
    q("#account-key").press("Enter")
    capture(page, "choose", "#company-choices button")
    q("#company-choices button").press("Enter")
    expect(q("#selected-company")).to_have_text("Transportes do Vale")
    expect(q("#workspace")).to_have_attribute("aria-busy","false")
    capture(page, "home", "#overview-load")
    capture(page, "switch", "#organization-select")
    capture(page, "settings", "#company-settings-link")
    menu = q("#workspace-nav a[data-view][href^='#']:not([hidden]):not(#home-section-link)").evaluate_all(
        "links=>links.map(e=>e.hash.slice(1))")
    assert len(menu) == 45, menu
    for key in menu:
        if key in ("ops", "exports"):
            continue
        open_section(page, key)
        panel = q("#workspace > section:visible").first
        if key in ("intel", "subscription", "data"):
            expect(panel).not_to_contain_text("Não foi possível")
        capture(page, key, panel.locator("button:visible,select:visible,input:visible,summary:visible").first)
        for image, selector in EXTRA.get(key, {}).items():
            capture(page, image, selector)
    q("#create-company-link").click()
    capture(page, "setup", "#setup-name")
    capture(page, "consent", "#setup-terms")
    assert not errors, errors
    page.close()


EXTRA = {
    "expenses": {"expense-state": "#expenses-state"},
    "employees": {"employee-filter": "#employee-access-filter", "jobs": "#employee-load-jobs"},
    "roles": {"role-history": "#roles-history"},
    "delegations": {"delegate": "#delegations-new", "delegate-history":"#delegations-history"},
    "structure": {"structure-kind": "#structure-kind"},
    "fleet": {"fleet-find":"#fleet-search", "readings":"#held-load"},
    "suppliers": {"supplier-new":"#suppliers-new"},
    "imports": {"import-model":"#imports-model","import-file":"#imports-file"},
    "templates": {"template-new":"#templates-new","template-assign":"#templates-fleet-load"},
    "intel": {"detect":"#intel-detect-btn", "indicator":"#intel-dimension"},
    "history": {"history-model":"#history-model","history-file":"#history-file"},
    "budgets": {"budget-create":"#budgets-panel summary"},
    "periods": {"period-list":"#periods-load"},
    "audit": {"audit-target":"#audit-target_type"},
    "notices": {"notice-prefs":"#notices-preferences"},
    "maintenance": {"orders":"#maintenance-orders","work-review":"#maintenance-review"},
    "agreements": {"agreement-new":"#agreements-panel summary"},
}


def fiscal(browser, capture):
    page = browser.new_page(viewport={"width":1360,"height":830}, locale="pt-BR",
                            timezone_id="America/Sao_Paulo", reduced_motion="reduce")
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.route("**/*", FiscalStudio().route)
    page.clock.set_fixed_time("2026-11-21T12:00:00Z")
    page.goto(ORIGIN+"/empresas/")
    q = page.locator
    q("#account-key").fill("a"*32)
    q("#account-key").press("Enter")
    q("#company-choices button").press("Enter")
    open_section(page, "fiscal")
    capture(page, "fiscal", "#fiscal-load")
    q("#fiscal-load").click()
    q("#fiscal-kind").select_option("SALE")
    q("#fiscal-sku").fill("FILTRO-01")
    q("#fiscal-quantity").fill("1")
    q("#fiscal-amount").fill("45,00")
    capture(page, "fiscal-entry", "#fiscal-post")
    q("#fiscal-documents summary").click()
    q("#fiscal-sale").select_option(index=1)
    q("#fiscal-model").select_option(index=1)
    capture(page, "fiscal-draft", "#fiscal-prepare button")
    assert not errors, errors
    page.close()


def fiscal_reports(browser, origin, capture):
    """Synthetic Fiscal records only. Keep XML content and document IDs out of the guide."""
    from checkpanel import session
    from fiscal_accountant import Accountant
    from fiscal_archive import Archive

    errors = []
    for key, api in (("fiscalaccountant", Accountant()), ("fiscalarchive", Archive())):
        context, page = session(browser, origin, api, errors, section=key, locale="pt-BR",
                                timezone_id="America/Cuiaba", reduced_motion="reduce")
        page.set_viewport_size({"width": 1360, "height": 830})
        q = page.locator
        if key == "fiscalaccountant":
            q("#fiscalaccountant-from").fill("2026-11")
            q("#fiscalaccountant-to").fill("2026-12")
            capture(page, "fiscal-income", "#fiscalaccountant-income-load")
            q("#fiscalaccountant-income-load").click()
            expect(q("#fiscalaccountant-statement h4")).to_have_text("Total de 11/2026 a 12/2026")
            capture(page, "fiscal-balances", "#fiscalaccountant-ageing-load")
        else:
            q("#fiscalarchive-month").fill("2026-12")
            capture(page, "fiscal-archive", "#fiscalarchive-load")
            q("#fiscalarchive-load").click()
            rows = q("#fiscalarchive-list > li")
            expect(rows).to_have_count(2)
            capture(page, "fiscal-xml", rows.first.get_by_role("button", name="Baixar XML"))
        assert not errors, errors
        context.close()


def onboarding(capture):
    import formstates
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        page = browser.new_page(viewport={"width":1360, "height":850}, locale="pt-BR", timezone_id="America/Recife")
        page.route("**/*", formstates.Server().route)
        def approved(route):
            data = formstates.snapshot("America/Recife")
            data["organization"]["state"] = "PENDING_SETUP"
            route.fulfill(headers={"Cache-Control":"no-store"}, json=data)
        page.route("**/settings/read", approved, times=1)
        page.goto(formstates.ORIGIN + "/empresas/criar/")
        formstates.sign_in(page)
        q = page.locator
        q("#setup-name").fill("Empresa sintética")
        capture(page, "first-unit", "#setup-unit-name")
        q("#setup-unit-name").fill("Matriz")
        q("#setup-kind-other").check()
        q("#setup-terms").check()
        q("#setup-create-submit").click()
        expect(q("#setup-activate")).to_be_enabled()
        capture(page, "finish-setup", "#setup-activate")
        q("#setup-refresh").click()
        capture(page, "open-company", "#setup-open-workspace")
        capture(page, "consult-settings", "#setup-settings-form select")
        browser.close()


def maps(atlas, capture):
    length = atlas.stat().st_size
    def roads(route):
        start, end = map(int, re.fullmatch(r"bytes=(\d+)-(\d+)", route.request.headers["range"]).groups())
        assert 0 <= start <= end < length and end-start < 16*1024*1024
        with atlas.open("rb") as f:
            f.seek(start)
            data = f.read(end-start+1)
        return route.fulfill(status=206, body=data, headers={"Content-Range":f"bytes {start}-{end}/{length}"})
    fieldops.verify(intercept=roads, capture=capture)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--atlas", type=Path)
    parser.add_argument("--reports", type=Path)
    parser.add_argument("areas", nargs="*", help="panels, fiscal, fiscal-reports, onboarding, company, operations, dispatch, finance, accounts, maps, trackers, monitoring, reports")
    args = parser.parse_args()
    speak_portuguese()
    args.out.mkdir(parents=True, exist_ok=True)
    manifest = {}
    def capture(page, name, selector):
        assert name not in manifest, name
        focus = photograph(page, name, selector, args.out)
        digest = hashlib.sha256((args.out / (name+".jpg")).read_bytes()).hexdigest()
        manifest[name] = dict(sha256=digest, focus=focus)

    expect.set_options(timeout=15000)
    areas = args.areas or ["panels","fiscal","fiscal-reports","onboarding","company","operations","dispatch","finance","accounts","maps","trackers","monitoring","reports"]
    for area in areas:
        if area == "company":
            guide_company.run(Studio, capture)
        elif area == "onboarding":
            onboarding(capture)
        elif area == "operations":
            guide_operations.run(capture)
        elif area == "accounts":
            import guide_finance
            guide_finance.run(capture)
        elif area == "dispatch":
            dispatchreview.verify(capture)
        elif area == "monitoring":
            import guide_monitoring
            guide_monitoring.run(capture)
        elif area == "finance":
            finance.run(capture)
        elif area == "maps":
            assert args.atlas and args.atlas.suffix == ".abmap"
            maps(args.atlas, capture)
        elif area == "reports":
            import reportcheck
            assert args.reports
            reportcheck.run(args.reports, capture)
        elif area in ("trackers","panels","fiscal","fiscal-reports"):
            with sync_playwright() as pw:
                browser = pw.chromium.launch()
                if area == "panels":
                    panels(browser, capture)
                elif area == "fiscal":
                    fiscal(browser, capture)
                else:
                    server = ThreadingHTTPServer(("127.0.0.1",0), partial(Dist, directory=str(DIST)))
                    threading.Thread(target=server.serve_forever,daemon=True).start()
                    try:
                        origin = f"http://127.0.0.1:{server.server_address[1]}"
                        if area == "fiscal-reports":
                            fiscal_reports(browser, origin, capture)
                        else:
                            connections.tracker_checks(browser, origin, None, capture)
                    finally:
                        server.shutdown()
                        server.server_close()
                browser.close()
        else:
            parser.error("unknown area "+area)
    (args.out/"index.json").write_text(json.dumps(manifest, indent=2, sort_keys=True)+"\n")


if __name__ == "__main__":
    main()
