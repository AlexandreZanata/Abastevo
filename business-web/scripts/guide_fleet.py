"""Hands-on fleet desk checks and guide scenes with isolated business fixtures."""
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from guide_operations import Workshop, training_page, open_section
from meters import MeterApi
from missionboard import DRIVER, MISSION, SECOND, SPARE, VEHICLE, uid
from workspace import check_layout


class FleetDesk(Workshop):
    def __init__(self):
        super().__init__()
        self.plans[0]["occurrence_revision"] = 2
        self.order = dict(self.orders[0], id=uid(503), number=33, state="REQUESTED", revision=1,
                          description="Revisão da suspensão")
        for key in ["selector_membership_id", "selected_quote_cents", "quote_valid_until"]:
            del self.order[key]
        self.events = [dict(kind="INSTALL", asset_id=SPARE, work_order_id=uid(502), position="D1",
                            at="2026-09-08T13:00:00Z", cost_cents=95000)]
        self.rule = dict(asset_id=VEHICLE, mission_revision=3, load_kind="PASSENGERS", enabled=True,
                         courses=["VAN"], category="D", revision=1)

    def route(self, route):
        path = urlparse(route.request.url).path
        body = route.request.post_data_json or {}

        def reply(**data):
            return route.fulfill(json={"data_mode": "SYNTHETIC", **data}, headers={"Cache-Control": "no-store"})

        if path.endswith("/driver-profile/read"):
            return reply(employee_id=path.split("/")[-3], control_enabled=True, recorded=True,
                         licence_categories=["D"], licence_expiry_day="2027-11-15", evaluated_day="2026-11-16",
                         eligibility="ELIGIBLE", revision=1)
        if path.endswith("/maintenance/plans/save"):
            if body["action"] == "COMPLIANCE_UPSERT":
                assert body["item_kind"] == "TRAINING:VAN"
                return reply(replayed=False, result=dict(compliance_item_id=uid(321)))
            assert body["action"] == "QUALIFICATION_POLICY" and body["asset_id"] == VEHICLE
            self.rule.update(body["qualification"])
            self.rule["revision"] += 1
            return reply(replayed=False, result=dict(asset_id=VEHICLE, qualification=self.rule))
        if path.endswith(f"/missions/{MISSION}/assignees/list") and body.get("check_qualifications"):
            return reply(items=[dict(employee_id=p["id"], display_name=p["display_name"],
                                     registration_number=p["registration_number"],
                                     readiness="TRAINING_EXPIRES" if p["id"] == DRIVER else "QUALIFIED")
                                for p in self.people], next_cursor="", requirement=self.rule)
        if "/meters/" in path:
            meter = MeterApi().meter
            if path.endswith("/list"):
                return reply(items=[meter], next_cursor="")
            return reply(**{**meter, "service_window": dict(revision=5,start_day="2026-10-15",end_day="2026-11-14",
                                                           from_m="50000000",to_m="53000000")})
        if path.endswith("/fleet/suppliers/names/list"):
            return reply(items=[dict(supplier_id=uid(690+i), name=name, kinds=["WORKSHOP"], archived=False)
                                for i,name in enumerate(["Oficina Norte","Mecânica da Serra","Centro Automotivo Sul"])], next_cursor="")
        if path.endswith("/work-orders/list"):
            if "tyre_serial" in body:
                event = self.events[-1]
                return reply(work_orders=[], tyre=dict(enabled=True, serial_number="PN-144", component_id=uid(901),
                             state="INSTALLED", position=event["position"], asset_id=event["asset_id"], revision=len(self.events),
                             events=self.events, cost_cents=sum(e["cost_cents"] for e in self.events), distance_m=17800000))
            if body.get("cursor"):
                assert body["cursor"] == "older"
                return reply(work_orders=[dict(self.order, id=uid(777), number=1, description="Revisão inicial")])
            return reply(work_orders=[self.order, *self.orders], next_cursor="older")
        if path.endswith("/work-orders/save"):
            if body["action"] == "QUOTE":
                assert len(body["comparison"]["offers"]) == 3 and body["supplier_id"] == uid(692)
                self.order.update(state="QUOTED", revision=2, selected_quote_cents=body["selected_quote_cents"],
                                  supplier_id=body["supplier_id"], selector_membership_id=uid(512),
                                  comparison=dict(body["comparison"], revision=2, selected=uid(692)))
                return reply(replayed=False, result=dict(state="QUOTED", work_order_id=self.order["id"], revision=2))
            assert body["tyre"]["kind"] == "TRANSFER" and body["revision"] == 1
            self.events.append(dict(body["tyre"], asset_id=VEHICLE, work_order_id=uid(503), position=body["position"],
                                    at="2026-11-16T16:00:00Z"))
            return reply(replayed=False, result=dict(component_id=uid(901), work_order_id=uid(503), revision=2))
        return super().route(route)


