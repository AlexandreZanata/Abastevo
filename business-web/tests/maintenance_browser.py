"""Synthetic browser fixture for serialized workshop components and opt-ins."""
import os
import threading
from functools import partial
from http.server import ThreadingHTTPServer

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, MEMBER, VEHICLE, Dist, Synthetic, session, uid
from tripreviews import BASE, DATA, viewport_checks

ORDER = uid(180)
ITEM = uid(181)


class Workshop(Synthetic):
    def __init__(self):
        super().__init__(["maint.workorder.manage", "maint.plan.manage", "fleet.asset.read", "check.incident.manage"])
        self.components = False
        self.insurance = False
        self.events = []
        self.kinds = []
        self.policies = []

    def answer(self, path, body, csrf):
        if path == BASE + "fleet/assets/list":
            vehicle = dict(**DATA, id=VEHICLE, name="Veículo sintético", state="ACTIVE", kind="VEHICLE", revision=1,
                           usage_basis="DISTANCE", category=dict(id=uid(80), label="Leve"), plate="", fleet_number="F",
                           serial_number="", unit_id=uid(81), expected_consumption=[], tanks=[])
            return 200, dict(items=[vehicle], next_cursor="")
        if not path.startswith(BASE + "maintenance/"):
            return super().answer(path, body, csrf)
        action = body.get("action")
        if path.endswith("plans/list"):
            if body.get("insurance"):
                assert body.get("include_claims")
            return 200, dict(**DATA, plans=[], compliance=[], insurance_enabled=self.insurance, document_kinds=self.kinds,
                             policies=self.policies if self.insurance else [])
        if path.endswith("plans/save"):
            if action == "CONFIGURE_DOCUMENT_KIND":
                assert body["lead_days"] == 20 and body["blocking"] and body["item_kind"] == "Inspeção"
                self.kinds.append(dict(item_kind="Inspeção", lead_days=20, enabled=True, blocking=True, revision=1))
                return 200, dict(**DATA, replayed=False, result=self.kinds[0])
            if action == "INSURANCE_SAVE":
                assert body["asset_ids"] == [VEHICLE] and body["policy_number"] == "Ap-04"
                policy = {k: body[k] for k in ("asset_ids", "policy_number", "insurer_name", "valid_from", "expiry_day")}
                incident = dict(incident_report_id=uid(183), asset_id=VEHICLE, day="2027-01-30", claim_state="NONE")
                self.policies.append(dict(**policy, policy_id=uid(182), state="DUE", incidents=[incident]))
                return 200, dict(**DATA, replayed=False, result=dict(policy_id=uid(182)))
            if action == "INSURANCE_CLAIM":
                assert body["policy_id"] == uid(182) and body["incident_report_id"] == uid(183)
                assert body["insurance_claim"]["opened_on"] == "2027-02-01"
                self.policies[0]["incidents"][0].update(claim_state=body["claim_state"], insurance_claim=body["insurance_claim"])
                return 200, dict(**DATA, replayed=False, result=dict(policy_id=uid(182), claim_state=body["claim_state"]))
            assert action in ("ENABLE_INSURANCE", "DISABLE_INSURANCE")
            self.insurance = action == "ENABLE_INSURANCE"
            return 200, dict(**DATA, replayed=False, result=dict(insurance_enabled=self.insurance))
        if path.endswith("work-orders/list"):
            if "component_serial" in body:
                serial = body["component_serial"]
                assert serial == "BAT-SYN"
                events = self.events if self.components else []
                history = dict(enabled=self.components, serial_number=serial, cost_cents=sum(e["cost_cents"] for e in events),
                               revision=len(events), position="", asset_id="", state="", events=events)
                if events:
                    history.update(asset_id=VEHICLE, component_id=ITEM, component_kind="BATTERY", position=events[-1]["position"],
                                   state="INSTALLED", usage_status="INSUFFICIENT_DATA")
                return 200, dict(**DATA, component=history, work_orders=[])
            order = dict(id=ORDER, number=22, asset_id=VEHICLE, description="Troca de bateria", state="IN_EXECUTION",
                         revision=3, kind="CORRECTIVE", requester_membership_id=MEMBER, tolerance_percent=0,
                         arithmetic_mismatch=False, parts_cents=0, service_cents=0, discount_cents=0, hold_open=True)
            return 200, dict(**DATA, work_orders=[order])
        assert path.endswith("work-orders/save")
        if action in ("ENABLE_COMPONENTS", "DISABLE_COMPONENTS"):
            self.components = action == "ENABLE_COMPONENTS"
            result = dict(components_enabled=self.components)
        else:
            assert self.components and action == "COMPONENT_EVENT" and body["serial_number"] == "BAT-SYN"
            assert body["component_kind"] == "BATTERY" and body["asset_id"] == VEHICLE and body["work_order_id"] == ORDER
            assert body["component_event"] == {"kind": "INSTALL", "cost_cents": 1999}
            self.events.append(dict(**body["component_event"], position=body["position"].upper(), at=AT, work_order_id=ORDER, asset_id=VEHICLE))
            result = dict(component_id=ITEM, work_order_id=ORDER, revision=1)
        return 200, dict(**DATA, replayed=False, result=result)


