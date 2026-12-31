"""Additional company walkthroughs. Chromium sees only in-memory training records."""
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from dispatchreview import Operations
from expensecategories import Categories
from expensereviews import DESCRIPTION, ORIGINAL, ExpenseSession
from expensesplits import Splits
from fuelamendments import Amendments
from fuelplace import NORTH, Places
from heldcosts import Costs
from meters import MeterApi
from missionboard import ACCOUNT, AT, IMPLEMENT, ORG, SECOND, SPARE, UNIT, VEHICLE, asset, uid
from opentrips import Trips, RELIEF
from panels import open_section
from roles import Access, PERSON, TEAM
from templates_browser import Templates
from triplist import Company as Inbox
from tripreviews import BASE, TRIP, Reviews, event
from workspace import ORIGIN


class Workshop(Operations):
    def __init__(self):
        super().__init__()
        self.permissions += [
            "auth.delegation.manage", "check.template.manage", "fleet.asset.manage", "fleet.asset.assign", "fleet.reservation.manage",
            "idn.employee.manage", "idn.invitation.manage", "idn.membership.manage", "org.settings.read",
            "org.structure.manage", "maint.plan.manage", "maint.workorder.manage", "maint.workorder.review",
            "fleet.supplier.manage",
        ]
        self.inspecting = False
        self.templates = Templates()
        self.access = Access()
        self.access.info["items"] = [dict(key="SETTING:billing:primary", source_revision=2)]
        self.team = dict(id=TEAM, name="Entregas urbanas", state="ACTIVE", revision=1, unit_id=UNIT, data_mode="SYNTHETIC")
        self.plans = [
            dict(id=uid(300 + i), asset_id=VEHICLE if i != 2 else SPARE, name=name,
                 state="ACTIVE", revision=1, blocking=i == 1, occurrence_id=uid(400 + i),
                 occurrence_state=["UPCOMING", "DUE", "OVERDUE"][i], due_day=day)
            for i, (name, day) in enumerate([
                ("Troca de óleo", "2026-11-25"), ("Inspeção dos freios", "2026-11-17"),
                ("Revisão periódica", "2026-11-13")])
        ]
        self.plans[0].update(projected_due_day="2026-11-20", due_odometer_m=60000000)
        order = dict(id=uid(501), number=31, asset_id=VEHICLE, kind="PREVENTIVE", state="QUOTED",
                     description="Inspeção dos freios", requester_membership_id=uid(510), selector_membership_id=uid(511),
                     revision=2, tolerance_percent=5, hold_open=False, arithmetic_mismatch=False, parts_cents=0,
                     service_cents=0, discount_cents=0, selected_quote_cents=27500, quote_valid_until="2026-11-25")
        self.orders = [order, dict(order, id=uid(502), number=32, asset_id=SPARE, state="IN_EXECUTION",
                                  description="Troca de óleo e filtro", hold_open=True, approved_cents=27500)]
        self.draft = dict(self.fleet[0], id=uid(85), name="Veículo de inspeção", fleet_number="FR-085", state="DRAFT")

    def route(self, route):
        request = route.request
        assert request.url.startswith(ORIGIN + "/")
        path = urlparse(request.url).path
        if not path.startswith("/v1/"):
            return super().route(route)
        body = request.post_data_json or {}

        def reply(data):
            return route.fulfill(json=data, headers={"Cache-Control": "no-store"})

        def rows(*items):
            return reply(dict(items=items, next_cursor="", evaluated_at=AT, data_mode="SYNTHETIC"))

        if path.endswith("/contexts/read"):
            return reply(dict(account_id=ACCOUNT, organization=self.directory[0], permissions=self.permissions,
                              invitation_validity_days=7, invitation_grants=[dict(role="DRIVER", scope="SELF")],
                              role_guide=dict(DRIVER=dict(assigned=[], own=["fleet.asset.read", "trip.trip.read"]))))
        if path.startswith(BASE):
            tail = path[len(BASE):]
            if tail == "teams/list":
                return rows(self.team)
            if tail == f"teams/{TEAM}/read":
                return reply(self.team)
            if tail == f"teams/{TEAM}/members/list":
                return rows()
            if tail == "delegations/list":
                data = dict(items=[], next_cursor="", at=AT, data_mode="SYNTHETIC")
                if body.get("options"):
                    source = dict(assignment_id=uid(780), role="FLEET_MANAGER", scope_type="ORG",
                                  scope_target=ORG, scope_name="", roles=["FLEET_MANAGER", "SUPERVISOR"])
                    data["options"] = dict(maximum_days=30, sources=[source], more_substitutes=False,
                                           substitutes=[dict(membership_id=uid(783), name="Carla Sintética")],
                                           units=[dict(id=UNIT, name="Garagem central")])
                return reply(data)
            if tail.startswith(("roles/", "memberships/", f"employees/{PERSON}/")):
                return answer(route, self.access)
            if tail.startswith("checklists/templates/") or tail.endswith("/applicable"):
                return answer(route, self.templates)
            if tail == "fleet/assets/list":
                fleet = [*self.fleet, self.draft, dict(asset(IMPLEMENT, "IMPLEMENT"), name="Reboque leve")]
                return rows(*(item for item in fleet if body.get("state", item["state"]) == item["state"]
                              and body.get("kind", item["kind"]) == item["kind"]))
            if tail.startswith("fleet/assets/") and tail.endswith("/read") and tail.count("/") == 3:
                return reply(next(a for a in [*self.fleet, self.draft] if a["id"] == tail.split("/")[2]))
            if tail == "checklists/runs/list":
                self.inspecting = True
            if tail.endswith("/availability/read"):
                if self.inspecting and tail.split("/")[2] == VEHICLE:
                    return reply(dict(asset_id=VEHICLE, availability="BLOCKED", missing_sources=[], evaluated_at=AT,
                                      causes=[dict(kind="CHECKLIST_RUN", record_id=self.latest["run_id"],
                                                   availability="BLOCKED", valid_from=self.latest["completed_at"])]))
                return reply(dict(asset_id=tail.split("/")[2], availability="AVAILABLE",
                                  causes=[], missing_sources=[], evaluated_at=AT))
            if tail == f"fleet/assets/{VEHICLE}/reservations/list":
                return rows(dict(reservation_id=uid(70), asset_id=VEHICLE, purpose="Transporte da equipe",
                                 starts_at="2026-11-17T10:00:00Z", ends_at="2026-11-17T12:00:00Z",
                                 no_show_tolerance_minutes=30, state="CONFIRMED", requested_at=AT))
            if tail.endswith(("/blocks/list", "/reservations/list", "/lifecycle/list", "/attachments/list", "/meters/list",
                              "/cost-centre-allocations/list", "/unit-allocations/list", "/transfers/list", "/tenures/list")):
                return rows()
            if tail in ("settings/places/list", "units/list"):
                metadata = dict(state="ACTIVE", revision=1, time_zone="America/Sao_Paulo", data_mode="SYNTHETIC")
                return rows(dict(id=UNIT, name="Garagem central", code="GC", **metadata),
                            dict(id=uid(88), name="Filial norte", code="FN", **metadata))
            if tail.startswith("employees/") and tail.endswith("/read"):
                return reply(next(e for e in self.people if e["id"] == tail.split("/")[1]))
            if tail in ("employees/matches", "invitations/list", "suppliers/list", "fleet/suppliers/list"):
                return rows()
            if tail == "fleet/suppliers/names/list":
                return rows(dict(supplier_id=uid(690), name="Oficina exemplo", kinds=["WORKSHOP"], archived=False))
            if tail == "maintenance/plans/list":
                return reply(dict(plans=self.plans, data_mode="SYNTHETIC"))
            if tail.startswith("maintenance/work-orders/") and tail.endswith("/list"):
                return reply(dict(work_orders=self.orders[:1] if "/review/" in tail else self.orders,
                                  data_mode="SYNTHETIC"))
        return super().route(route)


