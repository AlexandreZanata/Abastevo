#!/usr/bin/env python3
"""Local synthetic manager acceptance. No accounts, device data or remote requests."""
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from checkpanel import report, run
from missionboard import ACCOUNT, AT, DRIVER, MEMBER, SPARE, VEHICLE, asset, uid
from panels import offered, open_section
from triplist import Company as Trips, fact
from workspace import Company, ORIGIN, check_layout


class Operations(Company):
    def __init__(self):
        super().__init__()
        self.directory[0]["data_mode"] = "SYNTHETIC"
        self.permissions = ["idn.employee.read", "auth.role.assign", "fleet.asset.read",
                            "trip.mission.manage", "check.incident.manage", "trip.trip.read"]
        self.scoped = []
        self.paths = []
        self.deny = ""
        self.partial = False
        self.people = [dict(id=uid(40 + i), display_name=name, registration_number=f"F-0{i+1}", work_email="",
                            work_phone="", job_title="Motorista", home_unit_id="", state="ACTIVE", access_state="NONE",
                            identity_revision=1, profile_revision=1, merged_into="")
                       for i, name in enumerate(["Bruno Sintético", "Carla Sintética"])]
        self.fleet = [dict(asset(key), name=name, category=dict(id=uid(90), label="Passeio"),
                           tanks=[dict(role="MAIN", products=products, unit="L", capacity_milli=capacity)])
                      for key, name, products, capacity in [(VEHICLE, "Veículo de apoio", ["ETHANOL", "GASOLINE_REGULAR"], "55000"),
                                                            (SPARE, "Van escolar", ["DIESEL_S10"], "80000")]]
        plan = dict(revision=2, destination=dict(kind="TEXT", text="Terminal Norte"), reason="Transporte da equipe",
                    load=dict(kind="PASSENGERS", count=3), planned_at=AT)
        self.mission.update(revision=3, title="Saída da equipe de apoio", state="ASSIGNED", assignee_employee_id=DRIVER, plan=plan)
        self.other = dict(self.mission, mission_id=uid(52), title="Equipe de vistoria", asset_id=SPARE,
                          starts_at="2026-11-17T11:10:00Z", ends_at="2026-11-17T13:10:00Z")
        self.latest = run(uid(71), asset_id=VEHICLE)
        self.earlier = run(uid(72), asset_id=VEHICLE, started_at="2026-11-15T13:00:00Z",
                           completed_at="2026-11-15T13:40:00Z", received_at="2026-11-15T13:41:00Z")
        self.case = report(uid(74), asset_id=VEHICLE, occurred_at="2026-11-15T13:00:00Z", received_at="2026-11-15T13:00:00Z",
                           updated_at="2026-11-15T13:00:00Z", attachments=[])
        trip = Trips()
        self.done = dict(trip.done, asset_id=VEHICLE, asset_label="Veículo de apoio", held_records=0)
        self.next = dict(trip.running, asset_id=VEHICLE, asset_label="Veículo de apoio",
                         started_at="2026-11-16T12:25:00Z", reporting_day="2026-11-16")
        self.view = dict(trip.view, **self.done, handovers=[], timeline=[
            fact("START", self.done["started_at"]), fact("PAUSE", "2026-11-16T09:00:00Z"),
            fact("RESUME", "2026-11-16T09:20:00Z"), fact("FINISH", self.done["ended_at"])])

    def route(self, route):
        path = urlparse(route.request.url).path
        assert route.request.url.startswith(ORIGIN + "/")
        if not path.startswith("/v1/"):
            return super().route(route)
        self.paths.append(path)
        if self.deny and path.endswith(self.deny):
            return route.fulfill(status=403, json=dict(error=dict(code="FORBIDDEN")))

        def reply(**data):
            return route.fulfill(json=data, headers={"Cache-Control": "no-store"})

        def rows(items):
            return reply(items=items, data_mode="SYNTHETIC", next_cursor="")

        if path.endswith("/contexts/read"):
            return reply(account_id=ACCOUNT, organization=self.directory[0], permissions=self.permissions,
                         scoped_permissions=self.scoped, invitation_validity_days=7, invitation_grants=[],
                         role_guide=dict(DRIVER=dict(assigned=[], own=["fleet.asset.read", "trip.trip.read"])))
        if path.endswith("/station-agreements/list"):
            return reply(agreements=[dict(id=uid(80), org_label="Convênio de teste", station_id=uid(81),
                                         state="ACTIVE", usable=True, revision=2, valid_from="2026-11-01T00:00:00Z",
                                         valid_until="2026-12-21T12:00:00Z", terms=[dict(
                                             fuel_product="DIESEL_S10", unit="LITRE", price_milli_brl=6010)])])
        if path.endswith("/fueling-authorizations/list"):
            return reply(authorizations=[])
        if path.endswith("/fueling-redemptions/list"):
            return reply(redemptions=[])
        if path.endswith("/fueling-authorizations/issue"):
            return reply(code="DEMO-1001", replayed=False)
        if path.endswith("/employees/list"):
            return rows(self.people)
        if path.endswith("/driver-profile/read"):
            person = path.split("/")[-3]
            return reply(employee_id=person, data_mode="SYNTHETIC", revision=1, recorded=True, control_enabled=True,
                         licence_categories=["B"], licence_expiry_day="2026-12-11" if person == DRIVER else "2026-11-16",
                         evaluated_day="2026-11-16", eligibility="ELIGIBLE")
        if path.endswith("/roles/list"):
            return rows([dict(id=uid(73), membership_id=uid(45), role="DRIVER", scope_type="SELF", scope_target=uid(45),
                              assigned_by=MEMBER, revision=1, reason="Apoio à frota", data_mode="SYNTHETIC",
                              valid_from=AT, valid_to="2026-11-20T09:00:00Z")])
        if path.endswith("/fleet/assets/list"):
            return rows(self.fleet)
        if path.endswith("/fleet/assets/coverage"):
            data = route.request.post_data_json
            assert len(data["asset_ids"]) == 1
            window = None if self.partial else dict(covered_by=0, gaps=[dict(start=data["starts_at"], end=data["ends_at"])])
            return reply(items=[dict(asset_id=data["asset_ids"][0], window=window)], partial=True)
        if path.endswith("/assignments/list"):
            key = path.split("/")[-3]
            return rows([dict(assignment_id=uid(81), asset_id=key, employee_id=DRIVER, kind="PRIMARY", state="ACTIVE",
                              valid_from=AT, valid_to="2026-11-16T19:00:00Z")] if key == VEHICLE else [])
        if path.endswith("/missions/list"):
            return rows([self.mission, self.other])
        if path.endswith("/checklists/runs/list"):
            return rows([self.latest, self.earlier])
        if path.endswith(f"/runs/{self.latest['run_id']}/read"):
            return reply(**self.latest)
        if path.endswith("/incidents/reports/list"):
            return rows([self.case])
        if path.endswith(f"/incidents/reports/{self.case['report_id']}/read"):
            return reply(**self.case)
        if path.endswith("/trips/list"):
            return rows([self.next, self.done])
        if path.endswith(f"/trips/{self.done['trip_id']}/read"):
            return reply(data_mode="SYNTHETIC", **self.view)
        return super().route(route)


