"""Synthetic financial walkthroughs for the company guide, entirely on loopback."""
import os

from playwright.sync_api import expect, sync_playwright

from advances import DRIVER, Ledger, TOLL
from approvallevels import Levels
from budgetoverruns import Budget, Finance
from consumption import Consumed
from expensecategories import Categories
from fuelinghistory import History
from guide_operations import training_page
from missionboard import asset
from panels import open_section
from payables import Bills, STATION
from tripreviews import AT, BASE, DATA, uid


def settings():
    # Current value and allowed range from the finding settings contract.
    fields = dict(duplicate_window_minutes=(30, 5, 1440), max_speed_kmh=(150, 80, 200),
                  tank_tolerance_percent=(5, 0, 20), outlier_threshold_percent=(20, 10, 50),
                  doc_quantity_tolerance_percent=(1, 0, 5), doc_date_tolerance_days=(1, 0, 7),
                  price_threshold_percent=(5, 1, 30), price_min_diff_cents=(1000, 0, 50000),
                  late_entry_days=(7, 0, 90))
    return dict(revision=0, reference_source="COMMUNITY", enabled_types=[f"FT-{i:03}" for i in range(1, 7)],
                limits={key: dict(min=low, max=high) for key, (_, low, high) in fields.items()},
                **{key: value[0] for key, value in fields.items()})


class Accounts:
    """Use the existing form fixtures and a partially reimbursed travel cost."""
    def __init__(self):
        self.permissions = [
            "org.settings.manage", "org.settings.read", "find.finding.resolve", "import.batch.run",
            "fin.payment.record", "idn.employee.read", "exp.expense.read", "budg.budget.manage",
            "fin.period.close", "fin.period.reopen", "stock.tank.manage", "stock.movement.record",
            "kpi.dashboard.read", "fleet.asset.read",
        ]
        history = History()
        history.batches[uid(553)] = dict(source="PASTED", sha="4" * 64, doubts=set(), undone=None, lines=[
            dict(line=2, vehicle="ABC1D23", day="2025-11-03", time="07:30", product="DIESEL_S10",
                 quantity_milli="150500", paid_centavos="90300", fill="FULL", reading="125300"),
            dict(line=3, vehicle="FR-02", day="2025-11-11", time="18:05", product="GASOLINE_REGULAR",
                 quantity_milli="42125", paid_centavos="26118", fill="PARTIAL", reading="87250"),
        ])
        categories = Categories()
        categories.items[uid(554)] = dict(category_id=uid(554), category_version=1, category="PARKING",
                                          name="Zona azul", state="ACTIVE", changed_at=AT)
        self.apis = {
            "advances": Ledger(), "approvals": Levels(), "budgets": Finance(Budget()),
            "expense-categories": categories, "fueling-imports": history,
            "intelligence/consumption": Consumed(), "payables": Bills(),
        }
        self.claim = dict(expense_id=uid(560), employee_id=DRIVER, employee_name="Ana Sintética",
                          asset_id=uid(565), source="DIRECT", category="TOLL", reporting_day="2026-12-10",
                          revision=2, due_centavos="3250", paid_centavos="1250",
                          remaining_centavos="2000", state="PARTIALLY_SETTLED")

    def answer(self, path, body, csrf):
        assert path.startswith(BASE)
        tail = path[len(BASE):]
        if tail.endswith("/notifications/self/count"):
            return 200, dict(**DATA, unread=0, more=False)
        if tail == "employees/list":
            return self.apis["advances"].answer(path, body, csrf)
        if tail == "fleet/suppliers/names/list":
            return self.apis["payables"].answer(path, body, csrf)
        for prefix, api in self.apis.items():
            if tail.startswith(prefix + "/"):
                return api.answer(path, body, csrf)
        if tail == "intelligence/kpis/overview":
            values = []
            if body["dimension"] == "ASSET":
                assert body["dimension_id"] in [uid(566), uid(567)] and not body["include_pending"]
                values = [dict(indicator_id="IND-009", name_pt="Custo operacional por km", unit="centavos/km",
                               approved_count=4, pending_count=0, excluded_count=0, status="COMPUTED", sample_small=False,
                               display_value="150" if body["dimension_id"] == uid(566) else "100")]
            return 200, dict(**DATA, overview=dict(**body, values=values))
        if tail == "fleet/assets/list":
            return 200, dict(**DATA, items=[dict(asset(uid(566)), name="Frota 1"), dict(asset(uid(567)), name="Frota 2")], next_cursor="")
        if tail == "stock/movements/list":
            assert body == dict(tank_id=uid(555), replenishment_only=True)
            basis = dict(tank_id=uid(555), product="DIESEL_S10", unit="L", as_of="2026-12-10T10:00:00Z",
                         days=30, dispenses=45, dispensed_milli=3000000, balance_milli=800000, capacity_milli=2000000)
            return 200, dict(**DATA, replenishment=basis)
        if tail == "stock/tanks/list":
            tank = dict(id=uid(555), name="Garagem central", product="DIESEL_S10", unit="L",
                        quantity_milli=800000, value_centavos=480000, allow_negative=False, state="ACTIVE")
            return 200, dict(**DATA, tanks=[tank])
        if tail == "intelligence/settings/read":
            return 200, dict(**DATA, settings=settings())
        if tail == "finance/periods/2026-10/read":
            locked = dict(kind="LOCK", revision=2, from_state="OPEN", to_state="LOCKED",
                          reason="", authority="fin.period.close", operation_id=uid(556),
                          actor_membership_id=uid(557), actor_account_id=uid(558), recorded_at=AT)
            return 200, dict(**DATA, period="2026-10", start_day="2026-10-01", end_day="2026-11-01",
                             time_basis="REPORTING_DAY", state="LOCKED", period_id=uid(559), revision=2,
                             history=[locked])
        if tail == "reimbursements/list":
            return 200, dict(**DATA, items=[self.claim], next_cursor="", open_records=1, open_centavos="2000")
        if tail == f"reimbursements/{self.claim['expense_id']}/read":
            paid = dict(entry_id=uid(561), kind="PAYMENT", method="PIX", amount_centavos="1250",
                        paid_on="2026-12-11", recorded_at="2026-12-11T15:00:00Z", note="")
            return 200, dict(self.claim, entries=[paid])
        raise AssertionError("Unexpected financial guide route " + tail)


