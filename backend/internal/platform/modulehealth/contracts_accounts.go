package modulehealth

import "time"

func accounts() []Contract {
	return []Contract{
		accountsContract(), privacyContract(), alertsContract(), cloudContract(), driverContract(),
	}
}

// erasureRuleFrom is when every part of the present erasure of an account was
// live: its last parts came with the release of the night of 2026-12-27. What an
// earlier release left is a decision of the owner and no fault (B-BR-PR12a).
const erasureRuleFrom = `timestamptz '2026-12-29 00:00:00+00'`

// erasedSince is one deleted account whose erasure ended under that rule.
const erasedSince = `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour' AND e.requested_at >= ` + erasureRuleFrom + ` AND `

func accountsContract() Contract {
	return Contract{
		Module: "accounts", Label: "Contas e entrada",
		Paths: []string{"/v1/accounts", "/v1/identity", "/v1/contributors/me/keys", "/v1/admin/accounts"},
		Checks: []Check{{
			// The primary keys of the keys, links and bindings, and the account index of the
			// sessions and addresses; OFFSET 0 keeps the planner from reading the sessions
			// of everybody. Nobody enters with a session older than 30 days, and the first
			// deletions of October did not remove the key of an account.
			Name: "deleted-enters", Rule: "B-BR-A04", Level: Broken, Every: time.Hour,
			Says: "Uma conta apagada ainda guarda uma forma de entrar, como sessão aberta, chave, e-mail ou conta do Google.",
			Count: `SELECT count(*) FROM accounts a WHERE a.status = 'deleted' AND (
  EXISTS (SELECT 1 FROM account_session_families f
    WHERE f.account_id = a.id AND f.revoked_at IS NULL AND f.issued_at > now() - interval '30 days' OFFSET 0)
  OR EXISTS (SELECT 1 FROM account_key_credentials k JOIN account_erasure_requests e ON e.account_id = k.account_id
    WHERE k.account_id = a.id AND e.requested_at >= timestamptz '2026-11-01 00:00:00+00')
  OR EXISTS (SELECT 1 FROM account_provider_links l WHERE l.account_id = a.id)
  OR EXISTS (SELECT 1 FROM account_addresses d WHERE d.account_id = a.id)
  OR EXISTS (SELECT 1 FROM account_contributor_bindings b WHERE b.account_id = a.id))`,
		}, {
			// A purge every minute keeps the table small, so it is read whole.
			Name: "codes-kept", Rule: "B-BR-016", Level: Broken, Every: 24 * time.Hour,
			Says:  "Códigos de entrada por e-mail continuam guardados dois dias depois de enviados. Eles não abrem mais nada, mas já deviam ter sido apagados.",
			Count: `SELECT count(*) FROM account_email_codes WHERE issued_at < now() - interval '2 days'`,
		}},
	}
}

func privacyContract() Contract {
	return Contract{
		Module: "privacy", Label: "Privacidade: apagar conta e baixar dados",
		Paths: []string{"/v1/privacy", "/v1/accounts/deletion", "/v1/accounts/exports"},
		Jobs: []string{
			"account-erasure-reconcile", "account-erasure-survivors", "account-provider-revoke", "privacy-erasure",
			"privacy-export-build", "account-export-build", "privacy-retention",
			"privacy-training-promote", "privacy-training-reconcile", "privacy-training-sweep",
		},
		Checks: []Check{{
			// account_erasure_requests_due_idx.
			Name: "deletion-late", Rule: "B-BR-016", Level: Broken, Every: time.Hour,
			Says: "Alguém apagou a conta há mais de um dia e o apagamento dos dados ainda não terminou.",
			Count: `SELECT count(*) FROM account_erasure_requests
WHERE completed_at IS NULL AND requested_at < now() - interval '1 day'`,
		}, {
			// The requests are few, so they are read whole; a later one that ended is read
			// by privacy_requests_owner_idx. Deleting the account does the same work. One
			// that failed stays so until the person asks again, hence the month.
			Name: "data-deletion-late", Rule: "B-BR-016", Level: Degraded, Every: time.Hour,
			Says: "Alguém pediu há mais de um dia para apagar os dados que enviou e isso ainda não aconteceu.",
			Count: `SELECT count(*) FROM privacy_requests r
WHERE r.type = 'DELETION' AND r.status <> 'READY' AND r.requested_at BETWEEN now() - interval '30 days' AND now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM privacy_requests n WHERE n.contributor_id = r.contributor_id
    AND n.type = 'DELETION' AND n.status = 'READY' AND n.requested_at >= r.requested_at)
  AND NOT EXISTS (SELECT 1 FROM account_erasure_intents i
    WHERE i.contributor_id = r.contributor_id AND i.completed_at >= r.requested_at)`,
		}, {
			// account_export_requests_age_idx. The person who asked again and got the file
			// is served.
			Name: "export-late", Rule: "EXP-02", Level: Degraded, Every: time.Hour,
			Says: "Alguém pediu uma cópia dos seus dados e o arquivo não ficou pronto.",
			Count: `SELECT (SELECT count(*) FROM privacy_requests WHERE type = 'EXPORT' AND status = 'REQUESTED'
    AND requested_at BETWEEN now() - interval '7 days' AND now() - interval '1 hour')
  + (SELECT count(*) FROM account_export_requests r WHERE r.requested_at BETWEEN now() - interval '1 day' AND now() - interval '1 hour'
    AND (r.status = 'REQUESTED' OR (r.status = 'FAILED' AND r.expires_at IS NULL))
    AND NOT EXISTS (SELECT 1 FROM account_export_requests n
      WHERE n.account_id = r.account_id AND n.requested_at > r.requested_at AND n.status = 'READY'))`,
		}, {
			// privacy_requests_expiry_idx and account_export_requests_expiry_idx.
			Name: "exports-kept", Rule: "EXP-05", Level: Broken, Every: time.Hour,
			Says: "Cópias de dados pessoais que já venceram continuam guardadas depois de dois dias.",
			Count: `SELECT (SELECT count(*) FROM privacy_requests
    WHERE status = 'READY' AND archive IS NOT NULL AND expires_at < now() - interval '2 days')
  + (SELECT count(*) FROM account_export_requests
    WHERE status = 'READY' AND chunk_count > 0 AND expires_at < now() - interval '2 days')`,
		}, {
			// The table holds one row for each offered photo; the revocations are read by key.
			Name: "training-kept", Rule: "B-BR-016", Level: Broken, Every: time.Hour,
			Says: "Alguém retirou a permissão de usar suas fotos para melhorar a leitura de preços e as cópias não foram apagadas em 24 horas.",
			Count: `SELECT count(*) FROM privacy_training_derivatives d WHERE d.output_state <> 'PURGED' AND (
  (d.state = 'REVOKED' AND d.revoked_at < now() - interval '25 hours')
  OR EXISTS (SELECT 1 FROM privacy_training_revocations r WHERE r.contributor_id = d.contributor_id
    AND r.revision >= d.consent_revision AND r.revoked_at < now() - interval '25 hours'))`,
		}, {
			// The queue is short, so it is read whole. After 30 days the row leaves anyway.
			Name: "apple-still-linked", Rule: "B-BR-A04", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Contas apagadas há mais de uma semana ainda aparecem ligadas ao Abastevo na Apple.",
			Count: `SELECT count(*) FROM account_provider_revocations WHERE requested_at < now() - interval '7 days'`,
		}},
		Probes: []Probe{{Path: "/v1/privacy/training-terms"}},
	}
}

