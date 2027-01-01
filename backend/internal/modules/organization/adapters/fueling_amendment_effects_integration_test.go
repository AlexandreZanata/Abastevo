//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// amendsFixture is a company with one person who proposes and one who decides.
type amendsFixture struct {
	expenseState
	router         chi.Router
	base           string
	owner, finance matrixPerson
	dispatcher     jobs.Dispatcher
}

func fuelingAmendsFixture(t *testing.T) amendsFixture {
	t.Helper()
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	x.fuelingState.store.Prices = intelpg.PriceWriter{}
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	opts := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{52}, 32), Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t)}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(opts)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]jobs.Handler{}
	for _, h := range handlers {
		active[h.Kind()] = h
	}
	a := amendsFixture{expenseState: x, router: router, base: "/v1/orgs/" + fx.scope.OrgID().String(), owner: matrixNewPerson(t, fx, router), finance: matrixNewPerson(t, fx, router),
		dispatcher: jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Kind: exportpg.BuildKind, Handlers: active, WorkerID: "amended-fueling-test", LeaseTTL: time.Minute, RetryDelay: time.Millisecond}}
	matrixAssign(t, fx, a.owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, a.finance, "FINANCE", "ORG", "ACTIVE")
	return a
}

func (a amendsFixture) post(t *testing.T, p matrixPerson, path string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	return matrixCall(t, a.deviceFixtureState, a.router, p, a.base+path, body, status, code, "", nil)
}

