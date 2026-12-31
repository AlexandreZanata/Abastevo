package modulehealth

import (
	"fmt"
	"time"
)

// A company table answers no row to a login that has not chosen one company, so
// a count over every company would always say that all is well. The checks below
// read only what is outside of that protection, above all the queue.
func companies() []Contract {
	return []Contract{
		companyAccessContract(),
		{
			Module: "company-people", Label: "Empresas: funcionários e equipes",
			Paths: []string{"/v1/orgs/{org_id}/employees", "/v1/orgs/{org_id}/teams"},
		},
		{
			Module: "company-fleet", Label: "Empresas: frota",
			Paths: []string{"/v1/orgs/{org_id}/fleet", "/v1/orgs/{org_id}/sync/reviews/meter-readings"},
			Jobs:  []string{"org-asset-reservation-outcome"},
		},
		companyTripsContract(),
		{
			Module: "company-fuelings", Label: "Empresas: abastecimentos",
			Paths: []string{
				"/v1/orgs/{org_id}/fuelings", "/v1/orgs/{org_id}/fueling-authorizations", "/v1/orgs/{org_id}/fueling-imports",
				"/v1/orgs/{org_id}/fueling-redemptions", "/v1/orgs/{org_id}/station-agreements", "/v1/orgs/{org_id}/sync/reviews/fuelings",
				"/v1/stations/{station_id}/agreements", "/v1/stations/{station_id}/redemptions",
			},
		},
		{
			Module: "company-finance", Label: "Empresas: despesas e finanças",
			Paths: []string{
				"/v1/orgs/{org_id}/expenses", "/v1/orgs/{org_id}/expense-categories", "/v1/orgs/{org_id}/advances",
				"/v1/orgs/{org_id}/reimbursements", "/v1/orgs/{org_id}/payables", "/v1/orgs/{org_id}/budgets",
				"/v1/orgs/{org_id}/approvals", "/v1/orgs/{org_id}/finance", "/v1/orgs/{org_id}/sync/reviews/expenses",
			},
		},
		{
			Module: "company-documents", Label: "Empresas: documentos",
			Paths: []string{"/v1/orgs/{org_id}/documents", "/v1/orgs/{org_id}/sync/attachments"},
			Jobs:  []string{"org-document-safety"},
		},
		{
			Module: "company-maintenance", Label: "Empresas: manutenção, checklists e ocorrências",
			Paths: []string{"/v1/orgs/{org_id}/maintenance", "/v1/orgs/{org_id}/checklists", "/v1/orgs/{org_id}/incidents"},
		},
		{Module: "company-stock", Label: "Empresas: estoque", Paths: []string{"/v1/orgs/{org_id}/stock"}},
		{Module: "company-routes", Label: "Empresas: rotas", Paths: []string{"/v1/orgs/{org_id}/routes"}},
		companyReportsContract(),
		companyIntegrationsContract(),
		{
			// What the phone sends enters here before any other module sees it.
			Module: "company-sync", Label: "Empresas: envio do celular",
			Paths: []string{"/v1/orgs/{org_id}/sync"},
		},
		stationClaimsContract(),
		{Module: "company-subscriptions", Label: "Empresas: assinaturas", Paths: []string{"/v1/orgs/{org_id}/subscriptions"}},
		{
			// Its journals have their own counts and alert (B-BR-FIS-195).
			Module: "company-fiscal", Label: "Empresas: Fiscal",
			Paths: []string{"/v1/orgs/{org_id}/fiscal", "/v1/fiscal"},
		},
	}
}

// unfinished asks whether a scheduled kind keeps starting and never ends: since
// the last run that ended, the first one that did not is older than the hours.
// With the switch off nothing new comes and nothing waits, so it answers 0. A run
// that hangs stops the next ones of its kind, so one that is live counts at any
// age. The rows come through job_queue_finished_schedule_idx,
// job_queue_live_kind_created_idx and job_queue_claim_idx.
func unfinished(kind string, hours int) string {
	return fmt.Sprintf(`WITH runs AS (
  SELECT created_at, true AS ended, false AS live FROM job_queue
  WHERE kind = '%[1]s' AND status = 'done' AND starts_with(dedupe_key, 'schedule:') AND created_at > now() - interval '%[2]d hours'
  UNION ALL
  SELECT created_at, false, true FROM job_queue WHERE kind = '%[1]s' AND status IN ('queued', 'leased')
  UNION ALL
  SELECT created_at, false, false FROM job_queue
  WHERE kind = '%[1]s' AND status = 'dead' AND created_at > now() - interval '%[2]d hours'
)
SELECT count(*) FROM (
  SELECT 1 FROM runs WHERE NOT ended AND created_at > coalesce((SELECT max(created_at) FROM runs WHERE ended), '-infinity')
  HAVING min(created_at) < now() - interval '%[3]d hours' AND (bool_or(live) OR max(created_at) > now() - interval '2 hours')
) stopped`, kind, hours+3, hours)
}