def stock(page, capture):
    open_section(page, "intel")
    q = page.locator
    expect(q("#intel-stock-list")).to_contain_text("Garagem central")
    q("#intel-tank-create summary").click()
    q("#intel-tank-name").fill("Garagem norte")
    q("#intel-tank-cap").fill("2000")
    capture(page, "tank-create", "#intel-tank-form button")
    q("#intel-tank-create summary").click()
    q("#stock-entry summary").click()
    q("#stock-tank").select_option(uid(555))
    q("#stock-volume").fill("100,000")
    q("#stock-amount").fill("600,00")
    q("#stock-suppliers").click()
    q("#stock-supplier").select_option(STATION)
    capture(page, "tank-receive", "#stock-save")
    q("#stock-kind").select_option("RECONCILE")
    q("#stock-volume").fill("799,500")
    capture(page, "tank-compare", "#stock-apply")
    q("#stock-entry summary").click()
    q("#replenish summary").click()
    q("#supply-tank").select_option(uid(555))
    q("#supply-reserve").fill("200")
    q("#supply-lead").fill("2")
    q("#supply-delay").fill("1")
    capture(page, "supply-calculate", "#supply-calculate")
    q("#supply-calculate").click()
    expect(q("#replenish-status")).to_contain_text("13/12/2026")
    capture(page, "supply-order", "#replenish-status")
    q("#replenish summary").click()
    q("#ownership-cost summary").click()
    q("#cost-months").fill("24")
    q("#cost-km").fill("1000")
    q("#cost-assets").click()
    for tag, i in [("a", 566), ("b", 567)]:
        q("#cost-" + tag + "-asset").select_option(uid(i))
        if tag == "a":
            capture(page, "vehicle-cost-rate", "#cost-a-apply")
        q("#cost-" + tag + "-apply").click()
    q("#cost-a-value").fill("45000")
    q("#cost-a-residual").fill("33000")
    q("#cost-b-kind").select_option("LEASE")
    q("#cost-b-rent").fill("1250")
    q("#cost-b-included").fill("0,50")
    q("#cost-compare").click()
    expect(q("#ownership-cost-status")).to_contain_text("opção B")
    capture(page, "vehicle-cost-result", "#ownership-cost-status")


def records(page, capture):
    q = page.locator
    open_section(page, "consumption")
    q("#consumption-load").click()
    q("#consumption-list > li").first.get_by_role("button").click()
    first = q("#consumption-spans > li").first
    expect(first).to_contain_text("650 km com 200 L")
    capture(page, "usage-details", first)
    open_section(page, "history")
    q("#history-load").click()
    q("#history-list button").click()
    expect(q("#history-lines li")).to_have_count(2)
    q("#history-reason").fill("Lote importado com datas incorretas")
    capture(page, "batch-undo", "#history-undo-save")