def answer(route, fixture):
    req = route.request
    assert req.url.startswith(ORIGIN + "/v1/") and req.method == "POST"
    status, data = fixture.answer(urlparse(req.url).path, req.post_data_json or {}, req.headers.get("x-csrf", ""))
    return route.fulfill(json=data, status=status, headers={"Cache-Control": "no-store"})


def training_page(browser, api, errors, now="2026-11-16T16:00:00Z"):
    page = browser.new_page(viewport={"width": 1360, "height": 830}, locale="pt-BR",
                            timezone_id="America/Sao_Paulo", reduced_motion="reduce")
    static = Operations()
    page.on("pageerror", lambda err: errors.append(str(err)))

    def intercept(route):
        request = route.request
        assert request.url.startswith(ORIGIN + "/") and "/content/" not in request.url
        if isinstance(api, Workshop):
            return api.route(route)
        if request.url.startswith(ORIGIN + "/empresas/"):
            return static.route(route)
        if request.url.endswith("/contexts/read"):
            return route.fulfill(headers={"Cache-Control": "no-store"},
                                 json=dict(account_id=ACCOUNT, organization=static.directory[0], permissions=api.permissions,
                                           invitation_validity_days=7, invitation_grants=[]))
        if request.url.startswith(ORIGIN + BASE):
            return answer(route, api)
        return static.route(route)

    page.route("**/*", intercept)
    page.clock.set_fixed_time(now)
    page.goto(ORIGIN + "/empresas/")
    page.locator("#account-key").fill("a" * 32)
    page.locator("#account-key").press("Enter")
    page.locator("#company-choices button").press("Enter")
    expect(page.locator("#selected-company")).to_have_text("Transportes do Vale")
    expect(page.locator("#workspace")).to_have_attribute("aria-busy", "false")
    return page


