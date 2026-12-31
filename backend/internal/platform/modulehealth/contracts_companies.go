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
		}, {
			Name: "no-owner", Rule: "B-BR-EMP-02", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma empresa ativa está sem nenhum responsável (OWNER) ativo.",
			Count: `SELECT count(*) FROM organizations o
WHERE o.has_snapshot AND o.state = 'ACTIVE' AND o.updated_at < now() - interval '1 hour'
  AND NOT EXISTS (
    SELECT 1 FROM org_role_assignments r JOIN org_memberships m ON m.org_id = r.org_id AND m.id = r.membership_id
    WHERE r.org_id = o.org_id AND r.role = 'OWNER' AND r.ended_at IS NULL
      AND (r.valid_to IS NULL OR r.valid_to > now()) AND m.state = 'ACTIVE')`,
		}, {
			Name: "closure-overdue", Rule: "B-BR-EMP-640", Level: Broken, Every: time.Hour, EachCompany: true,
			Says:  "Um pedido de encerramento de empresa passou do prazo sem concluir.",
			Count: `SELECT count(*) FROM org_closure_requests WHERE state = 'PENDING' AND closes_at < now() - interval '6 hours'`,
		}, {
			Name: "erased-member-active", Rule: "B-BR-EMP-16", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma conta já apagada continua como membro ativo ou delegada dentro de uma empresa.",
			Count: `SELECT (SELECT count(*) FROM org_memberships m JOIN accounts a ON a.id = m.account_id
  WHERE m.state IN ('ACTIVE', 'SUSPENDED') AND a.status = 'deleted')
+ (SELECT count(*) FROM org_delegations d JOIN org_memberships m ON m.org_id = d.org_id AND m.id = d.delegate_membership_id
  JOIN accounts a ON a.id = m.account_id
  WHERE d.ended_at IS NULL AND d.valid_to > now() AND a.status = 'deleted')`,
		}},
	}
}

func companyPeopleContract() Contract {
	return Contract{
		Module: "company-people", Label: "Empresas: funcionários e equipes",
		Paths: []string{"/v1/orgs/{org_id}/employees", "/v1/orgs/{org_id}/teams"},
		Checks: []Check{{
			Name: "terminated-still-linked", Rule: "B-BR-EMP-05", Level: Degraded, Every: 24 * time.Hour, EachCompany: true,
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
			Name: "reservation-overdue", Rule: "B-BR-EMP-145", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Uma reserva de veículo passou do prazo ou aponta para um veículo baixado.",
			Count: `SELECT count(*) FROM org_asset_reservations r JOIN org_assets a ON a.org_id = r.org_id AND a.id = r.asset_id
WHERE r.state IN ('REQUESTED', 'CONFIRMED') AND (r.ends_at < now() - interval '6 hours' OR a.state IN ('DISPOSED', 'ARCHIVED'))`,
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
			Name: "redemption-mismatch", Rule: "B-BR-EMP-740", Level: Degraded, Every: time.Hour, EachCompany: true,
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
			Name: "advances-over-settled", Rule: "B-BR-EMP-560", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Um adiantamento tem acerto ou devolução maior do que o valor entregue.",
			Count: `SELECT count(*) FROM (
  SELECT e.advance_id,
    COALESCE(sum(CASE WHEN e.kind = 'GIVEN' THEN e.amount_centavos ELSE 0 END), 0) AS given,
    COALESCE(sum(CASE
      WHEN e.kind IN ('SETTLEMENT', 'RETURN') THEN e.amount_centavos
      WHEN e.kind = 'REVERSAL' AND orig.kind IN ('SETTLEMENT', 'RETURN') THEN -e.amount_centavos
      ELSE 0 END), 0) AS settled
  FROM org_advance_entries e
  LEFT JOIN org_advance_entries orig ON orig.org_id = e.org_id AND orig.id = e.reversed_id
  GROUP BY e.advance_id
) a WHERE a.settled < 0 OR a.settled > a.given`,
		}, {
			// e.paid_centavos is the receipt upper bound so post-payment amendments never false-alarm.
			Name: "reimbursements-overpaid", Rule: "B-BR-EMP-540", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma despesa de funcionário recebeu reembolso maior do que o valor pago ou não pertencia ao funcionário.",
			Count: `SELECT count(*) FROM (
  SELECT r.expense_id,
    COALESCE(sum(CASE WHEN r.kind = 'PAYMENT' THEN r.amount_centavos ELSE -r.amount_centavos END), 0) AS paid
  FROM org_reimbursement_entries r GROUP BY r.expense_id
) t JOIN org_expenses e ON e.id = t.expense_id
WHERE t.paid < 0 OR t.paid > e.paid_centavos OR e.payer <> 'EMPLOYEE'`,
		}, {
			// e.paid_centavos is the receipt upper bound so post-payment amendments never false-alarm.
			Name: "payables-overpaid", Rule: "B-BR-EMP-570", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma conta a pagar tem pagamento acima das despesas vinculadas, saldo negativo ou divergência na contagem de itens.",
			Count: `SELECT count(*) FROM (
  SELECT p.payable_id,
    max(p.line_count) FILTER (WHERE p.kind = 'RECORDED') AS declared_lines,
    bool_or(p.kind = 'CANCELLATION') AS cancelled,
    COALESCE(sum(CASE
      WHEN p.kind = 'PAYMENT' THEN p.amount_centavos
      WHEN p.kind = 'REVERSAL' THEN -p.amount_centavos
      ELSE 0 END), 0) AS paid
  FROM org_payable_entries p GROUP BY p.payable_id
) s
LEFT JOIN LATERAL (
  SELECT count(*) AS actual_lines, COALESCE(sum(e.paid_centavos), 0) AS total_centavos
  FROM org_payable_lines l JOIN org_expenses e ON e.org_id = l.org_id AND e.id = l.expense_id
  WHERE l.payable_id = s.payable_id
) l ON true
WHERE s.paid < 0 OR s.paid > l.total_centavos OR (s.cancelled AND s.paid > 0)
  OR (s.declared_lines IS NOT NULL AND s.declared_lines <> l.actual_lines)`,
		}},
	}
}