func companyAccessContract() Contract {
	return Contract{
		Module: "company-access", Label: "Empresas: cadastro e acesso",
		Paths: []string{
			"/v1/org-access", "/v1/orgs/{org_id}/organization", "/v1/orgs/{org_id}/lifecycle", "/v1/orgs/{org_id}/legal-entities",
			"/v1/orgs/{org_id}/units", "/v1/orgs/{org_id}/cost-centres", "/v1/orgs/{org_id}/settings", "/v1/orgs/{org_id}/roles",
			"/v1/orgs/{org_id}/memberships", "/v1/orgs/{org_id}/invitations", "/v1/orgs/{org_id}/ownership-transfer",
			"/v1/orgs/{org_id}/delegations", "/v1/orgs/{org_id}/devices", "/v1/orgs/{org_id}/consolidation",
			"/v1/orgs/{org_id}/support", "/v1/orgs/{org_id}/audit", "/v1/admin/pilots", "/v1/admin/organizations",
		},
		Jobs: []string{"org.lifecycle.close"},
		Checks: []Check{{
			// The daily retention deletes them; company_web_sessions_cleanup_idx.
			Name: "sessions-kept", Rule: "B-BR-EMP-17", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Acessos encerrados do painel das empresas não estão sendo apagados. Ninguém entra com eles, mas esse registro não devia continuar guardado.",
			Count: `SELECT count(*) FROM company_web_sessions WHERE expires_at < now() - interval '7 days'`,
		}},
	}
}

func companyTripsContract() Contract {
	return Contract{
		Module: "company-trips", Label: "Empresas: viagens e rastreamento",
		Paths: []string{
			"/v1/orgs/{org_id}/trips", "/v1/orgs/{org_id}/missions", "/v1/orgs/{org_id}/tracking", "/v1/orgs/{org_id}/sync/reviews/trips",
		},
		Jobs: []string{"org-tracking-process", "org-tracking-retention", "org-tracking-silence"},
		Checks: []Check{{
			Name: "positions-kept", Rule: "BR-GPS-035", Level: Broken, Every: time.Hour,
			Says:  "As posições antigas dos motoristas pararam de ser apagadas. A localização de pessoas está guardada por mais tempo do que foi prometido.",
			Count: unfinished("org-tracking-retention", 12),
		}},
	}
}

func companyReportsContract() Contract {
	return Contract{
		Module: "company-reports", Label: "Empresas: inteligência e relatórios",
		Paths: []string{"/v1/orgs/{org_id}/intelligence", "/v1/orgs/{org_id}/reports", "/v1/reports/verify"},
		Jobs:  []string{"org-finding-detection", "org-finding-escalation", "org-report-schedule"},
		Checks: []Check{{
			Name: "scheduled-reports-stopped", Rule: "B-BR-EMP-859", Level: Degraded, Every: time.Hour,
			Says:  "Os relatórios que as empresas deixaram agendados pararam de sair.",
			Count: unfinished("org-report-schedule", 6),
		}, {
			Name: "findings-stopped", Rule: "B-BR-EMP-661", Level: Degraded, Every: time.Hour,
			Says:  "A busca por abastecimentos e leituras estranhas parou. As empresas deixam de ser avisadas de um possível desvio ou engano.",
			Count: unfinished("org-finding-detection", 12),
		}},
	}
}

