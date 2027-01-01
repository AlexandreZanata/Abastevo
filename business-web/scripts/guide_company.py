"""Company administration lessons with synthetic, local and read-only records."""
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from connections import Cards, CONNECTION, CSV, upload
from dispatchreview import Operations
from missionboard import MEMBER, ORG, uid
from panels import open_section
from workspace import ORIGIN


def run(studio, capture):
    class Account(studio):
        pending = False
        statements = Cards()

        def route(self, route):
            request = route.request
            assert request.url.startswith(ORIGIN+"/")
            path = urlparse(request.url).path
            headers = {"Cache-Control":"no-store"}
            start, end = "2026-11-21T10:00:00Z", "2026-12-21T12:00:00Z"
            def send(**kw):
                return route.fulfill(headers=headers, json={"data_mode":"SYNTHETIC", **kw})
            def items(key, rows):
                return send(**{key:rows},next_cursor="")
            if path.endswith("/legal-entities/list") or "/legal-entities/" in path and path.endswith("/read"):
                companies = [
                    dict(id=uid(301), legal_name="Transportadora de demonstração", identifier="Cadastro sintético",
                         kind="COMPANY", revision=1, state="DECLARED", data_mode="SYNTHETIC"),
                    dict(id=uid(302), legal_name="Titular de demonstração", identifier="***.***.***-**",
                         kind="NATURAL_PERSON", revision=1, state="DECLARED", data_mode="SYNTHETIC")]
                if path.endswith("/list"):
                    return items("items", companies)
                return send(**next(c for c in companies if c["id"]==path.split("/")[-2]))
            if path.endswith("/lifecycle/open-items"):
                return send(state="ACTIVE",revision=1,closes_at=None,open_items=dict(
                    trips=0, agreements=0, reviews=1, held_operations=0, open_payables=0, station_authorities=0, active_grants=0))
            if path.endswith("/ownership-transfer/read"):
                if not self.pending:
                    return route.fulfill(status=404,headers=headers,json=dict(error=dict(code="NOT_FOUND")))
                return send(transfer_id=uid(400),org_id=ORG,initiator_membership_id=uid(401),target_membership_id=MEMBER,
                            state="PENDING",step_down_to_admin=True,expires_at=end)
            if path.endswith("/settings/responsibility-members/list"):
                return send(membership_id=MEMBER, next_after_membership_id="",
                            members=[dict(membership_id=uid(401),display_name="Responsável de demonstração")])
            if path.endswith("/data/keys/list"):
                return items("keys", [dict(id=uid(510),state="ACTIVE",revision=1,scopes=["regional.read"],issued_at=start,
                                           expires_at=end,label="Integração de exemplo")])
            if path.endswith("/data/watchlists/list"):
                return items("watchlists",[dict(id=uid(511),dataset="dados-sinteticos",fuel="DIESEL_S10",active=True,
                                                baseline_revision="1",last_observed_revision="2")])
            if path.endswith("/data/usage/read"):
                return send(observed_at=start,enabled=True,next_cursor="",term=dict(start=start,end=end,used="120",ceiling="1000"),
                            datasets=[dict(key="dados-sinteticos",name="Preços de demonstração",region="MT",method="MEDIAN",
                                           minimum_stations=10,revision="2")])
            if path.endswith("/station-agreements/list"):
                return items("agreements",[dict(id=uid(80),org_label="Transportes do Vale",station_id=uid(81),
                                              state="ACTIVE",usable=True,revision=2,valid_from=start,valid_until=end,
                                              terms=[dict(fuel_product="DIESEL_S10",unit="LITRE",price_milli_brl=6010)])])
            if path.endswith("/employees/list"):
                if (request.post_data_json or {}).get("search") == "Lima":
                    return items("items", [dict(p,id=uid(1000+i),display_name="Ana Lima",registration_number="F-"+str(1000+i))
                                           for i,p in enumerate(Operations().people)])
                return items("items", Operations().people)
            if path.endswith("/support/list"):
                return send(category="FUEL_CARD_IMPORT", duration_minutes=120,
                            batches=[dict(batch_id=uid(901),total=12,unmatched=2,confirmed_at=start)],
                            items=[dict(state="REQUESTED",request_id=uid(902),revision=1,views=0,expires_at=end),
                                   dict(state="ACTIVE",request_id=uid(903),batch_id=uid(901),revision=2,views=1,expires_at=end)])
            if "/integrations/connections/" in path:
                code, data = self.statements.answer(path,request.post_data_json,request.headers.get("x-csrf"))
                return route.fulfill(status=code,headers=headers,json=data)
            return super().route(route)

    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        page = browser.new_page(viewport={"width":1360,"height":830},locale="pt-BR",timezone_id="America/Sao_Paulo")
        page.clock.set_fixed_time("2026-11-21T12:00:00Z")
        errors = []
        page.on("pageerror",lambda error:errors.append(str(error)))
        api = Account()
        page.route("**/*",api.route)
        page.goto(ORIGIN+"/empresas/")
        q = page.locator
        q("#account-key").fill("a"*32)
        q("#account-key").press("Enter")
        q("#company-choices button").press("Enter")
        expect(q("#selected-company")).to_have_text("Transportes do Vale")
        open_section(page,"legal")
        q("#legal-load").click()
        q("#legal-new summary").click()
        capture(page,"legal-form","#legal-name")
        q("#legal-new summary").click()
        q("#legal-list button").first.click()
        q("#legal-add summary").click()
        capture(page,"legal-place","#legal-branch-number")
        q("#legal-list button").last.click()
        capture(page,"legal-private","#legal-reveal")
        open_section(page,"ownership")
        q("#ownership-load").click()
        capture(page,"archive","#ownership-archive")
        q("#ownership-offer summary").click()
        q("#ownership-people").click()
        capture(page,"transfer","#ownership-person")
        q("#ownership-end summary").click()
        capture(page,"close-company","#ownership-confirmation")
        api.pending=True
        q("#ownership-load").click()
        capture(page,"receive-company","#ownership-accept")
        open_section(page,"data")
        capture(page,"key-create","#data-key-label")
        capture(page,"key-replace",page.get_by_role("button",name="Rotacionar",exact=True))
        open_section(page,"pricewatches")
        q("#pricewatches-load").click()
        capture(page,"price-stop",page.get_by_role("button",name="Parar de acompanhar",exact=False))
        open_section(page,"subscription")
        capture(page,"plan-limits","#subscription-list li")
        open_section(page,"agreements")
        q("#authorization-issue-section summary").click()
        q("#authorization-search").fill("Lima")
        q("#authorization-search").press("Enter")
        expect(q("#authorization-employee-input")).to_contain_text("F-1001")
        q("#authorization-employee-input").select_option(uid(1001))
        capture(page,"employee-search","#authorization-search")
        capture(page,"authorize","#authorization-agreement-input")
        capture(page,"suspend",page.get_by_role("button",name="Suspender convênio",exact=False))
        open_section(page,"support")
        q("#support-load").click()
        capture(page,"access",q("#support-panel select"))
        capture(page,"access-end",page.get_by_role("button",name="Encerrar acesso",exact=False))
        open_section(page,"connections")
        q("#connections-load").click()
        details = q("#connections-panel summary").filter(has_text="Configurar uma conexão")
        capture(page,"configure",details)
        q("#connections-choice").select_option(CONNECTION)
        capture(page,"import-card","#connections-file")
        upload(page,CSV)
        capture(page,"match-card","#connections-confirm")
        assert not errors, errors
        browser.close()
