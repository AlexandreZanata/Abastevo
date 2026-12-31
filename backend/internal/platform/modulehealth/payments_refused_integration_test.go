//go:build integration

package modulehealth

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// B-BR-PAY-14: money that a provider took and whose notice was refused is told to a
// person, and nothing else that was refused is.
func TestNoticeRefusedTellsOfMoneyWithoutAccess(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 1), Now: time.Now}
	check := findCheck(t, "payments", "notice-refused")
	mustExec(t, f, `INSERT INTO payment_inbox (provider, environment, merchant, event_id, payload_hash, event_type, resource_type, resource_id)
		VALUES ('stripe', 'production', 'abastevo', 'evt_paid', repeat('a', 64), 'invoice.paid', 'invoice', 'in_paid')`)
	for _, c := range []struct {
		name, change string
		want         Level
	}{
		{"it waits for its turn", `SELECT 1`, Healthy},
		{"it was refused", `UPDATE payment_inbox SET state = 'CONFLICT', last_error = 'settlement-binding'`, Degraded},
		{"a refusal of another kind of notice", `UPDATE payment_inbox SET event_type = 'customer.subscription.updated'`, Healthy},
		{"money by Pix", `UPDATE payment_inbox SET provider = 'asaas', event_type = 'PAYMENT_RECEIVED', resource_type = 'payment'`, Degraded},
		{"the money of a test", `UPDATE payment_inbox SET environment = 'test'`, Healthy},
		{"a month later", `UPDATE payment_inbox SET environment = 'production', received_at = now() - interval '31 days'`, Healthy},
		{"a day before it", `UPDATE payment_inbox SET received_at = now() - interval '29 days'`, Degraded},
	} {
		mustExec(t, f, c.change)
		if got := looker.ask(t.Context(), "payments", check, time.Now()); got.Level != c.want {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
	// A second notice about the same payment, and then the month that was given after all.
	mustExec(t, f, `INSERT INTO payment_inbox (provider, environment, merchant, event_id, payload_hash, event_type, resource_type, resource_id, state)
		VALUES ('asaas', 'production', 'abastevo', 'evt_again', repeat('b', 64), 'PAYMENT_RECEIVED', 'payment', 'in_paid', 'CONFLICT')`)
	if got := looker.ask(t.Context(), "payments", check, time.Now()); got.Detail != "rows=1" {
		t.Errorf("two notices about one payment: %+v", got)
	}
	mustExec(t, f, `SET LOCAL session_replication_role = replica;
		INSERT INTO payment_settlements (id, order_id, attempt_id, account_id, offer_id, channel, provider, environment, merchant, remote_payment_id,
			provider_status, authority, amount_centavos, currency, state, outcome, settled_at)
		SELECT gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'premium.monthly', 'asaas_pix_automatic', provider, environment, merchant, resource_id,
			'RECEIVED', 'provider_verified', 1000, 'BRL', 'SETTLED', 'GRANTED', received_at FROM payment_inbox WHERE event_id = 'evt_again'`)
	if got := looker.ask(t.Context(), "payments", check, time.Now()); got.Level != Healthy {
		t.Errorf("a payment that was accepted after all: %+v", got)
	}
}