func companyDocumentsContract() Contract {
	return Contract{
		Module: "company-documents", Label: "Empresas: documentos",
		Paths: []string{"/v1/orgs/{org_id}/documents", "/v1/orgs/{org_id}/sync/attachments"},
		Jobs:  []string{"org-document-safety"},
		Checks: []Check{{
			Name: "upload-stuck", Rule: "EMP-DOC-008", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um documento enviado por uma empresa ficou parado na conferência de segurança.",
			Count: `SELECT count(*) FROM org_documents d
WHERE d.storage_state IN ('UPLOADING', 'RECEIVED') AND d.created_at < now() - interval '26 hours'
  AND EXISTS (SELECT 1 FROM job_queue j WHERE j.kind = 'org-document-safety' AND j.status = 'done' AND j.created_at > now() - interval '48 hours')`,
		}},
	}
}

func companyMaintenanceContract() Contract {
	return Contract{
		Module: "company-maintenance", Label: "Empresas: manutenção, checklists e ocorrências",
		Paths: []string{"/v1/orgs/{org_id}/maintenance", "/v1/orgs/{org_id}/checklists", "/v1/orgs/{org_id}/incidents"},
		Checks: []Check{{
			// Uses partial index org_work_orders_asset_hold.
			Name: "hold-after-close", Rule: "B-BR-EMP-430", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says:  "Um veículo continua marcado como retido por uma ordem de serviço já encerrada.",
			Count: `SELECT count(*) FROM org_work_orders WHERE hold_open AND state IN ('COMPLETED', 'CLOSED', 'REJECTED', 'CANCELLED')`,
		}},
	}
}

