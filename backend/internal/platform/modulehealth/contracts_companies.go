package modulehealth

import (
	"fmt"
	"time"
)

// Company tables enforce row-level security by org_id, so checks over private
// company data set EachCompany: true and run batched inside every organization
// (B-BR-MODULE-09). Checks outside RLS watch the job queue and shared state.
func companies() []Contract {
	return []Contract{
		companyAccessContract(),
		companyPeopleContract(),
		companyFleetContract(),
		companyTripsContract(),
		companyFuelingsContract(),
		companyFinanceContract(),
		companyDocumentsContract(),
		companyMaintenanceContract(),
		companyStockContract(),
		companyRoutesContract(),
		companyReportsContract(),
		companyIntegrationsContract(),
		companySyncContract(),
		stationClaimsContract(),
		companySubscriptionsContract(),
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

// ranAfter asks whether a scheduled kind ended a run that started after the moment.
func ranAfter(kind, moment string) string {
	return `SELECT 1 FROM job_queue j WHERE j.kind = '` + kind + `' AND j.status = 'done' AND starts_with(j.dedupe_key, 'schedule:') AND j.created_at > ` + moment
}

// everOwed is the largest amount that a cost e ever left for the payer: the first
// record, each decision about it, and each correction of the fueling behind it.
func everOwed(payer string) string {
	return fmt.Sprintf(`GREATEST(CASE WHEN e.payer = '%[1]s' THEN e.company_centavos ELSE 0 END,
  (SELECT max(v.company_centavos) FROM org_expense_review_entries v WHERE v.org_id = e.org_id AND v.expense_id = e.id AND v.payer = '%[1]s'),
  (SELECT max(v.corrected_paid_centavos) FROM org_fueling_review_entries v WHERE e.payer = '%[1]s' AND v.org_id = e.org_id AND v.fueling_id = e.fueling_id))`, payer)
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
		}, {
			Name: "no-owner", Rule: "BR-IDN-030", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma empresa ativa está sem nenhum responsável (OWNER) ativo.",
			Count: `SELECT count(*) FROM organizations o
WHERE o.has_snapshot AND o.state = 'ACTIVE' AND o.updated_at < now() - interval '1 hour'
  AND NOT EXISTS (
    SELECT 1 FROM org_role_assignments r JOIN org_memberships m ON m.org_id = r.org_id AND m.id = r.membership_id
    WHERE r.org_id = o.org_id AND r.role = 'OWNER' AND r.ended_at IS NULL
      AND (r.valid_to IS NULL OR r.valid_to > now()) AND m.state = 'ACTIVE')`,
		}, {
			Name: "closure-overdue", Rule: "BR-ORG-036", Level: Broken, Every: time.Hour, EachCompany: true,
			Says:  "Um pedido de encerramento de empresa passou do prazo sem concluir.",
			Count: `SELECT count(*) FROM org_closure_requests WHERE state = 'PENDING' AND closes_at < now() - interval '6 hours'`,
		}, {
			// The deletion puts a tombstone in the place of the account in every
			// membership, also the ones that had already ended.
			Name: "erased-member-active", Rule: "BR-IDN-042", Level: Broken, Every: time.Hour, EachCompany: true,
			Says:  "Uma conta já apagada continua ligada a uma empresa.",
			Count: `SELECT count(*) FROM org_memberships m JOIN accounts a ON a.id = m.account_id WHERE a.status = 'deleted'`,
		}},
	}
}