def maintenance(page, capture):
    open_section(page, "maintenance")
    q = page.locator
    q("#maintenance-load").click()
    q("#maintenance-asset").select_option(VEHICLE)
    q("#maintenance-new-plan summary").click()
    page.get_by_role("button", name="Troca de óleo", exact=True).click()
    for key, value in dict(baseline="2026-10-14", date="2026-11-16", months="6", leadDays="10",
                           distance="10000", leadKm="500", baseKm="50000", km="54850").items():
        q("#maintenance-" + key).fill(value)
    capture(page, "service-oil", page.get_by_role("button", name="Troca de óleo", exact=True))
    q("#maintenance-new-plan summary").click()
    q("#maintenance-plans").click()
    q("#maintenance-calendar summary").click()
    expect(q("#maintenance-tally")).to_contain_text("3 planos")
    capture(page, "service-calendar", "#maintenance-priority")
    q("#maintenance-calendar summary").click()
    q("#maintenance-new-order summary").click()
    q("#maintenance-kind").select_option("PREVENTIVE")
    q("#maintenance-description").fill("Revisar suspensão e substituir os filtros")
    q("#maintenance-tolerance").fill("5")
    capture(page, "service-open", "#maintenance-create")
    q("#maintenance-new-order summary").click()
    q("#maintenance-review").click()
    page.get_by_role("button", name="OS nº 31").first.click()
    expect(q("#maintenance-action")).to_have_value("APPROVE")
    capture(page, "service-review", "#maintenance-action")
    q("#maintenance-orders").click()
    page.get_by_role("button", name="OS nº 32").first.click()
    q("#maintenance-line-1-kind").select_option("PART")
    q("#maintenance-line-1-quantity").fill("1")
    q("#maintenance-line-1-price").fill("175,00")
    capture(page, "service-parts", "#maintenance-add-line")


