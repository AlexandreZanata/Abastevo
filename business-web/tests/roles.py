#!/usr/bin/env python3
"""Synthetic, same-origin access management and scoped membership changes."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, MEMBER, Dist, session, uid
from tripreviews import BASE, DATA, SECOND, Reviews, viewport_checks

MID, PERSON, ROLE, TEAM = (uid(i) for i in range(101, 105))


class Access(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["auth.role.assign", "idn.membership.manage", "idn.employee.read", "org.structure.manage"]
        self.roles = [dict(**DATA, id=ROLE, membership_id=MID, role="DRIVER", scope_type="SELF", scope_target=MID,
                           assigned_by=MEMBER, reason="Admissão da equipe", revision=1, valid_from=AT)]
        self.member = dict(**DATA, membership_id=MID, employee_id=PERSON, state="ACTIVE", access_model="EXISTING_ACCOUNT",
                           revision=2, suspension_origin="", end_reason="")
        self.phone = dict(**DATA, id=uid(120), membership_id=MID, label="Celular do caminhão", state="ENROLLED", revision=1,
                          revocation_class="", enrolled_at=AT, last_sync_at=None, revoked_at=None)
        self.info = dict(scope_version="ORG_F1", employee_state="ACTIVE", employee_revision=5, handover_digest="a" * 64,
                         handover_state="REVIEW_REQUIRED", pending_sources=["MANAGED_ACCESS", "DEVICE_ENROLMENTS",
                                                                          "OPERATIONAL_WORK", "LATE_INTAKE"],
                         items=[dict(key="SETTING:billing:primary", source_revision=2), dict(key="TRIP:" + uid(108), source_revision=1)])

    def answer(self, path, body, csrf):
        if not path.startswith(BASE):
            return super().answer(path, body, csrf)
        tail = path[len(BASE):]
        # The menu count of B-BR-EMP-855 is no role or membership command.
        if tail.endswith("/notifications/self/count"):
            return 200, dict(**DATA, unread=0, more=False)
        self.calls.append(path)
        if tail == "roles/list":
            assert body["page"]["limit"] == 20
            return 200, dict(items=self.roles, next_cursor="")
        if tail == f"memberships/{MID}/read":
            return 200, dict(**self.member, observed_at=AT)
        if tail == f"employees/{PERSON}/read":
            return 200, dict(id=PERSON, state="ACTIVE", access_state=self.member["state"], display_name="Pessoa de teste",
                             registration_number="FR-023", home_unit_id="", profile_revision=1, work_email="", work_phone="", job_title="")
        if tail == "teams/list":
            return 200, dict(items=[dict(id=TEAM, name="Entregas urbanas", state="ACTIVE")], next_cursor="")
        if tail == f"memberships/{MID}/offboarding/read":
            return 200, dict(**self.member, **self.info)
        if tail == f"memberships/{MID}/devices/list":
            return 200, dict(**DATA, devices=[self.phone], next_cursor="")
        if tail == f"memberships/{MID}/devices/{uid(120)}/revoke":
            assert body["operation_id"] not in self.operations and body["reason"] and body["revision"] == 1
            self.operations.add(body["operation_id"])
            self.phone = {**self.phone, "state": "REVOKED", "revision": 2, "revocation_class": body["revocation_class"], "revoked_at": AT}
            return 200, dict(**DATA, device=self.phone, operation_id=body["operation_id"], reason=body["reason"], replayed=False)
        if tail == "roles/assign" or tail.startswith("memberships/"):
            assert body["operation_id"] not in self.operations and body["reason"]
            self.operations.add(body["operation_id"])
            if tail == "roles/assign":
                assert body["membership_id"] == MID and body["target_id"] == TEAM and body["role"] == "SUPERVISOR"
                self.roles.append(dict(**DATA, id=uid(110), membership_id=MID, role="SUPERVISOR", scope_type="TEAM", scope_target=TEAM,
                                       assigned_by=MEMBER, reason=body["reason"], revision=1, valid_from=AT))
                return 201, dict(**self.roles[-1], replayed=False)
            assert body["revision"] == self.member["revision"]
            self.member["revision"] += 1
            extra = {}
            if tail.endswith("/suspend"):
                self.member.update(state="SUSPENDED", suspension_origin="MANAGER")
            elif tail.endswith("/reactivate"):
                self.member.update(state="ACTIVE", suspension_origin="")
            else:
                assert tail.endswith("/offboarding/complete") and not body["terminate_employee"]
                assert body["flags"] == [item["key"] for item in self.info["items"]]
                self.member.update(state="ENDED", end_reason="OFFBOARDED")
                extra = {**self.info, "handover_state": "PENDING_MANAGER"}
            return 200, dict(**self.member, **extra, operation_id=body["operation_id"], reason=body["reason"], replayed=False,
                             occurred_at=AT, notice_state="PENDING_NOTIFICATION_CORE")
        return super().answer(path, body, csrf)


def exercise(browser, origin, screenshots):
    api, errors = Access(), []
    context, page = session(browser, origin, api, errors, section="roles")
    expect(page.locator("#roles-panel")).to_be_visible()
    assert not any("/roles/" in path or "/memberships/" in path for path in api.calls)
    page.locator("#roles-load").press("Enter")
    page.locator("#roles-list button").press("Enter")
    expect(page.locator("#roles-heading")).to_be_focused()
    expect(page.locator("#roles-heading")).to_contain_text("Pessoa de teste")
    page.locator("#roles-assign").click()
    page.locator("#roles-role").select_option("SUPERVISOR")
    page.locator("#roles-scope").select_option("TEAM")
    page.locator("#roles-target").select_option(TEAM)
    page.locator("#roles-apply").click()
    expect(page.locator("#roles-reason")).to_be_focused()
    page.locator("#roles-reason").fill("Acompanhamento da rota")
    with page.expect_event("dialog") as prompt:
        page.locator("#roles-apply").click()
    for text in ["Transportes Exemplo", "Pessoa de teste", "Supervisor", "Entregas urbanas", "Acompanhamento da rota"]:
        assert text in prompt.value.message
    expect(page.locator("#roles-list")).to_contain_text("Supervisor")
    for action, state in [("suspend", "Acesso suspenso"), ("reactivate", "Acesso ativo")]:
        page.locator("#roles-" + action).click()
        page.locator("#roles-reason").fill("Mudança da escala")
        page.locator("#roles-apply").click()
        expect(page.locator("#roles-info")).to_contain_text(state)
    page.locator("#roles-devices").click()
    page.locator("#roles-device-list button").press("Enter")
    page.locator("#roles-cause").select_option("LOST_OR_COMPROMISED")
    expect(page.locator("#roles-cause-effect")).to_contain_text("será perdido")
    page.locator("#roles-reason").fill("Aparelho perdido na rota")
    with page.expect_event("dialog") as prompt:
        page.locator("#roles-apply").click()
    for text in ["Pessoa de teste", "Celular do caminhão", "Perdido, roubado", "será perdido", "Aparelho perdido na rota"]:
        assert text in prompt.value.message
    expect(page.locator("#roles-device-list")).to_contain_text("Desligado desta empresa")
    expect(page.locator("#roles-device-list button")).to_have_count(0)
    page.locator("#roles-preview").click()
    page.locator("#roles-reason").fill("Encerramento das atividades")
    page.locator("#roles-flag-0").check()
    page.locator("#roles-apply").click()
    expect(page.locator("#roles-flag-1")).to_be_focused()
    assert len(api.operations) == 4
    viewport_checks(page, "roles", screenshots)
    page.locator("#roles-flag-1").check()
    page.locator("#roles-apply").click()
    expect(page.locator("#roles-info")).to_contain_text("Vínculo encerrado")
    expect(page.locator("#roles-assign")).to_be_hidden()
    assert len(api.operations) == 5
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#roles-panel")).to_be_hidden()
    assert "Pessoa de teste" not in page.content() and "Encerramento das atividades" not in page.content()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors
    context.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--dist", type=Path, default=DIST)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(args.dist)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            exercise(browser, f"http://127.0.0.1:{server.server_address[1]}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("Roles and membership browser check: PASS")


if __name__ == "__main__":
    main()