def exercise(browser, origin):
    errors = []
    api = Workshop()
    context, page = session(browser, origin, api, errors, section="maintenance")

    def field(key):
        return page.locator("#maintenance-" + key)

    field("orders").click()
    field("components").locator("summary").press("Enter")
    field("component-serial").fill("bat-syn")
    field("component-serial").press("Enter")
    field("enable-components").click()
    field("component-kind").select_option("BATTERY")
    field("component-order").select_option(ORDER)
    field("component-position").fill("Caixa A")
    field("component-cost").fill("19,99")
    field("save-component").click()
    expect(field("components")).to_contain_text("Leituras insuficientes")
    expect(field("components")).to_contain_text("CAIXA A")
    expect(field("component-movement").locator('option[value="RETREAD"]')).to_have_count(0)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 950})
        for first, second in (("component-serial", "search-component"), ("save-component", "disable-components")):
            a, b = field(first).bounding_box(), field(second).bounding_box()
            assert a and b and (a["x"] + a["width"] + 8 <= b["x"] or a["y"] + a["height"] + 8 <= b["y"]), (width, first, second)
    field("disable-components").click()
    field("enable-components").click()
    expect(field("components")).to_contain_text("CAIXA A")
    field("list").locator("button").click()
    expect(field("detail")).to_contain_text("BAT-SYN")
    expect(field("detail")).to_contain_text("19,99")
    viewport_checks(page, "maintenance", None)
    field("plans").click()
    field("documents").locator("summary").first.click()
    field("load-documents").click()
    field("kind-label").fill("Inspeção")
    field("kind-days").fill("20")
    field("kind-block").select_option("yes")
    field("save-kind").click()
    expect(field("documents")).to_contain_text("20 dias · Bloqueia vencidos")
    field("insurance").locator("summary").first.click()
    field("check-insurance").click()
    expect(field("insurance")).to_contain_text("Controle desativado")
    field("switch-insurance").click()
    expect(field("insurance")).to_contain_text("Controle ativo")
    if field("insurance-load").is_visible():
        field("insurance-load").click()
    field("insurance-name").fill("Seguradora sintética")
    field("policy-number").fill("Ap-04")
    field("policy-from").fill("2027-01-01")
    field("policy-to").fill("2027-02-28")
    field("policy-assets").select_option(VEHICLE)
    field("policy-save").click()
    key = uid(182) + "-" + uid(183)
    field("insurance").get_by_text("Informar sinistro", exact=False).click()
    field("claim-number-" + key).fill("Sin-07")
    field("claim-date-" + key).fill("2027-02-01")
    field("claim-save-" + key).click()
    field("insurance").get_by_text("Sinistro aberto", exact=False).click()
    field("claim-date-" + key).fill("2027-02-02")
    viewport_checks(page, "maintenance", None)
    field("claim-save-" + key).click()
    expect(field("insurance")).to_contain_text("Sinistro encerrado")
    field("switch-insurance").click()
    expect(field("insurance")).to_contain_text("Controle desativado")
    assert not api.insurance and len(api.events) == 1 and not errors, errors
    context.close()


def main():
    with ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST))) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            with sync_playwright() as play:
                browser = play.chromium.launch(executable_path=os.environ.get("CHROME_BIN"))
                exercise(browser, f"http://127.0.0.1:{server.server_port}")
                browser.close()
        finally:
            server.shutdown()
    print("PASS: component movement, order line, mobile and desktop, document warning, policy and claim lifecycle, opt-in and opt-out")


if __name__ == "__main__":
    main()