class ReturnedVehicle(Workshop):
    def __init__(self):
        super().__init__()
        self.permissions.append("doc.document.view_content")
        self.latest.update(context="RETURN", issues=[1, 2], comparison=[
            dict(position=1, label="Lanterna", condition="PREVIOUS"),
            dict(position=2, label="Freios", condition="NEW"),
            dict(position=3, label="Pneus", condition="CLEARED")],
            photos=[dict(position=1, document_id=uid(817), stored=False),
                    dict(position=2, document_id=uid(818), stored=True)])


def return_check(page, capture):
    open_section(page, "checks")
    q = page.locator
    q("#checks-load").click()
    q("#checks-runs button").first.click()
    expect(q("#checks-fields")).to_contain_text("Nova avaria")
    capture(page, "checklist-return", q("#checks-fields dd").filter(has_text="Nova avaria"))
    capture(page, "checklist-photo", "#checks-fields button")


def checks(page, capture):
    open_section(page, "checks")
    q = page.locator
    q("#checks-load").click()
    q("#checks-runs button").first.click()
    expect(q("#checks-release-form")).to_be_visible()
    capture(page, "issue-release", "#release-reason")
    q("#checks-reports button").first.click()
    q("#decide-action").select_option("TREAT")
    q("#decide-note").fill("Encaminhado à oficina para troca da lanterna.")
    capture(page, "issue-action", "#decide-action")
    open_section(page, "templates")
    q("#templates-new").click()
    q("#templates-context").select_option("DEPARTURE")
    q("#templates-name").fill("Inspeção de saída")
    q("#templates-target").select_option("ORGANIZATION")
    for i, (label, level) in enumerate([("Luzes", "OPTIONAL"), ("Freios", "CRITICAL"), ("Pneus", "REQUIRED")], 1):
        if i > 1:
            q("#templates-add").click()
        q(f"#templates-item-{i}").fill(label)
        q(f"#templates-level-{i}").select_option(level)
    q("#templates-mode").select_option("BLOCK")
    q("#templates-hours").fill("12")
    capture(page, "checklist-items", "#templates-add")
    page.once("dialog", lambda d: d.accept())
    q("#templates-save").click()
    expect(q("#templates-heading")).to_contain_text("Inspeção de saída")
    capture(page, "checklist-update", "#templates-publish")
    q("#templates-fleet-load").click()
    q("#templates-asset").select_option(VEHICLE)
    capture(page, "checklist-preview", "#templates-apply")

def employees(page, capture):
    q = page.locator
    open_section(page, "employees")
    q("#employees-refresh").click()
    expect(q("#employee-list button").first).to_be_visible()
    q("#employee-create summary").click()
    q("#employee-name").fill("Ana Sintética")
    q("#employee-registration").fill("F-03")
    q("#employee-job").fill("Motorista")
    capture(page, "employee-match", "#employee-review")
    q("#employee-create summary").click()
    q("#employee-list button").first.click()
    q("#invitation-role").select_option("DRIVER:SELF")
    capture(page, "employee-grant", "#invitation-role")
    open_section(page, "people")
    q("#people-load").click()
    q("#people-list button").first.click()
    capture(page, "person-edit", "#people-save")
    capture(page, "person-licence", "#people-licence-load")
    capture(page, "person-match", "#people-other")
    open_section(page, "roles")
    q("#roles-load").click()
    q("#roles-list button").first.click()
    q("#roles-assign").click()
    q("#roles-role").select_option("SUPERVISOR")
    q("#roles-scope").select_option("TEAM")
    q("#roles-target").select_option(TEAM)
    q("#roles-reason").fill("Acompanhamento da rota")
    capture(page, "role-grant", "#roles-scope")
    q("#roles-cancel").click()
    q("#roles-devices").click()
    expect(q("#roles-device-list")).to_contain_text("Celular do caminhão")
    capture(page, "role-devices", "#roles-devices")
    q("#roles-preview").click()
    expect(q("#roles-flag-0")).to_be_visible()
    capture(page, "role-departure", "#roles-flag-0")