func companyStockContract() Contract {
	return Contract{
		Module: "company-stock", Label: "Empresas: estoque",
		Paths: []string{"/v1/orgs/{org_id}/stock"},
		Checks: []Check{{
			Name: "tank-balance-mismatch", Rule: "EMP-STOCK-002", Level: Broken, Every: time.Hour, EachCompany: true,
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
			Name: "plan-owner-missing", Rule: "EMP-ROUTE-002", Level: Degraded, Every: 24 * time.Hour, EachCompany: true,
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
		// What the phone sends enters here before any other module sees it.
		Module: "company-sync", Label: "Empresas: envio do celular",
		Paths: []string{"/v1/orgs/{org_id}/sync"},
		Checks: []Check{{
			Name: "reviews-expired-open", Rule: "B-BR-EMP-160", Level: Degraded, Every: 24 * time.Hour, EachCompany: true,
			Says: "Um envio do celular passou do prazo de revisão sem resolução registrada.",
			Count: `SELECT count(*) FROM org_sync_review_items i
JOIN org_sync_operations o ON o.org_id = i.org_id AND o.operation_id = i.operation_id
WHERE o.claimed_at + make_interval(days => i.expiry_days) < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM org_sync_review_resolutions r WHERE r.org_id = i.org_id AND r.review_item_id = i.id)`,
		}},
	}
}

func companySubscriptionsContract() Contract {
	return Contract{
		Module: "company-subscriptions", Label: "Empresas: assinaturas",
		Paths: []string{"/v1/orgs/{org_id}/subscriptions"},
		Checks: []Check{{
			Name: "subscription-past-term", Rule: "B-BR-EMP-610", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Uma assinatura empresarial segue ativa depois do fim do prazo contratado.",
			Count: `SELECT count(*) FROM (
  SELECT DISTINCT ON (subscription_id) state, term_end
  FROM org_billing_subscription_events
  ORDER BY subscription_id, revision DESC
) s WHERE s.state = 'ACTIVE' AND s.term_end IS NOT NULL AND s.term_end < now() - interval '3 days'`,
		}},
	}
}

func companyTripsContract() Contract {
	return Contract{
		Module: "company-trips", Label: "Empresas: viagens e rastreamento",
		Paths: []string{
			"/v1/orgs/{org_id}/trips", "/v1/orgs/{org_id}/missions", "/v1/orgs/{org_id}/tracking", "/v1/orgs/{org_id}/sync/reviews/trips",
		},
		Jobs: []string{"org-tracking-process", "org-tracking-retention"},
		Checks: []Check{{
			Name: "positions-kept", Rule: "BR-GPS-035", Level: Broken, Every: time.Hour,
			Says:  "As posições antigas dos motoristas pararam de ser apagadas. A localização de pessoas está guardada por mais tempo do que foi prometido.",
			Count: unfinished("org-tracking-retention", 12),
		}, {
			Name: "positions-past-retention", Rule: "BR-GPS-035", Level: Broken, Every: time.Hour, EachCompany: true,
			Says: "Posições de localização ou segmentos brutos passaram do prazo de retenção sem serem apagados.",
			Count: `SELECT (SELECT count(*) FROM org_tracking_live_positions WHERE expires_at < now() - interval '6 hours')
+ (SELECT count(*) FROM org_tracking_sessions s
  JOIN LATERAL (SELECT COALESCE(
    (SELECT f.occurred_at FROM org_trip_finishes f WHERE f.org_id = s.org_id AND f.trip_id = s.trip_id),
    (SELECT tr.occurred_at FROM org_trip_transitions tr WHERE tr.org_id = s.org_id AND tr.trip_id = s.trip_id AND tr.command = 'CANCEL' LIMIT 1)
  ) AS ended_at) end_ref ON end_ref.ended_at IS NOT NULL
  WHERE end_ref.ended_at < now() - make_interval(days => COALESCE((SELECT raw_retention_days FROM org_tracking_settings LIMIT 1), 90) + 2)
    AND NOT EXISTS (SELECT 1 FROM org_retention_and_holds h WHERE h.org_id = s.org_id AND h.record_kind = 'LEGAL_HOLD' AND h.hold_active AND (h.target_id IS NULL OR h.target_id = s.trip_id))
    AND EXISTS (SELECT 1 FROM org_tracking_segments g WHERE g.org_id = s.org_id AND g.session_id = s.id))`,
		}},
	}
}

func companyReportsContract() Contract {
	return Contract{
		Module: "company-reports", Label: "Empresas: inteligência e relatórios",
		Paths: []string{"/v1/orgs/{org_id}/intelligence", "/v1/orgs/{org_id}/reports"},
		Jobs:  []string{"org-finding-detection", "org-finding-escalation", "org-report-schedule"},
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
			// Uses partial index org_report_schedule_runs_waiting_idx.
			Name: "schedule-run-stuck", Rule: "B-BR-EMP-859", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um relatório agendado cujo arquivo já terminou continua marcado como aguardando.",
			Count: `SELECT count(*) FROM org_report_schedule_runs r
JOIN org_export_jobs j ON j.org_id = r.org_id AND j.id = r.export_job_id
WHERE r.state = 'REQUESTED' AND r.created_at < now() - interval '6 hours' AND j.state IN ('READY', 'FAILED', 'EXPIRED')`,
		}, {
			// Uses partial index org_findings_overdue_idx. escalationAge is 15 days.
			Name: "findings-overdue-unescalated", Rule: "B-BR-EMP-851", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um achado aberto sem responsável passou dos 15 dias sem ser escalado aos administradores.",
			Count: `SELECT count(*) FROM org_findings f
WHERE f.state = 'OPEN' AND f.assigned_membership_id IS NULL AND f.escalated_at IS NULL
  AND f.created_at < now() - interval '17 days'
  AND EXISTS (SELECT 1 FROM job_queue j WHERE j.kind = 'org-finding-escalation' AND j.status = 'done' AND j.created_at > now() - interval '48 hours')`,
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
			Name: "expired-exports-retained", Rule: "BR-RPT-004", Level: Broken, Every: 15 * time.Minute, EachCompany: true,
			Says:  "Uma exportação expirada ainda aparece como pronta ou com arquivo não apagado.",
			Count: `SELECT count(*) FROM org_export_jobs WHERE expires_at < now() - interval '3 hours' AND (state = 'READY' OR (object_bytes IS NOT NULL AND object_deleted_at IS NULL))`,
		}, {
			Name: "webhooks-stuck", Rule: "B-BR-EMP-780", Level: Degraded, Every: time.Hour, EachCompany: true,
			Says: "Um aviso externo (webhook) continua pendente mesmo depois de o trabalho terminar ou falhar.",
			Count: `SELECT count(*) FROM org_webhook_deliveries d JOIN job_queue j ON j.id = d.job_id
WHERE d.outcome IN ('PENDING', 'RETRY') AND j.status IN ('done', 'dead') AND j.created_at < now() - interval '1 hour'`,
		}, {
			Name: "notices-undispatched", Rule: "B-BR-EMP-240", Level: Degraded, Every: time.Hour, EachCompany: true,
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