func companyIntegrationsContract() Contract {
	return Contract{
		Module: "company-integrations", Label: "Empresas: integrações e exportações",
		Paths: []string{
			"/v1/orgs/{org_id}/integrations", "/v1/orgs/{org_id}/data", "/v1/orgs/{org_id}/reports/exports", "/v1/data/orgs", "/v1/integrations/orgs",
		},
		Jobs: []string{"org-export-build", "org-export-cleanup", "org_connector.fleet_webhook", "org_data_watch"},
		Checks: []Check{{
			// One job deletes each file at its expiry. A death that a person has seen
			// is out: job_queue_live_kind_created_idx and job_queue_claim_idx.
			Name: "expired-files-kept", Rule: "BR-RPT-004", Level: Broken, Every: 15 * time.Minute,
			Says: "Um arquivo exportado por uma empresa passou do prazo e não foi apagado. Dados da empresa continuam guardados sem necessidade.",
			Count: `SELECT (SELECT count(*) FROM job_queue
  WHERE kind = 'org-export-cleanup' AND status IN ('queued', 'leased') AND not_before < now() - interval '3 hours')
+ (SELECT count(*) FROM job_queue j WHERE j.status = 'dead' AND j.kind = 'org-export-cleanup'
  AND NOT EXISTS (SELECT 1 FROM job_dead_acknowledgements a WHERE a.job_id = j.id AND a.lease_token = j.lease_token))`,
		}},
	}
}

func stationClaimsContract() Contract {
	return Contract{
		Module: "station-claims", Label: "Representantes de postos",
		Paths: []string{"/v1/profile/claims", "/v1/stations/{station_id}/claims", "/v1/admin/station-claims", "/v1/admin/station-representations"},
		Checks: []Check{{
			// The sweep runs every minute; claim_proofs_expiry_idx.
			Name: "documents-kept", Rule: "B-BR-BO-38", Level: Broken, Every: 15 * time.Minute,
			Says:  "Um documento pessoal enviado para provar quem cuida de um posto passou do prazo e não foi apagado.",
			Count: `SELECT count(*) FROM claim_proofs WHERE status NOT IN ('expired', 'deleted') AND expires_at < now() - interval '2 hours'`,
		}, {
			// representation_grants_status, profile_claims_open_queue and the primary
			// key of the deletions.
			Name: "outlives-account", Rule: "B-BR-BO-38", Level: Broken, Every: time.Hour,
			Says: "Uma pessoa apagou a conta e continua como representante de um posto, ou com um pedido aberto.",
			Count: `SELECT (SELECT count(*) FROM representation_grants g JOIN account_erasure_requests r ON r.account_id = g.account_id
  WHERE g.status IN ('active', 'suspended') AND (r.completed_at < now() - interval '10 minutes' OR r.requested_at < now() - interval '1 day'))
+ (SELECT count(*) FROM profile_claims c JOIN account_erasure_requests r ON r.account_id = c.account_id
  WHERE c.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review')
    AND (r.completed_at < now() - interval '10 minutes' OR r.requested_at < now() - interval '1 day'))`,
		}, {
			// representation_grants_status and the primary key of the decisions.
			Name: "without-approval", Rule: "B-BR-BO-33", Level: Broken, Every: time.Hour,
			Says: "Um posto mostra um representante que ninguém aprovou.",
			Count: `SELECT count(*) FROM representation_grants g JOIN claim_decisions d ON d.id = g.decision_id
WHERE g.status = 'active' AND (d.decision <> 'approved' OR d.claim_id <> g.claim_id)`,
		}, {
			// An approval of someone who already represents the station adds no second
			// one, so the pair is what must exist; profile_claims_closed_queue.
			Name: "approved-without-access", Rule: "B-BR-BO-33", Level: Degraded, Every: time.Hour,
			Says: "Um pedido para representar um posto foi aprovado, mas a pessoa não recebeu o acesso.",
			Count: `SELECT count(*) FROM profile_claims c
WHERE c.state = 'approved' AND c.updated_at > now() - interval '30 days'
  AND NOT EXISTS (SELECT 1 FROM representation_grants g WHERE g.account_id = c.account_id AND g.station_id = c.station_id)`,
		}, {
			// profile_claims_open_queue.
			Name: "review-forgotten", Rule: "B-BR-BO-30", Level: Degraded, Every: 24 * time.Hour,
			Says: "Uma pessoa pediu para representar um posto e espera resposta há mais de uma semana.",
			Count: `SELECT count(*) FROM profile_claims
WHERE state IN ('checking', 'in_review') AND updated_at < now() - interval '7 days'`,
		}},
	}
}