def verify(capture=None):
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": 1440, "height": 940}, locale="pt-BR", timezone_id="America/Sao_Paulo")
        api, errors, q = Operations(), [], page.locator
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.route("**/*", api.route)
        page.clock.install(time="2026-11-16T16:00:00Z")
        page.goto(ORIGIN + "/empresas/")
        q("#account-key").fill("a" * 32)
        q("#account-key").press("Enter")
        q("#company-choices button").press("Enter")
        expect(q("#overview-load")).to_be_visible()

        def record(key, selector):
            expect(q(selector)).to_be_visible()
            if capture:
                capture(page, key, selector)

        def section(key):
            open_section(page, key)
            q("#" + key + "-load").click()

        section("people")
        expect(q("#people-renewals summary")).to_be_visible()
        q("#people-renewals summary").press("Enter")
        q("#people-renewals-choices input").first.check()
        q("#people-renewals-choices input").last.check()
        assert not any(path.endswith("/driver-profile/read") for path in api.paths)
        q("#people-renewals-check").click()
        expect(q("#people-renewals-list li")).to_have_count(2)
        record("people-renewals", "#people-renewals-check")
        q("#people-renewals-days").select_option("7")
        expect(q("#people-renewals-list li")).to_have_count(1)
        assert sum(path.endswith("/driver-profile/read") for path in api.paths) == 2
        check_layout(page, "#people-panel")

        api.deny = "/driver-profile/read"
        q("#people-renewals-check").click()
        expect(q("#people-renewals")).to_be_hidden()
        expect(q("#people-renewals-list")).to_be_empty()
        api.deny = ""

        section("roles")
        q("#roles-ending summary").click()
        expect(q("#roles-ending-list li")).to_have_count(1)
        expect(q("#roles-ending-status")).to_have_text("1 a vencer entre 1 concessão consultada.")
        record("roles-ending", "#roles-ending-days")
        q("#roles-ending-list button").click()
        q("#roles-list button").filter(has_text="Encerrar papel").click()
        expect(q("#roles-impact")).to_contain_text("Registros próprios")
        assert uid(45) not in q("#roles-detail").inner_text()
        q("#roles-identifier summary").click()
        expect(q("#roles-identifier p")).to_have_text(uid(45))
        q("#roles-identifier summary").click()
        record("roles-impact", "#roles-impact")
        check_layout(page, "#roles-panel")

        section("fleet")
        q("#fleet-volumes summary").click()
        expect(q("#fleet-volumes-status")).to_contain_text("2 cadastros compatíveis.")
        expect(q("#fleet-volumes-status")).to_contain_text("135")
        q("#fleet-volumes-fuel").select_option("ETHANOL")
        expect(q("#fleet-volumes-list li")).to_have_count(1)
        expect(q("#fleet-volumes-status")).to_have_text("55 L · 1 cadastro compatível.")
        record("fleet-volumes", "#fleet-volumes-fuel")
        q("#fleet-coverage summary").click()
        q("#fleet-coverage-choices input").first.check()
        q("#fleet-coverage-read").click()
        expect(q("#fleet-coverage-list")).to_contain_text("Sem vínculo")
        record("fleet-coverage", "#fleet-coverage-read")
        check_layout(page, "#fleet-panel")
        api.partial = True
        q("#fleet-coverage-read").click()
        expect(q("#fleet-coverage-list")).to_contain_text("Consulta incompleta")
        assert sum(p.endswith("/fleet/assets/coverage") for p in api.paths) == 2
        api.deny = "/fleet/assets/coverage"
        q("#fleet-coverage-read").click()
        expect(q("#fleet-coverage")).to_be_hidden()
        expect(q("#fleet-volumes-list")).to_be_empty()
        api.deny = ""

        section("missions")
        expect(q("#mission-board")).to_have_attribute("aria-busy", "false")
        expect(q("#mission-collisions summary")).to_be_visible()
        q("#mission-collisions summary").press("Enter")
        expect(q("#mission-collisions-list")).to_contain_text("Mesma pessoa")
        expect(q("#mission-collisions-status")).to_have_text("1 conflito de horário nas páginas consultadas.")
        record("mission-collisions", "#mission-collisions-resource")
        q("#mission-collisions-resource").select_option("asset")
        expect(q("#mission-collisions-list")).to_be_empty()
        q("#mission-departures summary").click()
        expect(q("#mission-departures-list")).to_contain_text("6 passageiros")
        expect(q("#mission-departures-status")).to_have_text("1 grupo para conferir.")
        record("mission-departures", "#mission-departures-minutes")
        q("#mission-departures-list button").first.click()
        q("#mission-again summary").click()
        q("#mission-again-start").fill("2026-11-20T10:00")
        record("mission-again", "#mission-again-prepare")
        q("#mission-again-prepare").click()
        expect(q("#mission-title")).to_have_value(api.mission["title"])
        expect(q("#mission-end")).to_have_value("2026-11-20T12:00")
        check_layout(page, "#mission-board")

        section("checks")
        q("#checks-repeat summary").click()
        expect(q("#checks-repeat-list")).to_contain_text("2 checklists")
        record("checks-repeat", "#checks-repeat-minimum")
        q("#checks-repeat-list button").first.click()
        expect(q("#checks-detail-title")).to_contain_text("Checklist")
        q("#checks-repeat-minimum").select_option("3")
        expect(q("#checks-repeat-list")).to_be_empty()
        q("#checks-waiting summary").click()
        q("#checks-waiting-hours").select_option("24")
        expect(q("#checks-waiting-list")).to_contain_text("27 h")
        record("checks-waiting", "#checks-waiting-hours")
        q("#checks-waiting-list button").click()
        expect(q("#checks-description")).to_contain_text("Lanterna")
        check_layout(page, "#checks-panel")

        section("triplist")
        q("#triplist-turnaround summary").click()
        expect(q("#triplist-turnaround-list")).to_contain_text("15 min")
        record("triplist-turnaround", "#triplist-turnaround-minutes")
        q("#triplist-turnaround-list button").first.click()
        q("#triplist-breaks summary").click()
        expect(q("#triplist-breaks-status")).to_contain_text("Fora de pausa: 3 h 50 min")
        record("triplist-breaks", "#triplist-breaks summary")
        check_layout(page, "#triplist-panel")
        assert not any(path.endswith(("/create", "/end", "/assign", "/decide", "/release")) for path in api.paths)

        api.deny = "/trips/list"
        q("#triplist-load").click()
        expect(q("#triplist-turnaround-list")).to_be_empty()
        expect(q("#triplist-breaks-list")).to_be_empty()
        api.permissions.extend(["agree.agreement.manage", "agree.authorization.issue"])
        q("#organization-form").evaluate("form => form.requestSubmit()")
        open_section(page, "agreements")
        q("#authorization-issue-section summary").click()
        q("#authorization-search").fill("Bruno")
        q("#authorization-search").press("Enter")
        q("#authorization-employee-input").select_option(uid(40))
        q("#authorization-quantity-input").fill("10")
        q("#authorization-total-input").fill("100")
        q("#authorization-until-input").fill("2026-11-20T12:00")
        q("#authorization-issue-form button").click()
        expect(q("#authorization-code-note")).to_contain_text("DEMO-1001")
        expect(q("#authorization-employee-input")).to_contain_text("F-01")
        q("#agreements-list button").first.click()
        q("#agreements-decision-reason").fill("Operação de teste")
        expect(q("#agreements-decision-label")).to_contain_text("Suspender")
        api.paths.clear()
        api.permissions, api.scoped = [], ["idn.employee.read", "trip.mission.manage"]
        q("#organization-form").evaluate("form => form.requestSubmit()")
        expect(q("#scope-note")).to_contain_text("uma parte")
        expect(q("#authorization-search")).to_have_value("")
        expect(q("#agreements-decision-reason")).to_have_value("")
        for field in ("authorization-employee-input", "authorization-agreement-input", "authorization-product-input",
                      "authorization-code-note", "agreements-list", "agreements-decision-label"):
            expect(q("#" + field)).to_be_empty()
        for key in ["people-renewals", "roles-ending", "fleet-volumes", "fleet-coverage", "mission-collisions", "mission-departures",
                    "checks-repeat", "checks-waiting", "triplist-turnaround", "triplist-breaks"]:
            expect(q("#" + key + "-list")).to_be_empty()
        expect(q("#roles-impact")).to_be_empty()
        expect(q("#roles-identifier p")).to_be_empty()
        expect(q("#mission-again-start")).to_have_value("")
        assert not offered(page, "fleet")
        assert not offered(page, "triplist")
        section("people")
        expect(q("#people-list li")).to_have_count(2)
        expect(q("#people-renewals")).to_be_hidden()
        assert not any(path.endswith("/driver-profile/read") for path in api.paths)
        section("missions")
        q("#mission-list button").first.click()
        expect(q("#mission-detail")).to_be_visible()
        expect(q("#mission-again")).to_be_hidden()
        assert not page.evaluate("localStorage.length + sessionStorage.length")
        assert not errors, errors
        browser.close()


if __name__ == "__main__":
    verify()
    print("PASS: manager dispatch, scoped reads, revocation and responsive layouts")