def registers(page, capture):
    q = page.locator
    open_section(page, "delegations")
    q("#delegations-new").click()
    q("#delegations-member").select_option(uid(783))
    q("#delegations-role").select_option("SUPERVISOR")
    q("#delegations-place").select_option(UNIT)
    q("#delegations-start").fill("2026-11-17")
    q("#delegations-end").fill("2026-11-24")
    q("#delegations-reason").fill("Cobertura de férias")
    capture(page, "delegate-cover", "#delegations-member")
    open_section(page, "structure")
    q("#structure-new summary").click()
    q("#structure-new-name").fill("Garagem sul")
    q("#structure-new-code").fill("GS")
    q("#structure-new-zone").fill("America/Sao_Paulo")
    capture(page, "structure-create", "#structure-create-save")
    q("#structure-kind").select_option("teams")
    q("#structure-list button").first.click()
    q("#structure-find").click()
    q("#structure-person").select_option(SECOND)
    capture(page, "structure-add", "#structure-join-save")
    open_section(page, "suppliers")
    q("#suppliers-new").click()
    q("#suppliers-kind-station").check()
    q("#suppliers-name").fill("Posto de demonstração")
    capture(page, "supplier-create", "#suppliers-kind-station")
    capture(page, "supplier-link", "#suppliers-station-find")
    open_section(page, "imports")
    q("#imports-kind").select_option("EMPLOYEES")
    q("#imports-text").fill("Nome;Matrícula;Cargo;Unidade\nAna Sintética;F-03;Motorista;GC\nJoão Sintético;F-04;Motorista;FN")
    capture(page, "import-preview", "#imports-read")
    q("#imports-read").click()
    expect(q("#imports-save")).to_contain_text("2 linhas")
    capture(page, "import-confirm", "#imports-save")


def vehicles(page, capture):
    q = page.locator
    open_section(page, "fleet")
    q("#fleet-load").click()
    q("#fleet-list button").filter(has_text="Veículo de inspeção").click()
    q("#fleet-meter").fill("14500")
    capture(page, "vehicle-onboard", "#fleet-meter")
    q("#fleet-list button").filter(has_text="Veículo de apoio").click()
    q("#fleet-kind").select_option("ADDITIONAL")
    q("#fleet-driver").select_option(SECOND)
    capture(page, "vehicle-driver", "#fleet-driver")
    open_section(page, "vehicles")
    q("#vehicles-load").click()
    q("#vehicles-list button").first.click()
    q("#vehicles-book summary").click()
    q("#vehicles-from").fill("2026-11-18T08:00")
    q("#vehicles-to").fill("2026-11-18T11:00")
    q("#vehicles-purpose").fill("Vistoria da filial norte")
    capture(page, "vehicle-book", "#vehicles-book-save")
    q("#vehicles-book summary").click()
    q("#vehicles-hold summary").click()
    q("#vehicles-hold-kind").select_option("SAFETY")
    q("#vehicles-hold-note").fill("Inspeção dos cintos")
    q("#vehicles-hold-from").fill("2026-11-18T14:00")
    q("#vehicles-hold-to").fill("2026-11-18T17:00")
    capture(page, "vehicle-hold", "#vehicles-hold-save")
    q("#vehicles-hold summary").click()
    q("#vehicles-join summary").click()
    q("#vehicles-pairs").click()
    q("#vehicles-pair").select_option(IMPLEMENT)
    capture(page, "vehicle-hitch", "#vehicles-join-save")
    q("#vehicles-join summary").click()
    q("#vehicles-belonging-load").click()
    q("#vehicles-move summary").click()
    q("#vehicles-move-unit").select_option(uid(88))
    q("#vehicles-move-reason").fill("Redistribuição da equipe")
    capture(page, "vehicle-move", "#vehicles-move-unit")
    q("#vehicles-move summary").click()
    q("#vehicles-acquisition summary").click()
    capture(page, "vehicle-lifecycle", "#vehicles-acquired-at")