func alertsContract() Contract {
	return Contract{
		Module: "alerts", Label: "Alertas de preço",
		Paths: []string{"/v1/alerts"},
		Jobs:  []string{"alerts-evaluate", "alerts-dispatch"},
		Checks: []Check{{
			// alert_inbox_due_idx. A minute job of the last minutes exists only while the
			// alerts are on.
			Name: "dispatch-late", Rule: "B-BR-PR33", Level: Broken, Every: 15 * time.Minute,
			Says: "Alertas de preço prontos esperam há mais de duas horas e não chegaram aos motoristas.",
			Count: `SELECT count(*) FROM alert_inbox i
WHERE i.status = 'evaluated' AND i.due_at < now() - interval '2 hours'
  AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id = i.account_id AND a.status = 'deleted')
  AND EXISTS (SELECT 1 FROM job_queue j
    WHERE j.dedupe_key = ANY (ARRAY(SELECT 'schedule:alerts-dispatch-every-minute:'
        || to_char((now() - ago * interval '1 minute') AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:"00Z"')
      FROM generate_series(1, 10) AS ago)))`,
		}, {
			// alert_inbox_created_idx.
			Name: "inbox-old", Rule: "B-BR-PR34", Level: Broken, Every: 24 * time.Hour,
			Says:  "Alertas de preço antigos dos motoristas continuam guardados depois dos 30 dias prometidos.",
			Count: `SELECT count(*) FROM alert_inbox WHERE created_at < now() - interval '33 days'`,
		}, {
			Name: "erased-left", Rule: "B-BR-PR12a", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm alertas de preço guardados.",
			Count: erasedSince + `(
  EXISTS (SELECT 1 FROM alert_rules r WHERE r.account_id = e.account_id AND (NOT r.deleted OR r.payload <> '{}'))
  OR EXISTS (SELECT 1 FROM alert_inbox i WHERE i.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM alert_operations o WHERE o.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM alert_push_tokens k WHERE k.account_id = e.account_id))`,
		}},
	}
}

func cloudContract() Contract {
	return Contract{
		Module: "cloud", Label: "Cópia na nuvem",
		Paths: []string{"/v1/cloud"},
		Checks: []Check{{
			Name: "erased-left", Rule: "B-BR-PR12a", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm dados guardados na cópia da nuvem.",
			Count: erasedSince + `(
  EXISTS (SELECT 1 FROM cloud_snapshots s WHERE s.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM cloud_records r WHERE r.account_id = e.account_id AND NOT r.deleted))`,
		}},
	}
}

func driverContract() Contract {
	return Contract{
		Module: "driver", Label: "Gastos e ganhos do motorista",
		Paths: []string{"/v1/driver", "/v1/ledger"},
		Jobs:  []string{"driver-report-snapshot-cleanup"},
		Checks: []Check{{
			Name: "erased-left", Rule: "B-BR-PR12a", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm abastecimentos e gastos guardados.",
			Count: erasedSince + `(
  EXISTS (SELECT 1 FROM ledger_records r WHERE r.account_id = e.account_id AND NOT r.deleted)
  OR EXISTS (SELECT 1 FROM ledger_operations o WHERE o.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM ledger_gaps g WHERE g.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM ledger_segments s WHERE s.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM ledger_reports p WHERE p.account_id = e.account_id))`,
		}},
	}
}