func companyPeopleContract() Contract {
	return Contract{
		Module: "company-people", Label: "Empresas: funcionários e equipes",
		Paths: []string{"/v1/orgs/{org_id}/employees", "/v1/orgs/{org_id}/teams"},
		Checks: []Check{{
			Name: "terminated-still-linked", Rule: "BR-IDN-036", Level: Degraded, Every: 24 * time.Hour, EachCompany: true,
			Says: "Um funcionário desligado continua ligado a uma equipe ou com acesso ativo na empresa.",
			Count: `SELECT (SELECT count(*) FROM org_team_links l JOIN org_employee_identities e ON e.org_id = l.org_id AND e.id = l.employee_id
  WHERE l.ended_at IS NULL AND e.state = 'TERMINATED')
+ (SELECT count(*) FROM org_memberships m JOIN org_employee_identities e ON e.org_id = m.org_id AND e.id = m.employee_id
  WHERE m.state IN ('ACTIVE', 'SUSPENDED') AND e.state = 'TERMINATED')`,
		}},
	}
}

func companyFleetContract() Contract {
	return Contract{
		Module: "company-fleet", Label: "Empresas: frota",
		Paths: []string{"/v1/orgs/{org_id}/fleet", "/v1/orgs/{org_id}/sync/reviews/meter-readings"},
		Jobs:  []string{"org-asset-reservation-outcome"},
		Checks: []Check{{
			// The job ends a request that nobody confirmed at its start, and a confirmed
			// one after the wait for who did not come. A vehicle that leaves service
			// takes the reservations of the days ahead with it.
			Name: "reservation-overdue", Rule: "BR-FLEET-030", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Uma reserva de veículo já devia ter terminado e continua aberta, ou é de um veículo que saiu de uso.",
			Count: `SELECT count(*) FROM org_asset_reservations r JOIN org_assets a ON a.org_id = r.org_id AND a.id = r.asset_id
WHERE (r.state = 'REQUESTED' AND r.starts_at < now() - interval '6 hours')
   OR (r.state = 'CONFIRMED' AND LEAST(r.starts_at + make_interval(secs => r.no_show_tolerance), r.ends_at) < now() - interval '6 hours')
   OR (r.state IN ('REQUESTED', 'CONFIRMED') AND r.starts_at > now() AND a.state IN ('INACTIVE', 'DISPOSED', 'ARCHIVED'))`,
		}},
	}
}

func companyFuelingsContract() Contract {
	return Contract{
		Module: "company-fuelings", Label: "Empresas: abastecimentos",
		Paths: []string{
			"/v1/orgs/{org_id}/fuelings", "/v1/orgs/{org_id}/fueling-authorizations", "/v1/orgs/{org_id}/fueling-imports",
			"/v1/orgs/{org_id}/fueling-redemptions", "/v1/orgs/{org_id}/station-agreements", "/v1/orgs/{org_id}/sync/reviews/fuelings",
			"/v1/stations/{station_id}/agreements", "/v1/stations/{station_id}/redemptions",
		},
		Checks: []Check{{
			Name: "redemption-mismatch", Rule: "BR-AGREE-002", Level: Degraded, Every: 6 * time.Hour, EachCompany: true,
			Says: "Um abastecimento resgatado não bate com a autorização vinculada.",
			Count: `SELECT count(*) FROM org_fuel_redemptions r JOIN org_fuel_authorizations a ON a.org_id = r.org_id AND a.id = r.authorization_id
WHERE a.state <> 'REDEEMED' OR (a.max_centavos IS NOT NULL AND r.total_centavos > a.max_centavos)
  OR (a.max_quantity_milli IS NOT NULL AND r.quantity_milli > a.max_quantity_milli)`,
		}},
	}
}