def missions(page, capture):
    q = page.locator
    open_section(page, "missions")
    q("#missions-load").click()
    q("#mission-capacity summary").first.click()
    q("#capacity-from").fill("2026-11-17T08:30")
    q("#capacity-to").fill("2026-11-17T10:00")
    q("#capacity-assets input").first.check()
    q("#capacity-assets input").nth(1).check()
    q("#capacity-form button[type=submit]").click()
    expect(q("#capacity-result > li")).to_have_count(2)
    capture(page, "mission-compare", "#capacity-form button[type=submit]")
    q("#mission-capacity summary").first.click()
    q("#mission-list button").first.click()
    q("#assign-employee").select_option(SECOND)
    capture(page, "mission-assign", "#mission-assign-submit")

def review_travel(page, capture):
    q = page.locator
    open_section(page, "running")
    q("#running-load").click()
    q("#running-list button").nth(1).click()
    q("#running-find").click()
    q("#running-person").select_option(RELIEF)
    q("#running-why").fill("Troca de turno")
    capture(page, "handover-person", "#running-person")
    q("#running-list button").first.click()
    q("#running-reason").fill("Viagem finalizada na garagem")
    q("#running-missing").fill("Medidor em revisão")
    capture(page, "handover-end", "#running-missing")
    open_section(page, "heldtrips")
    q("#heldtrips-load").click()
    q("#heldtrips-list button").first.click()
    q("#heldtrips-action").select_option("REFUSE")
    q("#heldtrips-reason").fill("A viagem já estava registrada")
    capture(page, "trip-held", "#heldtrips-action")


def review_costs(page, capture):
    q = page.locator
    open_section(page, "heldcosts")
    q("#heldcosts-load").click()
    q("#heldcosts-list button").first.click()
    q("#heldcosts-action").select_option("ACCEPT")
    capture(page, "cost-held", "#heldcosts-action")


def review_expense(page, capture):
    q = page.locator
    open_section(page, "expenses")
    q("#expenses-all").click()
    q("#expenses-list button").first.click()
    q("#splits-load").click()
    q("#splits-dimension").select_option("COST_CENTRE")
    for name in (uid(500), uid(501)):
        q("#splits-place").select_option(name)
        q("#splits-add").click()
    q("#splits-level").click()
    capture(page, "cost-split", "#splits-level")


def review_history(page, capture):
    q = page.locator
    open_section(page, "trips")
    q("#trips-load").click()
    q("#trips-list button").first.click()
    q("#trips-action").select_option("RETURN")
    q("#trips-reason").fill("Confira o motivo da parada")
    # Frame the decision controls below the separate lookup identifier.
    page.set_viewport_size({"width": 1360, "height": 660})
    capture(page, "trip-decision", "#trips-action")
    page.set_viewport_size({"width": 1360, "height": 830})
    open_section(page, "fuels")
    q("#fuels-load").click()
    q("#fuels-list button").first.click()
    capture(page, "fuel-decision", "#fuels-begin")


def review_meter(page, capture):
    q = page.locator
    open_section(page, "fleet")
    q("#fleet-load").click()
    q("#fleet-list button").first.click()
    q("#meters-load").click()
    q("#meters-filter").select_option("QUEUE")
    q("#meters-list button").first.click()
    q("#meters-action").select_option("SUPERSEDE")
    q("#meters-value").fill("53100,005")
    q("#meters-reason").fill("Leitura conferida no veículo")
    capture(page, "meter-review", "#meters-action")


def run(capture):
    import guide_fleet
    guide_fleet.run(capture)
    errors = []
    with sync_playwright() as p:
        browser = p.chromium.launch()
        try:
            for fixture, scenes in (
                (Workshop, [employees, registers, vehicles, missions, maintenance, checks]),
                (ReturnedVehicle, [return_check]),
                (Trips, [review_travel]), (Costs, [review_costs]), (Splits, [review_expense]),
                (Reviews, [review_history]), (MeterApi, [review_meter]),
                *remaining_scenes(),
            ):
                page = training_page(browser, fixture(), errors)
                try:
                    for scene in scenes:
                        scene(page, capture)
                finally:
                    page.context.close()
        finally:
            browser.close()
    assert not errors, errors