// buy records one fueling and approves it as the first version.
func (a amendsFixture) buy(t *testing.T, quantity, paid, reading string, edit func(map[string]any)) (string, time.Time) {
	t.Helper()
	at := a.declaredNow(t)
	op := a.op(t, a.syncFixtureState, at, func(_, p map[string]any) {
		p["quantity"], p["paid_total"], p["reading"].(map[string]any)["value"] = quantity, paid, reading
		if edit != nil {
			edit(p)
		}
	})
	if ack, err := a.process(t, a.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	id := op.Snapshot().Entity.ID
	for i, decision := range []string{"OPEN", "APPROVE"} {
		a.post(t, a.owner, "/fuelings/"+id+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": i + 1, "decision": decision}, 200, "")
	}
	return id, at
}

func (a amendsFixture) propose(t *testing.T, id string, sequence int, quantity, paid, fill string, status int, code string) any {
	t.Helper()
	body := proposal(t, sequence, quantity, paid)
	body["fill"] = fill
	return a.post(t, a.owner, "/fuelings/"+id+"/amendments/propose", body, status, code)["amendment_id"]
}

func (a amendsFixture) decide(t *testing.T, id, decision string, sequence int, amendment any, notes map[string]any, status int, code string) {
	t.Helper()
	body := verdict(t, decision, sequence, amendment)
	if notes != nil {
		body["warning_notes"] = notes
	}
	a.post(t, a.finance, "/fuelings/"+id+"/amendments/decide", body, status, code)
}

func (a amendsFixture) read(t *testing.T, id string) map[string]any {
	t.Helper()
	return a.post(t, a.finance, "/fuelings/"+id+"/review/read", map[string]any{}, 200, "")
}

func (a amendsFixture) kpis(t *testing.T, dimension map[string]any) map[string]map[string]any {
	t.Helper()
	result := map[string]map[string]any{}
	for _, entry := range a.post(t, a.owner, "/intelligence/kpis/overview", dimension, 200, "")["overview"].(map[string]any)["values"].([]any) {
		item := entry.(map[string]any)
		result[item["indicator_id"].(string)] = item
	}
	return result
}

func (a amendsFixture) download(t *testing.T, kind string) []byte {
	t.Helper()
	request := a.post(t, a.owner, "/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{}}, 202, "")
	if found, err := a.dispatcher.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("export worker", found, err)
	}
	path := "/reports/exports/" + request["export"].(map[string]any)["export_id"].(string)
	grant := a.post(t, a.owner, path+"/access", map[string]any{}, 200, "")
	content := a.post(t, a.owner, path+"/content", map[string]any{"capability": grant["capability"]}, 200, "")
	data, err := base64.StdEncoding.DecodeString(content["content_base64"].(string))
	if err != nil || len(data) == 0 {
		t.Fatal("missing private file", err)
	}
	return data
}

// B-BR-EMP-761: cost, budget, consumption, indicators and exports count the
// version in effect once, before and after the approval.
func TestAmendedFuelingReachesEveryReaderOnce(t *testing.T) {
	a := fuelingAmendsFixture(t)
	opening, _ := a.buy(t, "80000", "51920", "184190000", nil)
	closing, _ := a.buy(t, "60000", "38940", "184790000", nil)
	day := a.read(t, closing)["reporting_day"].(string)
	next, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	line := func(limit string) {
		t.Helper()
		a.post(t, a.owner, "/budgets/lines/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day, "period_end": next.AddDate(0, 0, 1).Format(time.DateOnly), "dimension": "ORGANIZATION", "limit_centavos": limit}, 200, "")
	}
	line("91000")
	check := func(step string, total int64, quantity, cost float64, spans int, parts ...string) {
		t.Helper()
		paid := strconv.FormatInt(total, 10)
		kpis := a.kpis(t, map[string]any{"dimension": "ORG", "include_pending": true})
		for _, id := range []string{"IND-001", "IND-008"} {
			if k := kpis[id]; k["display_value"] != paid || k["pending_count"] != nil && k["pending_count"] != float64(0) {
				t.Fatal(step, id, k)
			}
		}
		for _, entry := range a.post(t, a.owner, "/budgets/lines/list", map[string]any{}, 200, "")["lines"].([]any) {
			if l := entry.(map[string]any); l["consumed_centavos"] != paid || l["pending_centavos"] != "0" {
				t.Fatal(step, "budget", l)
			}
		}
		view := a.post(t, a.owner, "/intelligence/consumption/read", map[string]any{"asset_id": a.vehicle.AssetID}, 200, "")["consumption"].(map[string]any)
		if got := view["spans"].([]any); len(got) != spans {
			t.Fatal(step, "spans", got)
		} else if spans == 1 {
			if s := got[0].(map[string]any); s["reason"] != nil || s["usage"] != 600000.0 || s["quantity_milli"] != quantity || s["cost_centavos"] != cost || s["fuelings"] != 1.0 {
				t.Fatal(step, "span", s)
			}
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(a.download(t, "fin.accounting_competence.csv")), "\ufeff"))).ReadAll()
		if err != nil || len(rows) != 1+len(parts) {
			t.Fatal(step, "accounting file", err, len(rows))
		}
		amounts := []string{}
		for _, row := range rows[1:] {
			if amounts = append(amounts, row[7]); row[8] != row[7] || row[9] != "APPROVED" {
				t.Fatal(step, "accounting row", row)
			}
		}
		slices.Sort(amounts)
		slices.Sort(parts)
		if !slices.Equal(amounts, parts) {
			t.Fatal(step, "accounting amounts", amounts, parts)
		}
		statement := a.download(t, "rpt.fueling_statement.pdf")
		if bytes.Count(statement, []byte("cents=")) != len(parts) {
			t.Fatal(step, "statement repeats a fueling")
		}
		for _, part := range parts {
			if !bytes.Contains(statement, []byte("cents="+part+" ")) {
				t.Fatal(step, "statement without", part)
			}
		}
	}
	check("approved", 90860, 60000, 38940, 1, "51920", "38940")
	first := a.propose(t, closing, 3, "50000", "32450", "FULL", 200, "")
	check("proposed", 90860, 60000, 38940, 1, "51920", "38940")
	a.decide(t, closing, "REFUSE", 3, first, nil, 200, "")
	check("refused", 90860, 60000, 38940, 1, "51920", "38940")
	a.decide(t, closing, "APPROVE", 3, a.propose(t, closing, 3, "50000", "32450", "FULL", 200, ""), nil, 200, "")
	check("amended", 84370, 50000, 32450, 1, "51920", "32450")
	// Without a full tank nothing closes the interval.
	a.decide(t, closing, "APPROVE", 4, a.propose(t, closing, 4, "50000", "32450", "PARTIAL", 200, ""), nil, 200, "")
	check("partial", 84370, 0, 0, 0, "51920", "32450")
	a.decide(t, closing, "APPROVE", 5, a.propose(t, closing, 5, "50000", "32450", "FULL", 200, ""), nil, 200, "")
	check("full again", 84370, 50000, 32450, 1, "51920", "32450")

	// B-BR-EMP-764: a rise respects the budget, exactly up to its limit.
	volume := func(paid int) string { return strconv.Itoa((paid*1000 + 324) / 649) }
	over := a.propose(t, closing, 6, volume(39081), "39081", "FULL", 200, "")
	a.decide(t, closing, "APPROVE", 6, over, nil, 409, "BUDGET_EXCEEDED")
	if view := a.read(t, closing); view["paid_centavos"] != "32450" || view["amendment_pending"] != true {
		t.Fatal("a refused rise left something", view)
	}
	a.decide(t, closing, "REFUSE", 6, over, nil, 200, "")
	a.decide(t, closing, "APPROVE", 6, a.propose(t, closing, 6, volume(39080), "39080", "FULL", 200, ""), nil, 200, "")
	// A line that starts above its limit refuses no lower amount, and no equal one.
	line("1000")
	a.decide(t, closing, "APPROVE", 7, a.propose(t, closing, 7, volume(39080), "39080", "PARTIAL", 200, ""), nil, 200, "")
	a.decide(t, closing, "APPROVE", 8, a.propose(t, closing, 8, "50000", "32450", "FULL", 200, ""), nil, 200, "")
	up := a.propose(t, closing, 9, volume(32451), "32451", "FULL", 200, "")
	a.decide(t, closing, "APPROVE", 9, up, nil, 409, "BUDGET_EXCEEDED")
	a.post(t, a.owner, "/fuelings/"+closing+"/amendments/withdraw", withdrawal(t, 9, up), 200, "")
	check("after the limits", 84370, 50000, 32450, 1, "51920", "32450")
	if a.read(t, opening)["sequence"] != float64(3) {
		t.Fatal("another fueling moved")
	}
}

// B-BR-EMP-764: a card statement line holds the amount, and a locked month
// holds every command.
func TestAmendedFuelingRespectsTheCardAndTheMonth(t *testing.T) {
	a := fuelingAmendsFixture(t)
	fx, org := a.deviceFixtureState, a.scope.OrgID().String()
	source, approval, connection := onboardingID(t), onboardingID(t), onboardingID(t)
	for _, statement := range []string{
		`INSERT INTO org_capabilities(org_id,capability,enabled) VALUES('` + org + `','integrations',true)`,
		`INSERT INTO org_connector_approvals(org_id,id,revision,kind,provider_code,resource_id,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
 VALUES('` + org + `','` + approval + `',1,'FUEL_CARD_STATEMENT','synthetic-card','` + source + `',4096,3,'APPROVED','synthetic-statement-v1',clock_timestamp())`,
	} {
		if _, err := fx.f.Admin.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	cards := "/integrations/connections/"
	a.post(t, a.owner, cards+"configure", map[string]any{"schema_version": 1, "operation_id": connection, "approval_id": approval, "approval_revision": 1, "label": "Synthetic cards"}, 200, "")
	a.post(t, a.owner, cards+connection+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	charge := func(id string, at time.Time, paid, want string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "source_account_id": source,
			"csv": "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n" + onboardingID(t) + "," + id + "," + at.Format(time.RFC3339Nano) + ",BRL," + paid + "\n"}
		preview := a.post(t, a.owner, cards+connection+"/fuel-card/preview", body, 200, "")
		if status := preview["rows"].([]any)[0].(map[string]any)["status"]; status != want {
			t.Fatal("statement row", paid, status)
		}
		if want == "LINKED" {
			body["preview_token"] = preview["preview_token"]
			a.post(t, a.owner, cards+connection+"/fuel-card/confirm", body, 200, "")
		}
	}
	id, at := a.buy(t, "80000", "51920", "184190000", nil)
	// The statement compares the version in effect: the proposal matches nothing.
	first := a.propose(t, id, 3, "70000", "45430", "FULL", 200, "")
	charge(id, at, "45430", "REVIEW_REQUIRED")
	// The line arrives while the proposal waits: it cannot be approved any more.
	charge(id, at, "51920", "LINKED")
	a.decide(t, id, "APPROVE", 3, first, nil, 409, "CONFLICT")
	if view := a.read(t, id); view["amount_locked"] != true || view["paid_centavos"] != "51920" {
		t.Fatal("amount held by the card", view)
	}
	a.decide(t, id, "REFUSE", 3, first, nil, 200, "")
	a.propose(t, id, 3, "70000", "45430", "FULL", 409, "CONFLICT")
	// The quantity and the fill level do not contradict the card.
	a.decide(t, id, "APPROVE", 3, a.propose(t, id, 3, "80001", "51920", "PARTIAL", 200, ""), nil, 200, "")

	other, moment := a.buy(t, "60000", "38940", "184790000", nil)
	a.decide(t, other, "APPROVE", 3, a.propose(t, other, 3, "50000", "32450", "FULL", 200, ""), nil, 200, "")
	charge(other, moment, "38940", "REVIEW_REQUIRED")
	charge(other, moment, "32450", "LINKED")

	open := a.propose(t, id, 4, "80002", "51920", "FULL", 200, "")
	period := "/finance/periods/" + a.read(t, id)["reporting_day"].(string)[:7]
	a.post(t, a.owner, period+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	a.propose(t, other, 4, "50001", "32450", "FULL", 409, "PERIOD_LOCKED")
	a.decide(t, id, "APPROVE", 4, open, nil, 409, "PERIOD_LOCKED")
	a.decide(t, id, "REFUSE", 4, open, nil, 409, "PERIOD_LOCKED")
	a.post(t, a.owner, "/fuelings/"+id+"/amendments/withdraw", withdrawal(t, 4, open), 409, "PERIOD_LOCKED")
	a.post(t, a.owner, period+"/reopen", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "reason": "Synthetic correction of an approved fueling"}, 200, "")
	a.decide(t, id, "APPROVE", 4, open, nil, 200, "")
	if view := a.read(t, id); view["quantity"] != "80002" || view["revision"] != float64(3) || view["paid_centavos"] != "51920" {
		t.Fatal("after the reopening", view)
	}
}

// B-BR-EMP-763, 764: what the employee is owed follows the new amount, and the
// new values answer the warnings of a correction.
func TestAmendedFuelingSettlesDebtsAndWarnings(t *testing.T) {
	a := fuelingAmendsFixture(t)
	id, _ := a.buy(t, "20000", "20000", "184200000", func(p map[string]any) { p["unit_price"], p["payer"], p["payment_method"] = "10000", "EMPLOYEE", "PIX" })
	owed := func(state, due, paid, remaining, open string) map[string]any {
		t.Helper()
		got := a.post(t, a.finance, "/reimbursements/list", map[string]any{}, 200, "")
		items := got["items"].([]any)
		if len(items) != 1 || got["open_centavos"] != open {
			t.Fatal("reimbursements", got)
		}
		item := items[0].(map[string]any)
		if item["state"] != state || item["due_centavos"] != due || item["paid_centavos"] != paid || item["remaining_centavos"] != remaining {
			t.Fatal("reimbursement", item)
		}
		return item
	}
	debt := owed("OPEN", "20000", "0", "20000", "20000")
	first := a.propose(t, id, 3, "21000", "21000", "FULL", 200, "")
	owed("OPEN", "20000", "0", "20000", "20000")
	a.decide(t, id, "APPROVE", 3, first, nil, 200, "")
	owed("OPEN", "21000", "0", "21000", "21000")
	a.post(t, a.finance, "/reimbursements/"+debt["expense_id"].(string)+"/pay", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "amount_centavos": "21000", "paid_on": debt["reporting_day"], "method": "PIX"}, 200, "")
	a.decide(t, id, "APPROVE", 4, a.propose(t, id, 4, "15000", "15000", "FULL", 200, ""), nil, 200, "")
	owed("OVERPAID", "15000", "21000", "0", "0")
	a.decide(t, id, "APPROVE", 5, a.propose(t, id, 5, "26000", "26000", "FULL", 200, ""), nil, 200, "")
	owed("PARTIALLY_SETTLED", "26000", "21000", "5000", "5000")

	// More than the tanks hold, at a price that does not match.
	odd := a.propose(t, id, 6, "300000", "26000", "FULL", 200, "")
	open := a.read(t, id)["amendments"].([]any)[0].(map[string]any)
	if got := open["warnings"].([]any); !slices.Equal(got, []any{"ARITHMETIC_MISMATCH", "OVER_CAPACITY"}) || len(open["similar"].([]any)) != 0 {
		t.Fatal("warnings of the proposal", open)
	}
	a.decide(t, id, "APPROVE", 6, odd, nil, 422, "VALIDATION_FAILED")
	a.decide(t, id, "APPROVE", 6, odd, map[string]any{"OVER_CAPACITY": "Synthetic note"}, 422, "VALIDATION_FAILED")
	a.decide(t, id, "APPROVE", 6, odd, map[string]any{"OVER_CAPACITY": "Synthetic note", "ARITHMETIC_MISMATCH": "Synthetic note"}, 200, "")
	if view := a.read(t, id); !slices.Equal(view["warnings"].([]any), []any{"ARITHMETIC_MISMATCH", "OVER_CAPACITY"}) || len(view["history"].([]any)[6].(map[string]any)["warning_notes"].(map[string]any)) != 2 {
		t.Fatal("warnings of the version", view)
	}
	a.decide(t, id, "APPROVE", 7, a.propose(t, id, 7, "22000", "22000", "FULL", 200, ""), nil, 200, "")
	if view := a.read(t, id); len(view["warnings"].([]any)) != 0 {
		t.Fatal("the version kept the earlier warnings", view["warnings"])
	}

	// The proposed values look like another fueling.
	twin, _ := a.buy(t, "23000", "23000", "184500000", func(p map[string]any) { p["unit_price"], p["payer"], p["payment_method"] = "10000", "COMPANY", "PIX" })
	same := a.propose(t, id, 8, "23000", "23000", "FULL", 200, "")
	open = a.read(t, id)["amendments"].([]any)[0].(map[string]any)
	if similar := open["similar"].([]any); len(similar) != 1 || similar[0].(map[string]any)["fueling_id"] != twin || !slices.Equal(open["warnings"].([]any), []any{"SIMILAR_FUELING"}) {
		t.Fatal("similar fueling of the proposal", open)
	}
	a.decide(t, id, "APPROVE", 8, same, nil, 422, "VALIDATION_FAILED")
	a.decide(t, id, "APPROVE", 8, same, map[string]any{"SIMILAR_FUELING": "Two pumps for one truck"}, 200, "")
	if view := a.read(t, id); view["suspected_duplicate"] != true {
		t.Fatal("the suspicion of the new version", view)
	}
	a.post(t, a.finance, "/fuelings/"+id+"/review/keep-both", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 9, "other_fueling_id": twin, "other_revision": 1, "reason": "Two pumps for one truck"}, 200, "")
	if view := a.read(t, id); view["suspected_duplicate"] != false || view["state"] != "APPROVED" {
		t.Fatal("both kept", view)
	}
	// The decision holds for the versions compared.
	a.decide(t, twin, "APPROVE", 3, a.propose(t, twin, 3, "23000", "23000", "PARTIAL", 200, ""), map[string]any{"SIMILAR_FUELING": "Two pumps for one truck"}, 200, "")
	if view := a.read(t, id); view["suspected_duplicate"] != true {
		t.Fatal("a new version kept the earlier decision", view)
	}

	// An open proposal is work left when the company closes.
	reviews := func() any {
		t.Helper()
		return a.post(t, a.owner, "/lifecycle/open-items", map[string]any{}, 200, "")["open_items"].(map[string]any)["reviews"]
	}
	before := reviews().(float64)
	last := a.propose(t, id, 9, "22000", "22000", "FULL", 200, "")
	if reviews() != before+1 {
		t.Fatal("closure ignores the proposal", before, reviews())
	}
	a.decide(t, id, "REFUSE", 9, last, nil, 200, "")
	if reviews() != before {
		t.Fatal("closure counts an ended proposal", before, reviews())
	}
}