def rules(page, capture):
    q = page.locator
    open_section(page, "findinglimits")
    q("#findinglimits-load").click()
    q("#findinglimits-duplicate_window_minutes").fill("10")
    capture(page, "finding-settings", "#findinglimits-save")
    q("#findinglimits-from").fill("2026-12-01")
    q("#findinglimits-to").fill("2026-12-10")
    q("#findinglimits-to").blur()
    capture(page, "finding-dates", "#findinglimits-run")
    open_section(page, "approvallimits")
    q("#approvallimits-load").click()
    q("#approvallimits-second").fill("800,00")
    q("#approvallimits-third").fill("5000,00")
    capture(page, "approval-levels", page.get_by_role("button", name="Salvar alçadas"))
    open_section(page, "categories")
    q("#categories-load").click()
    page.get_by_role("button", name="Mudar o nome de Zona azul").click()
    q("#categories-name").fill("Estacionamento rotativo")
    capture(page, "category-rename", "#categories-save")
    open_section(page, "budgets")
    q("#budgets-overrun summary").click()
    q("#budgets-overrun-load").click()
    page.get_by_label("Aprovação acima do limite").select_option("yes")
    q("#budgets-overrun-maximum").fill("100,00")
    capture(page, "overrun-rule", "#budgets-overrun-save")
    open_section(page, "periods")
    q("#periods-month").fill("2026-10")
    q("#periods-read").click()
    expect(q("#periods-summary")).to_contain_text("Fechado")
    q("#periods-reason").fill("Correção de lançamento autorizada")
    q("#periods-reason").blur()
    capture(page, "period-reopen", "#periods-change")


def employees(page, capture):
    q = page.locator
    open_section(page, "reimbursements")
    q("#reimbursements-load").click()
    q("#reimbursements-list li button").first.click()
    q("#reimbursements-amount").fill("20,00")
    q("#reimbursements-day").fill("2026-12-12")
    q("#reimbursements-day").blur()
    q("#reimbursements-method").select_option("PIX")
    capture(page, "refund-pay", "#reimbursements-save")
    q("#reimbursements-entry").select_option(index=1)
    q("#reimbursements-reason").fill("Pagamento registrado para outra pessoa")
    capture(page, "refund-reverse", "#reimbursements-undo")
    open_section(page, "advances")
    q("#advances-load").click()
    q("#advances-start").click()
    q("#advances-employee").select_option(DRIVER)
    q("#advances-given").fill("500,00")
    q("#advances-given-day").fill("2026-12-11")
    q("#advances-given-method").select_option("PIX")
    q("#advances-purpose").fill("Viagem a Santos")
    capture(page, "advance-give", "#advances-give-save")
    q("#advances-give-save").click()
    expect(q("#advances-status")).to_contain_text("Adiantamento registrado")
    q("#advances-cost").select_option(TOLL)
    expect(q("#advances-settled")).to_have_value("32,50")
    capture(page, "advance-settle", "#advances-settle-save")
    q("#advances-settle-save").click()
    expect(q("#advances-status")).to_contain_text("Acerto registrado")
    q("#advances-returned-method").select_option("CASH")
    capture(page, "advance-return", "#advances-return-save")


def bills(page, capture):
    q = page.locator
    open_section(page, "payables")
    q("#payables-load").click()
    q("#payables-start").click()
    q("#payables-supplier").select_option(STATION)
    q("#payables-shown").select_option("ACCOUNT")
    expect(q("#payables-costs-list input[type=checkbox]")).to_have_count(2)
    q("#payables-mark").click()
    q("#payables-document").fill("NF 4512")
    q("#payables-due").fill("2026-12-23")
    q("#payables-due").blur()
    capture(page, "bill-record", "#payables-save")
    q("#payables-save").click()
    expect(q("#payables-status")).to_contain_text("Conta registrada")
    q("#payables-amount").fill("1000,00")
    q("#payables-day").fill("2026-12-12")
    q("#payables-day").blur()
    q("#payables-method").select_option("BANK_SLIP")
    capture(page, "bill-payment", "#payables-pay-save")
    q("#payables-pay-save").click()
    expect(q("#payables-status")).to_contain_text("Pagamento registrado")
    q("#payables-entry").select_option(index=1)
    q("#payables-reason").fill("Anotação vinculada à conta errada")
    capture(page, "bill-reverse", "#payables-undo")


def run(capture):
    errors = []
    with sync_playwright() as pw:
        # Chromium uses the process language for native date inputs, independently of the page locale.
        language = dict(os.environ, LANG="pt_BR.UTF-8", LANGUAGE="pt_BR:pt", LC_ALL="pt_BR.UTF-8")
        browser = pw.chromium.launch(args=["--lang=pt-BR"], env=language)
        page = training_page(browser, Accounts(), errors, now="2026-12-20T15:00:00Z")
        page.set_default_timeout(15000)
        page.on("dialog", lambda dialog: dialog.accept())
        for walk in (stock, records, rules, employees, bills):
            walk(page, capture)
            assert not errors, errors
        page.context.close()
        proposals = Ledger()
        proposals.proposals = [dict(proposal_id=uid(325), expense_id=TOLL, expense_revision=1,
                                    advance_revision=1, amount_centavos="1200", state="PENDING")]
        page = training_page(browser, proposals, errors, now="2026-12-20T15:00:00Z")
        open_section(page, "advances")
        page.locator("#advances-load").click()
        page.locator("#advances-list button").first.click()
        actions = page.locator("#advances-proposals")
        expect(actions).to_contain_text("Aguardando decisão")
        capture(page, "advance-proposal", actions.get_by_role("button", name="Aprovar acerto"))
        capture(page, "advance-decline", actions.get_by_role("button", name="Recusar proposta"))
        assert not errors, errors
        browser.close()