class Personnel(Workshop):
    """Show where actions start, without issuing invitations or opening identifying details."""

    def __init__(self):
        super().__init__()
        self.permissions.append("org.settings.manage")
        self.people = [
            dict(self.people[0], display_name="Motorista de treinamento", registration_number=""),
            dict(self.people[1], display_name="Motorista de apoio", registration_number="", access_state="INVITED"),
            dict(self.people[0], id=uid(820), display_name="Motorista de retorno", registration_number="", state="TERMINATED"),
        ]

    def route(self, route):
        request = route.request
        path = urlparse(request.url).path
        if path.startswith(BASE):
            tail = path[len(BASE):]
            body = request.post_data_json or {}

            def send(**data):
                return route.fulfill(headers={"Cache-Control": "no-store"}, json=dict(data_mode="SYNTHETIC", **data))

            if tail == "employees/list":
                return send(items=[p for p in self.people if p["state"] == body.get("state", "ACTIVE")], next_cursor="")
            if tail == "invitations/list" and body.get("employee_id") == self.people[1]["id"]:
                return send(items=[dict(id=uid(821), employee_id=self.people[1]["id"], membership_id=uid(822),
                                        issuer_membership_id=uid(823), state="ACCEPTED", revision=2,
                                        grants=[dict(role="DRIVER", scope="SELF")], expires_at="2026-11-20T10:00:00Z",
                                        validity_days=7, failed_attempts=0)], next_cursor="")
            if tail == "tracking/policy/read":
                return send(revision=0, policy="OFF", in_force=dict(policy="OFF"), notice_version=None,
                            notice_in_force_at=None, effective_at=None)
            assert not tail.startswith("invitations/") or tail == "invitations/list"
        return super().route(route)


def personnel(page, capture):
    q = page.locator
    open_section(page, "employees")
    q("#employees-refresh").click()
    q("#employee-list button").first.click()
    q("#invitation-role").select_option("DRIVER:SELF")
    expect(q("#invitation-delivery")).to_be_hidden()
    expect(q("#invitation-issue")).to_be_enabled()
    capture(page, "invite-issue", "#invitation-issue")
    q("#employee-list button").last.click()
    accepted = page.get_by_role("button", name="Consultar aceite", exact=True)
    expect(accepted).to_be_visible()
    expect(q("#invitation-delivery")).to_be_hidden()
    capture(page, "invite-accepted", accepted)
    open_section(page, "people")
    q("#people-filter").select_option("TERMINATED")
    q("#people-list button").first.click()
    q("#people-rehire-reason").fill("Retorno para a equipe de distribuição")
    capture(page, "person-rehire", "#people-rehire-save")
    open_section(page, "structure")
    q("#structure-kind").select_option("teams")
    q("#structure-list button").first.click()
    expect(q("#structure-move")).to_have_text("Arquivar cadastro")
    capture(page, "structure-archive", "#structure-move")
    open_section(page, "gps")
    q("#gps-load").click()
    q("#gps-policy").select_option("OPTIONAL")
    q("#gps-notice").fill("aviso-viagens-v1")
    q("#gps-notice-from").fill("2026-11-03T08:00")
    capture(page, "gps-notice", "#gps-save")


def approvals(page, capture):
    q = page.locator
    open_section(page, "approvals")
    q("#approvals-load").click()
    expect(q("#approvals-status")).to_have_text("4 registros aguardam decisão.")
    q("#approvals-pending").check()
    capture(page, "approvals-priority", page.get_by_role("button", name="Abrir seção · Despesas avulsas"))
    open_section(page, "triplist")
    q("#triplist-operation").select_option("COMPLETED")
    q("#triplist-load").click()
    q("#triplist-list button").first.click()
    expect(q("#triplist-timeline > li")).to_have_count(5)
    expect(q("#triplist-costs button")).to_have_count(2)
    capture(page, "trip-costs", "#triplist-costs button")