func companyFinanceContract() Contract {
	return Contract{
		Module: "company-finance", Label: "Empresas: despesas e finanças",
		Paths: []string{
			"/v1/orgs/{org_id}/expenses", "/v1/orgs/{org_id}/expense-categories", "/v1/orgs/{org_id}/advances",
			"/v1/orgs/{org_id}/reimbursements", "/v1/orgs/{org_id}/payables", "/v1/orgs/{org_id}/budgets",
			"/v1/orgs/{org_id}/approvals", "/v1/orgs/{org_id}/finance", "/v1/orgs/{org_id}/sync/reviews/expenses",
		},
		Checks: []Check{{
			// The view subtracts a settlement that was undone by the reversal of its
			// payment, and an amount that was given back.
			Name: "advances-over-settled", Rule: "B-BR-EMP-771", Level: Broken, Every: time.Hour, EachCompany: true,
			Says:  "Um adiantamento tem acerto ou devolução maior do que o valor entregue.",
			Count: `SELECT count(*) FROM org_advances WHERE open_centavos < 0 OR settled_centavos < 0 OR returned_centavos < 0`,
		}, {
			// A payment follows what the company owed on its day. A correction after it
			// may leave less, so the largest amount that was ever owed is the limit.
			Name: "reimbursements-overpaid", Rule: "B-BR-EMP-667", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Um funcionário recebeu de reembolso mais do que a empresa já deveu a ele por aquela despesa.",
			Count: `SELECT count(*) FROM (
  SELECT expense_id, sum(CASE WHEN kind = 'PAYMENT' THEN amount_centavos ELSE -amount_centavos END) AS paid
  FROM org_reimbursement_entries GROUP BY expense_id
) t JOIN org_expenses e ON e.id = t.expense_id
WHERE t.paid < 0 OR t.paid > ` + everOwed("EMPLOYEE"),
		}, {
			// The same limit, over the costs that the bill joins.
			Name: "payables-overpaid", Rule: "B-BR-EMP-821", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma conta a pagar tem pagamento acima das despesas dela, foi cancelada com dinheiro pago ou perdeu um item.",
			Count: `SELECT count(*) FROM (
  SELECT payable_id, max(line_count) FILTER (WHERE kind = 'RECORDED') AS declared, bool_or(kind = 'CANCELLATION') AS cancelled,
    COALESCE(sum(CASE kind WHEN 'PAYMENT' THEN amount_centavos WHEN 'REVERSAL' THEN -amount_centavos END), 0) AS paid
  FROM org_payable_entries GROUP BY payable_id
) p CROSS JOIN LATERAL (
  SELECT count(*) AS items, COALESCE(sum(` + everOwed("COMPANY") + `), 0) AS owed
  FROM org_payable_lines l JOIN org_expenses e ON e.org_id = l.org_id AND e.id = l.expense_id WHERE l.payable_id = p.payable_id
) l
WHERE p.paid < 0 OR p.paid > l.owed OR (p.cancelled AND p.paid > 0) OR p.declared <> l.items`,
		}},
	}
}

func companyDocumentsContract() Contract {
	return Contract{
		Module: "company-documents", Label: "Empresas: documentos",
		Paths: []string{"/v1/orgs/{org_id}/documents", "/v1/orgs/{org_id}/sync/attachments"},
		Jobs:  []string{"org-document-safety"},
		Checks: []Check{{
			// One job ends each upload within a day. While that job waits, the queue of
			// this module tells it; job_queue_dedupe_key.
			Name: "upload-stuck", Rule: "B-BR-EMP-254", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um documento enviado por uma empresa ficou parado e nenhum trabalho vai conferir ou apagar o arquivo.",
			Count: `SELECT count(*) FROM org_documents d
WHERE d.storage_state IN ('UPLOADING', 'RECEIVED') AND d.created_at < now() - interval '26 hours'
  AND NOT EXISTS (SELECT 1 FROM job_queue j WHERE j.status IN ('queued', 'leased', 'failed') AND j.dedupe_key IN (
    'org-document-safety:check:' || d.org_id || ':' || d.id, 'org-document-safety:expiry:' || d.org_id || ':' || d.id))`,
		}},
	}
}

