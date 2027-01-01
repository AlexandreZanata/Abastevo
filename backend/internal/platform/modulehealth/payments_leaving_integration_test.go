//go:build integration

package modulehealth

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// B-BR-PAY-19: a request to stop paying that waits for its next try is no news,
// and one whose subscription ended by another way needs nobody.
func TestLeavingStuckTellsWhatNeedsAPerson(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 1), Now: time.Now}
	check := findCheck(t, "payments", "leaving-stuck")
	mustExec(t, f, `INSERT INTO accounts (id, alias, status) VALUES ('40000000-0000-4000-8000-000000000001', 'leaving', 'active')`)
	mustExec(t, f, `INSERT INTO payment_contracts (id, account_id, offer_id, source, environment, merchant, provider, remote_subscription_id, remote_customer_id, provider_status, cancel_at_period_end, last_event_at)
		VALUES ('40000000-0000-4000-8000-000000000002', '40000000-0000-4000-8000-000000000001', 'premium', 'stripe_card', 'production', 'abastevo', 'stripe', 'sub_leaving', 'cus_leaving', 'active', false, now())`)
	mustExec(t, f, `INSERT INTO payment_billing_exits (id, account_id, operation_key, reason, state, requested_at, last_event_at)
		VALUES ('40000000-0000-4000-8000-000000000003', '40000000-0000-4000-8000-000000000001', 'leaving', 'OWNER_REQUEST', 'PENDING', now(), now())`)
	mustExec(t, f, `INSERT INTO payment_billing_exit_sources (id, exit_id, account_id, source, local_id, remote_id, offer_id, provider, environment, merchant, state, attempts, last_event_at)
		VALUES ('40000000-0000-4000-8000-000000000004', '40000000-0000-4000-8000-000000000003', '40000000-0000-4000-8000-000000000001', 'stripe_card', '40000000-0000-4000-8000-000000000002', 'sub_leaving', 'premium', 'stripe', 'production', 'abastevo', 'PENDING', 9, now())`)
	for _, c := range []struct {
		name, change string
		want         Level
	}{
		{"it waits for its next try", `UPDATE payment_billing_exit_sources SET created_at = now() - interval '23 hours'`, Healthy},
		{"it does not work", `UPDATE payment_billing_exit_sources SET created_at = now() - interval '25 hours'`, Degraded},
		{"it worked", `UPDATE payment_billing_exit_sources SET state = 'DONE'`, Healthy},
		{"it gave up", `UPDATE payment_billing_exit_sources SET state = 'REVIEW', created_at = now()`, Degraded},
		{"the subscription of a test", `UPDATE payment_billing_exit_sources SET environment = 'test'`, Healthy},
		{"the bank already ends it", `UPDATE payment_billing_exit_sources SET environment = 'production'; UPDATE payment_contracts SET cancel_at_period_end = true`, Healthy},
	} {
		mustExec(t, f, c.change)
		if got := looker.ask(t.Context(), "payments", check, time.Now()); got.Level != c.want {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
}
