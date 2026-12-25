#!/usr/bin/env python3
"""Private company exports, report schedules and audit filters using a local synthetic origin."""
import argparse
import base64
import hashlib
import json
import re
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import ACCOUNT, AT, DIST, ORG, Dist, session, uid
from tripreviews import BASE, DATA, MEMBER, SECOND, Reviews, viewport_checks
from panels import offered, open_section

REPORT = uid(707)
GRANT = "synthetic-report-grant_43"
EXPIRES = "2099-01-08T09:30:00Z"
KIND = "fin.accounting_cash.csv"
PARAMS = dict(basis="CASH", layout_version=1, period_start="2026-11-01", period_end="2026-11-30")
CSV = b"category,company_centavos\r\nPARKING,2750\r\n"
FINANCE = uid(710)
SCHEDULE = uid(711)
SUMMARY = "rpt.period_summary.pdf"


def encode(value):
    return json.dumps(value, separators=(",", ":"), sort_keys=True)


class Reports(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["rpt.export.run", "exp.expense.read", "fleet.asset.read", "audit.event.read",
                            "kpi.dashboard.read"]
        self.schedules = []
        self.saved = []
        self.downloads = 0
        self.swap = False
        self.audit = None
        self.authors = [{}]  # An API of before the names.
        binding = encode(["orgexport.parameters.v1", ORG, KIND, encode(PARAMS)]).encode()
        self.job = dict(**DATA, export_id=REPORT, kind=KIND, state="QUEUED", parameters=PARAMS,
                        parameters_digest=hashlib.sha256(binding).hexdigest(), as_of=AT, requested_at=AT,
                        attempts=0, max_attempts=3, failure_code=None, expired_at=None, failed_at=None,
                        ready_at=None, expires_at=None, row_count=None, byte_count=None, sha256=None, media_type=None)
        self.file = dict(export_id=REPORT, row_count=1, byte_count=len(CSV), sha256=hashlib.sha256(CSV).hexdigest(),
                         media_type="text/csv")

    def schedule(self, path, body, csrf):
        self.calls.append(path)
        assert csrf
        if path.endswith("/list"):
            assert body == {}
            people = [dict(membership_id=MEMBER, name="Ana Souza", report_kinds=[SUMMARY]),
                      dict(membership_id=FINANCE, name="Bruno Lima", report_kinds=[SUMMARY])]
            return 200, dict(enabled=True, schedules=self.schedules, candidates=people, data_mode="SYNTHETIC")
        self.saved.append(body)
        if body["action"] == "CREATE":
            self.schedules = [dict(id=SCHEDULE, owner_membership_id=MEMBER, report_kind=body["report_kind"],
                                   cadence=body["cadence"], recipient_membership_ids=body["recipient_membership_ids"],
                                   state="ACTIVE", pause_reason="", revision=1,
                                   next_due_at="2099-01-05T09:00:00Z", last_run_at="")]
        else:
            current = self.schedules[0]
            assert body["schedule_id"] == SCHEDULE and body["revision"] == current["revision"]
            state = {"PAUSE": "PAUSED", "RESUME": "ACTIVE", "END": "ENDED"}[body["action"]]
            current.update(state=state, revision=current["revision"] + 1,
                           pause_reason="OWNER_PAUSED" if state == "PAUSED" else "",
                           next_due_at="2099-01-05T09:00:00Z" if state == "ACTIVE" else "")
        return 200, dict(schedule=self.schedules[0], replayed=False, operation_id=body["operation_id"],
                         data_mode="SYNTHETIC")

    def answer(self, path, body, csrf):
        if path.startswith(BASE + "reports/schedules/"):
            return self.schedule(path, body, csrf)
        root = BASE + "reports/exports/"
        if path.startswith(root):
            self.calls.append(path)
            assert csrf
            tail = path[len(root):]
            if tail == "request":
                assert body["parameters"] == PARAMS and body["kind"] == KIND and body["schema_version"] == 1
                assert body["operation_id"] not in self.operations
                self.operations.add(body["operation_id"])
                return 202, dict(export=self.job, replayed=False)
            if tail == "list":
                assert body == dict(limit=10, state="READY")
                return 200, dict(items=[self.job], next_cursor="")
            if tail == f"{REPORT}/read":
                self.job.update(**self.file, state="READY", attempts=1, ready_at=AT, expires_at=EXPIRES)
                return 200, self.job
            if tail == f"{REPORT}/access":
                return 200, dict(export_id=uid(709) if self.swap else REPORT, capability=GRANT, expires_at=EXPIRES)
            if tail == f"{REPORT}/content":
                assert body == dict(capability=GRANT)
                self.downloads += 1
                return 200, dict(**self.file, content_base64=base64.b64encode(CSV).decode())
            raise AssertionError(tail)
        if path == BASE + "audit/events/list":
            self.audit = body
            event = dict(id=uid(708), action="export.content.accessed", category="SENSITIVE_ACCESS", actor_id=ACCOUNT,
                         target_type="export", target_id=REPORT, occurred_at=AT)
            return 200, dict(**DATA, events=[dict(event, id=uid(708 + 20 * i), **who) for i, who in enumerate(self.authors)])
        return super().answer(path, body, csrf)


def schedule_flow(page, api, screenshots):
    panel = page.locator("#schedules-panel")
    expect(panel).to_be_visible()
    expect(page.locator("#schedules-create")).to_be_hidden()
    page.locator("#schedules-load").click()
    expect(page.locator("#schedules-status")).to_have_text("Nenhum agendamento.")
    page.locator("#schedules-kind").select_option(SUMMARY)
    page.locator("#schedules-cadence").select_option("MONTHLY")
    panel.get_by_label("Você").check()
    panel.get_by_label("Bruno Lima").check()
    page.locator("#schedules-save").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#schedules-list")).to_contain_text("Destinatários: Você, Bruno Lima")
    expect(page.locator("#schedules-list")).to_contain_text("Mensal (dia 1, 6h) · Ativo")
    assert api.saved[0]["recipient_membership_ids"] == [MEMBER, FINANCE]
    viewport_checks(page, "schedules", screenshots)
    page.set_viewport_size({"width": 1440, "height": 1000})
    page.locator(f"#schedules-pause-{SCHEDULE}").click()
    expect(page.locator("#schedules-list")).to_contain_text("Pausado por uma pessoa autorizada.")
    page.locator(f"#schedules-resume-{SCHEDULE}").click()
    expect(page.locator("#schedules-list")).to_contain_text("· Ativo")
    page.locator(f"#schedules-end-{SCHEDULE}").click()
    expect(page.locator("#schedules-list")).to_contain_text("Encerrado")
    expect(page.locator("#schedules-list button")).to_have_count(0)
    assert [body["action"] for body in api.saved] == ["CREATE", "PAUSE", "RESUME", "END"]


def exercise(browser, origin, screenshots):
    errors = []
    api = Reports()
    context, page = session(browser, origin, api, errors, section="exports")
    exports, audit = page.locator("#exports-panel"), page.locator("#audit-panel")
    assert "org.full_export.zip" not in page.locator("#exports-kind option").evaluate_all("opts => opts.map(o => o.value)")
    expect(exports).to_be_visible()
    expect(audit).to_be_hidden()
    assert not any("/reports/exports/" in path or "/reports/schedules/" in path for path in api.calls)
    schedule_flow(page, api, screenshots)
    kinds = page.locator("#exports-kind")
    assert "rpt.trip_logbook.pdf" not in kinds.locator("option").evaluate_all("opts => opts.map(o => o.value)")
    kinds.select_option("fleet.asset_list.csv")
    expect(page.locator("#exports-state option:checked")).to_have_text("Todos, exceto arquivados")
    page.locator("#exports-state").select_option("ARCHIVED")
    expect(page.locator("#exports-state option:checked")).to_have_text("Arquivado")
    kinds.select_option(KIND)
    page.locator("#exports-period_start").fill(PARAMS["period_start"])
    page.locator("#exports-period_end").fill(PARAMS["period_end"])
    page.locator("#exports-request").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#exports-detail")).to_contain_text("Na fila")
    expect(page.locator("#exports-download")).to_be_hidden()
    page.locator("#exports-refresh").click()
    expect(page.locator("#exports-download")).to_be_visible()
    page.locator("#exports-filter").select_option("READY")
    page.locator("#exports-load").click()
    page.locator("#exports-list button").click()
    expect(page.locator("#exports-detail")).to_contain_text("Disponível")
    viewport_checks(page, "exports", screenshots)
    with page.expect_download() as download:
        page.locator("#exports-download").click()
    assert download.value.suggested_filename.endswith("caixa.csv")
    assert Path(download.value.path()).read_bytes() == CSV
    assert GRANT not in page.content() and not exports.locator("a").count()
    assert len(api.operations) == 1 and api.downloads == 1
    open_section(page, "audit")
    page.locator("#audit-category").select_option("SENSITIVE_ACCESS")
    page.locator("#audit-target_id").fill(REPORT)
    page.locator("#audit-recorded_from").fill("2026-11-01T00:00")
    page.locator("#audit-recorded_before").fill("2026-12-01T00:00")
    page.locator("#audit-limit").select_option("50")
    page.locator("#audit-load").click()
    expect(page.locator("#audit-list")).to_contain_text("Acesso sensível · Arquivo de exportação entregue")
    assert api.audit["category"] == "SENSITIVE_ACCESS" and api.audit["target_id"] == REPORT and api.audit["limit"] == 50
    assert api.audit["recorded_from"] < AT < api.audit["recorded_before"]
    page.locator("#audit-list summary").click()
    expect(page.locator("#audit-list")).to_contain_text(REPORT)
    expect(page.locator("#audit-list")).to_contain_text("ID de quem executou")
    expect(page.locator("#audit-list dt", has_text=re.compile("^Quem executou$"))).to_have_count(0)
    viewport_checks(page, "audit", screenshots)
    api.swap = True
    open_section(page, "exports")
    page.locator("#exports-download").click()
    expect(page.locator("#exports-status")).to_contain_text("Não foi possível")
    assert api.downloads == 1
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(exports).to_be_hidden()
    expect(audit).to_be_hidden()
    assert REPORT not in page.content() and not page.locator("#audit-target_id").input_value()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors
    context.close()


def auditor(browser, origin, screenshots):
    """B-BR-EMP-866: whoever reads only the trail finds it at once and nothing else is asked of the server."""
    errors = []
    api = Reports()
    api.permissions = ["audit.event.read"]
    context, page = session(browser, origin, api, errors, section="")
    expect(page.locator("#page-title")).to_have_text("Registro de alterações")
    links = page.locator("#workspace-nav a[data-view][href^='#']:not([hidden])")
    keys = links.evaluate_all("links => links.map(link => link.hash.slice(1))")
    assert sorted(keys) == ["audit", "notices"], keys
    expect(page.locator("#company-settings-link")).to_be_hidden()
    shortcuts = page.locator("#overview-shortcuts li:not([hidden]) button")
    expect(shortcuts).to_have_text(["Pesquisar auditoria"])
    if screenshots:
        page.screenshot(path=screenshots / "auditor-first-screen.png")
    shortcuts.click()
    expect(page.locator("#page-description")).to_contain_text("o que foi feito, quem fez e quando")
    # B-BR-EMP-868/869: the name is read without opening the entry, as text.
    api.authors = [dict(actor_kind="PERSON", actor_name="Maria <b>da Frota</b>"), dict(actor_kind="PERSON"),
                   dict(actor_kind="AUTOMATIC"), dict(actor_kind="PLATFORM")]
    page.locator("#audit-load").click()
    lines = page.locator("#audit-list summary")
    expect(lines).to_have_count(4)
    for i, who in enumerate(["Maria <b>da Frota</b>", "Nome indisponível", "Sistema, sem ação de uma pessoa", "Equipe do Abastevo"]):
        expect(lines.nth(i)).to_contain_text("Acesso sensível · Arquivo de exportação entregue · " + who)
        lines.nth(i).click()
    entries = page.locator("#audit-list li")
    expect(entries.nth(0)).to_contain_text("ID de quem executou")
    # The founder of a company has no registered name at first: the reason must hold for that person too.
    expect(entries.nth(1)).to_contain_text("Nome indisponível. Esta conta está sem nome no cadastro, não é desta empresa ou foi excluída.")
    for i in (2, 3):
        expect(entries.nth(i)).to_contain_text("ID da conta relacionada")
        expect(entries.nth(i)).not_to_contain_text("ID de quem executou")
    assert not any(offered(page, key) for key in ("exports", "intel", "employees", "ownership"))
    asked = {path for path in api.calls if path.startswith(BASE)}
    assert all("/notifications/self/" in path for path in asked), asked
    viewport_checks(page, "audit", None)
    context.close()
    # The same role over one unit reads no trail, and the first screen explains it.
    api.permissions = []
    context, page = session(browser, origin, api, errors, section="")
    expect(page.locator("#scope-note")).to_contain_text("não abre registros neste painel")
    assert not offered(page, "audit")
    assert not errors
    context.close()


def administrator(browser, origin):
    """B-BR-EMP-867: the complete export is offered with both permissions."""
    errors = []
    api = Reports()
    api.permissions = ["rpt.export.run", "audit.event.read", "org.settings.manage"]
    context, page = session(browser, origin, api, errors, section="exports")
    kinds = page.locator("#exports-kind")
    assert kinds.locator("option").evaluate_all("opts => opts.map(o => o.value)") == ["", "org.full_export.zip"]
    kinds.select_option("org.full_export.zip")
    expect(page.locator("#exports-panel")).to_contain_text("Os proprietários da empresa recebem um aviso a cada pedido.")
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
            browser = p.chromium.launch(headless=True, args=["--lang=pt-BR"])
            origin = f"http://127.0.0.1:{server.server_address[1]}"
            exercise(browser, origin, args.screenshots)
            auditor(browser, origin, args.screenshots)
            administrator(browser, origin)
            browser.close()
    finally:
        server.shutdown()
    print("Export and audit browser check: PASS")


if __name__ == "__main__":
    main()