func companyMaintenanceContract() Contract {
	return Contract{
		Module: "company-maintenance", Label: "Empresas: manutenção, checklists e ocorrências",
		Paths: []string{"/v1/orgs/{org_id}/maintenance", "/v1/orgs/{org_id}/checklists", "/v1/orgs/{org_id}/incidents"},
		Jobs:  []string{"org-maintenance-evaluation"},
		Checks: []Check{{
			Name: "services-stopped", Rule: "BR-MAINT-007", Level: Degraded, Every: time.Hour,
			Says:  "As manutenções preventivas pararam de ser recalculadas. As empresas deixam de ser avisadas de uma manutenção vencida.",
			Count: unfinished("org-maintenance-evaluation", 3),
		}, {
			// Only a refused or cancelled order gives the vehicle back by itself: after a
			// repair a person returns it; org_work_orders_asset_hold.
			Name: "hold-after-close", Rule: "BR-MAINT-034", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says:  "Um veículo continua retido por uma ordem de serviço recusada ou cancelada.",
			Count: `SELECT count(*) FROM org_work_orders WHERE hold_open AND state IN ('REJECTED', 'CANCELLED')`,
		}},
	}
}

func companyStockContract() Contract {
	return Contract{
		Module: "company-stock", Label: "Empresas: estoque",
		Paths: []string{"/v1/orgs/{org_id}/stock"},
		Checks: []Check{{
			// The balance and its movement are written together. This reads the whole
			// history of the tanks, so once a day.
			Name: "tank-balance-mismatch", Rule: "B-BR-EMP-572", Level: Broken, Every: 24 * time.Hour, EachCompany: true,
			Says: "O saldo de um tanque interno não bate com a soma das movimentações registradas.",
			Count: `SELECT count(*) FROM org_fuel_tanks t
WHERE t.quantity_milli <> COALESCE((SELECT sum(m.delta_quantity_milli) FROM org_fuel_tank_movements m WHERE m.org_id = t.org_id AND m.tank_id = t.id), 0)`,
		}},
	}
}

func companyRoutesContract() Contract {
	return Contract{
		Module: "company-routes", Label: "Empresas: rotas",
		Paths: []string{"/v1/orgs/{org_id}/routes"},
		Checks: []Check{{
			Name: "plan-owner-missing", Rule: "BR-ROUTE-001", Level: Degraded, Every: 24 * time.Hour, EachCompany: true,
			Says: "Um plano de rota aponta para uma viagem, missão ou cálculo inexistente.",
			Count: `SELECT count(*) FROM org_route_plans p
WHERE (p.owner_kind = 'MISSION' AND NOT EXISTS (SELECT 1 FROM org_trip_missions m WHERE m.org_id = p.org_id AND m.id = p.owner_id))
   OR (p.owner_kind = 'TRIP' AND NOT EXISTS (SELECT 1 FROM org_trips t WHERE t.org_id = p.org_id AND t.id = p.owner_id))
   OR (p.planned_distance_source = 'ENGINE' AND (p.computation_id IS NULL
     OR NOT EXISTS (SELECT 1 FROM org_route_computations c WHERE c.org_id = p.org_id AND c.id = p.computation_id)))`,
		}},
	}
}

func companySyncContract() Contract {
	return Contract{
		// What the phone sends enters here before any other module sees it. A review that
		// nobody answered in time stays listed for the company, so no check counts it.
		Module: "company-sync", Label: "Empresas: envio do celular",
		Paths: []string{"/v1/orgs/{org_id}/sync"},
	}
}