def desk(page, capture):
    page.on("dialog", lambda dialog: dialog.accept())
    q = page.locator
    open_section(page,"people")
    q("#people-load").click()
    q("#people-list button").first.click()
    q("#people-licence-load").click()
    q("#people-course").fill("VAN")
    q("#people-course-until").fill("2027-06-21")
    capture(page,"course","#people-course-save")
    q("#people-course-save").click()
    expect(q("#people-panel")).to_contain_text("Capacitação VAN registrada")
    open_section(page,"missions")
    q("#missions-load").click()
    q("#mission-list button").first.click()
    q("#mission-qualifications summary").click()
    q("#mission-assess").click()
    expect(q("#mission-qualifications")).to_contain_text("vence durante a missão")
    capture(page,"requirements","#mission-save-requirements")
    q("#mission-save-requirements").click()
    expect(q("#mission-status")).to_contain_text("Requisitos salvos")
    pick=page.get_by_role("button",name="Selecionar para a escala")
    capture(page,"substitute",pick)
    pick.click()
    expect(q("#assign-employee")).to_have_value(SECOND)
    open_section(page,"maintenance")
    q("#maintenance-load").click()
    q("#maintenance-plans").click()
    q("#maintenance-list button").first.click()
    expect(q("#maintenance-detail")).to_contain_text("100 km/dia")
    expect(q("#maintenance-detail")).to_contain_text("Prazo por data em 25/11/2026")
    expect(q("#maintenance-detail")).to_contain_text("20/11/2026 · última previsão salva")
    expect(q("#maintenance-estimate")).to_contain_text("Previsão atual por distância em 23/01/2027")
    expect(q("#maintenance-estimate")).to_contain_text("O prazo por data chega antes.")
    expect(q("#maintenance-forecast")).to_have_count(1)
    expect(q("#maintenance-window-km")).to_have_value("50000")
    capture(page,"service-estimate","#maintenance-window-km")
    check_layout(page,"#maintenance-panel")
    page.set_viewport_size({"width":1360,"height":830})
    for step in ("COMPLETE_OCCURRENCE", "SKIP_OCCURRENCE"):
        q("#maintenance-step").select_option(step)
        expect(q("#maintenance-evaluation")).to_have_value("")
        expect(q("#maintenance-odometer")).to_have_value("")
        q("#maintenance-step").select_option("RECOMPUTE")
        expect(q("#maintenance-window-km")).to_have_value("50000")
        expect(q("#maintenance-odometer")).to_have_value("53000")
    q("#maintenance-orders").click()
    q("#maintenance-older").click()
    expect(q("#maintenance-list")).to_contain_text("Revisão inicial")
    capture(page,"service-history","#maintenance-filter")
    q("#maintenance-list button").first.click()
    q("#maintenance-action").select_option("QUOTE")
    q("#maintenance-bid-count").select_option("3")
    for i in range(1,4):
        prefix="#maintenance-bid-"+str(i)+"-"
        q(prefix+"supplier").select_option(uid(689+i))
        for name,value in {"parts":"Amortecedor" if i>1 else "", "parts-cost":"380" if i>1 else "",
                           "service":"Troca e alinhamento", "labor":str(70+20*i), "days":str(6-i),
                           "warranty":str(90*i),"end":"2026-11-25"}.items():
            q(prefix+name).fill(value)
    expect(q("#maintenance-detail")).to_contain_text("Sem peças")
    q("#maintenance-selected-bid").select_option("3")
    q("#maintenance-bid-reason").fill("Menor prazo e garantia de 270 dias")
    capture(page,"service-offers","#maintenance-bid-2-supplier")
    check_layout(page,"#maintenance-panel")
    page.set_viewport_size({"width":1360,"height":830})
    q("#maintenance-apply").click()
    expect(q("#maintenance-panel")).to_contain_text("Ordem atualizada")
    q("#maintenance-list button").first.click()
    expect(q("#maintenance-detail")).to_contain_text("Menor prazo")
    capture(page,"service-choice","#maintenance-detail h3")
    q("#maintenance-tyres summary").click()
    q("#maintenance-serial").fill("PN-144")
    q("#maintenance-search-tyre").click()
    q("#maintenance-movement").select_option("TRANSFER")
    q("#maintenance-tyre-order").select_option(uid(503))
    q("#maintenance-position").fill("D2")
    q("#maintenance-tyre-cost").fill("50,00")
    capture(page,"tyre-transfer","#maintenance-save-tyre")
    q("#maintenance-save-tyre").click()
    expect(q("#maintenance-tyres")).to_contain_text("Transferir")
    expect(q("#maintenance-tyres h3")).to_contain_text("D2")
    capture(page,"tyre-history","#maintenance-tyres .ops-result")
    check_layout(page,"#maintenance-panel")


def run(capture):
    with sync_playwright() as pw:
        browser=pw.chromium.launch()
        errors=[]
        try:
            page=training_page(browser,FleetDesk(),errors)
            desk(page,capture)
            assert not errors,errors
        finally:
            browser.close()