class ApprovedTrip(Reviews):
    def __init__(self):
        super().__init__()
        self.trip["review_state"] = "APPROVED"
        self.trip_history.append(event(2, "APPROVE", "APPROVED", revision=1, actor_membership_id=uid(896)))

    def answer(self, path, body, csrf):
        status, data = super().answer(path, body, csrf)
        if path == BASE + f"trips/{TRIP}/review/read":
            data.update(effective_revision=1, effective_usage=dict(revision=1, status="MEASURED", kind="ODOMETER",
                                                                  distance="184000", reason=None))
        return status, data


def amend_trip(page, capture):
    q = page.locator
    open_section(page, "trips")
    q("details:has(#trips-search) > summary").click()
    q("#trips-code").fill(TRIP)
    q("#trips-code").press("Enter")
    q("#trips-kind").select_option("ODOMETER")
    q("#trips-start").fill("184320")
    q("#trips-end").fill("184514")
    q("#trips-amend-reason").fill("Leitura final conferida no veículo")
    capture(page, "trip-amend", "#trips-amend button")


def fuel_supplier(page, capture):
    q = page.locator
    open_section(page, "fuels")
    q("#fuels-load").click()
    q("#fuels-list button").first.click()
    q("#fuels-place-choose").click()
    q("#fuels-place-supplier").select_option(NORTH)
    capture(page, "fuel-supplier", "#fuels-place-form button")


def fuel_correction(page, capture):
    q = page.locator
    open_section(page, "fuels")
    q("#fuels-all").click()
    q("#fuels-list button").first.click()
    q("#fuels-amend-quantity").fill("108")
    q("#fuels-amend-paid").fill("700,92")
    q("#fuels-amend-fill").select_option("FULL")
    q("#fuels-amend-why").fill("O comprovante mostra 108 litros")
    capture(page, "fuel-amend", "#fuels-amend-propose button")
    # Discard the unsent correction before illustrating a separate void.
    q("#fuels-reload").click()
    expect(q("#fuels-amend-why")).to_have_value("")
    q("#fuels-void-reason").fill("Lançamento registrado no veículo errado")
    q("#fuels-void-tank").select_option("no")
    capture(page, "fuel-void", "#fuels-void button")


def returned_expense():
    return ExpenseSession(True, [
        event(1, "SUBMIT", "SUBMITTED", revision=1, **ORIGINAL),
        event(2, "OPEN", "IN_REVIEW", revision=1, **ORIGINAL),
        event(3, "RETURN", "RETURNED", DESCRIPTION, revision=1, **ORIGINAL),
    ])


def resubmit(page, capture):
    q = page.locator
    open_section(page, "expenses")
    q("#expenses-mine").click()
    q("#expenses-list button").first.click()
    expect(q("#expenses-request")).to_contain_text(DESCRIPTION)
    q("#expenses-category").select_option("TOLL")
    q("#expenses-payer").select_option("COMPANY")
    q("#expenses-paid").fill("42,00")
    q("#expenses-share").fill("21,50")
    capture(page, "expense-return", "#expenses-correction button")


def classify(page, capture):
    q = page.locator
    open_section(page, "categories")
    q("#categories-load").click()
    q("#categories-fixed").select_option("PARKING")
    q("#categories-name").fill("Zona azul")
    q("#categories-save").click()
    expect(q("#categories-active li")).to_have_count(1)
    open_section(page, "expenses")
    q("#expenses-all").click()
    q("#expenses-list button").first.click()
    q("#category-load").click()
    q("#category-pick").select_option(label="Zona azul")
    capture(page, "expense-category", "#category-save")


def remaining_scenes():
    return (
        (Personnel, [personnel]), (Inbox, [approvals]), (ApprovedTrip, [amend_trip]),
        (Places, [fuel_supplier]), (Amendments, [fuel_correction]),
        (returned_expense, [resubmit]), (Categories, [classify]),
    )