func companySubscriptionsContract() Contract {
	return Contract{
		Module: "company-subscriptions", Label: "Empresas: assinaturas",
		// An active subscription whose time is over is the normal end of one that was not
		// renewed: the access follows the period, so no check counts it.
		Paths: []string{"/v1/orgs/{org_id}/subscriptions"},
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
		}, {
			// What the hourly job deletes, and two days for it. The same legal holds as
			// heldTrip (B-BR-EMP-650); a hold that ended or a time that became shorter
			// waits for the next runs. It reads every finished trip, so once a day.
			Name: "positions-past-retention", Rule: "BR-GPS-035", Level: Broken, Every: 24 * time.Hour, EachCompany: true,
			Says: "Posições de motoristas passaram do prazo prometido e não foram apagadas.",
			Count: `SELECT (SELECT count(*) FROM org_tracking_live_positions WHERE expires_at < now() - interval '6 hours')
+ (SELECT count(*) FROM org_tracking_sessions s JOIN org_trips t ON t.org_id = s.org_id AND t.id = s.trip_id
  CROSS JOIN LATERAL (SELECT COALESCE(
    (SELECT f.occurred_at FROM org_trip_finishes f WHERE f.org_id = s.org_id AND f.trip_id = s.trip_id),
    (SELECT c.occurred_at FROM org_trip_transitions c WHERE c.org_id = s.org_id AND c.trip_id = s.trip_id AND c.command = 'CANCEL' LIMIT 1)
  ) AS at) ended
  WHERE ended.at < now() - make_interval(days => COALESCE((SELECT raw_retention_days FROM org_tracking_settings WHERE org_id = s.org_id), 90) + 2)
    AND NOT EXISTS (SELECT 1 FROM org_tracking_settings c WHERE c.org_id = s.org_id AND c.updated_at > now() - interval '6 hours')
    AND NOT EXISTS (SELECT 1 FROM org_retention_and_holds h
      WHERE h.org_id = s.org_id AND h.record_kind = 'LEGAL_HOLD'
        AND (h.target_id IN (s.trip_id, t.asset_id) OR h.target_id IS NULL AND h.category IN ('TRIPS', 'TRACKING', 'LOCATION'))
        AND (h.created_at > now() - interval '6 hours' OR h.hold_active AND NOT EXISTS (SELECT 1 FROM org_retention_and_holds r
          WHERE r.org_id = h.org_id AND r.record_kind = 'LEGAL_HOLD' AND r.category = h.category AND r.target_id IS NOT DISTINCT FROM h.target_id
            AND NOT r.hold_active AND (r.created_at, r.id) > (h.created_at, h.id))))
    AND EXISTS (SELECT 1 FROM org_tracking_segments g WHERE g.org_id = s.org_id AND g.session_id = s.id))`,
		}},
	}
}

func companyReportsContract() Contract {
	return Contract{
		Module: "company-reports", Label: "Empresas: inteligência e relatórios",
		Paths: []string{"/v1/orgs/{org_id}/intelligence", "/v1/orgs/{org_id}/reports", "/v1/reports/verify"},
		Jobs:  []string{"org-finding-detection", "org-finding-escalation", "org-asset-tenure-end", "org-report-schedule"},
		Checks: []Check{{
			Name: "scheduled-reports-stopped", Rule: "B-BR-EMP-859", Level: Degraded, Every: time.Hour,
			Says:  "Os relatórios que as empresas deixaram agendados pararam de sair.",
			Count: unfinished("org-report-schedule", 6),
		}, {
			Name: "findings-stopped", Rule: "B-BR-EMP-661", Level: Degraded, Every: time.Hour,
			Says:  "A busca por abastecimentos e leituras estranhas parou. As empresas deixam de ser avisadas de um possível desvio ou engano.",
			Count: unfinished("org-finding-detection", 12),
		}, {
			Name: "finding-escalation-stopped", Rule: "B-BR-EMP-851", Level: Degraded, Every: time.Hour,
			Says:  "O aviso diário de achados sem responsável parou.",
			Count: unfinished("org-finding-escalation", 30),
		}, {
			Name: "tenure-ends-stopped", Rule: "B-BR-EMP-684", Level: Degraded, Every: time.Hour,
			Says:  "O aviso diário de término previsto de locação ou empréstimo de veículo parou.",
			Count: unfinished("org-asset-tenure-end", 30),
		}, {
			// The job that ran after the file ended closes it, in an active company;
			// org_report_schedule_runs_waiting_idx, job_queue_finished_schedule_idx.
			Name: "schedule-run-stuck", Rule: "B-BR-EMP-860", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um relatório agendado cujo arquivo já terminou continua marcado como aguardando.",
			Count: `SELECT count(*) FROM org_report_schedule_runs r
JOIN org_export_jobs f ON f.org_id = r.org_id AND f.id = r.export_job_id
JOIN organizations o ON o.org_id = r.org_id AND o.state = 'ACTIVE' AND o.updated_at < now() - interval '6 hours'
WHERE r.state = 'REQUESTED' AND f.state IN ('READY', 'FAILED', 'EXPIRED') AND f.updated_at < now() - interval '6 hours'
  AND EXISTS (` + ranAfter("org-report-schedule", "GREATEST(f.updated_at, o.updated_at)") + `)`,
		}, {
			// The daily job visits the active companies and marks nothing where nobody can
			// be told (B-BR-EMP-852); org_findings_overdue_idx, job_queue_finished_schedule_idx.
			Name: "findings-overdue-unescalated", Rule: "B-BR-EMP-851", Level: Degraded, Every: 6 * time.Hour, EachCompany: true,
			Says: "Um achado aberto sem responsável passou dos 15 dias e os administradores não foram avisados.",
			Count: `SELECT count(*) FROM org_findings f
JOIN organizations o ON o.org_id = f.org_id AND o.state = 'ACTIVE' AND o.updated_at < now() - interval '2 days'
WHERE f.state = 'OPEN' AND f.assigned_membership_id IS NULL AND f.escalated_at IS NULL
  AND f.created_at < now() - interval '17 days' AND f.updated_at < now() - interval '2 days'
  AND EXISTS (SELECT 1 FROM org_role_assignments r JOIN org_memberships m ON m.org_id = r.org_id AND m.id = r.membership_id AND m.state = 'ACTIVE'
    JOIN accounts a ON a.id = m.account_id AND a.status = 'active'
    WHERE r.org_id = f.org_id AND r.role IN ('OWNER', 'ADMIN') AND r.scope_type = 'ORG' AND r.ended_at IS NULL
      AND r.valid_from < now() - interval '2 days' AND (r.valid_to IS NULL OR r.valid_to > now()))
  AND EXISTS (` + ranAfter("org-finding-escalation", "GREATEST(f.updated_at, f.created_at + interval '15 days', o.updated_at)") + `)`,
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
		}, {
			// The job of the check above, seen from the file: it also finds the one that lost
			// its job, and what a failed export left behind.
			Name: "expired-exports-retained", Rule: "BR-RPT-004", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Um arquivo exportado por uma empresa passou do prazo e continua guardado.",
			Count: `SELECT count(*) FROM org_export_jobs
WHERE object_sha256 IS NOT NULL AND object_deleted_at IS NULL AND COALESCE(expires_at, failed_at) < now() - interval '3 hours'`,
		}, {
			Name: "webhooks-stuck", Rule: "docs/enterprise/modules/imports-notifications-integrations.md", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um aviso externo (webhook) continua pendente mesmo depois de o trabalho terminar ou falhar.",
			Count: `SELECT count(*) FROM org_webhook_deliveries d JOIN job_queue j ON j.id = d.job_id
WHERE d.outcome IN ('PENDING', 'RETRY') AND j.status IN ('done', 'dead') AND j.created_at < now() - interval '1 hour'
  AND NOT EXISTS (SELECT 1 FROM job_dead_acknowledgements a WHERE a.job_id = j.id AND a.lease_token = j.lease_token)`,
		}, {
			Name: "notices-undispatched", Rule: "B-BR-EMP-216", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says:  "Avisos internos de uma empresa ficaram mais de uma hora sem despacho.",
			Count: `SELECT count(*) FROM org_notification_requests WHERE dispatched_at IS NULL AND created_at < now() - interval '1 hour'`,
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
