package modulehealth

import "time"

func prices() []Contract {
	return []Contract{
		pricesContract(), stationsContract(), qualityContract(), chargingContract(), mapContract(), sourcesContract(), usageContract(), marketProContract(),
		{
			// The data comes inside the program, so there is no stored fact to ask.
			Module: "road-costs", Label: "Custos de estrada",
			Paths:  []string{"/v1/road-costs"},
			Probes: []Probe{{Path: "/v1/road-costs/operators"}, {Path: "/v1/road-costs/cities"}},
		},
		{
			Module: "market", Label: "Mercado: frota das cidades",
			Paths:  []string{"/v1/market"},
			Probes: []Probe{{Path: "/v1/market/fleet/BR"}},
		},
	}
}

func pricesContract() Contract {
	return Contract{
		Module: "prices", Label: "Preços da ANP",
		Paths: []string{"/v1/prices", "/v1/public", "/v1/stations/{station_id}/prices", "/v1/stations/{station_id}/official-prices"},
		Jobs:  []string{"anp-discovery", "anp-import", "anp-history-plan", "anp-history-import", "official-comparison-refresh"},
		Checks: []Check{{
			// A week has up to eleven days when the next one arrives, and Christmas adds
			// nine. One row for each week, so the table is read whole here and below.
			Name: "survey-old", Rule: "B-BR-HEALTH-03", Level: Broken, Every: time.Hour,
			Says: "Os preços da ANP no aplicativo são de mais de três semanas atrás, porque nenhuma semana nova chegou.",
			Last: `SELECT max(survey_end)::timestamp AT TIME ZONE 'America/Sao_Paulo' FROM official_current_revisions`, Limit: 24 * 24 * time.Hour,
		}, {
			Name: "week-hidden", Rule: "B-BR-SOURCE-05", Level: Broken, Every: time.Hour,
			Says: "Uma semana de preços da ANP que devia aparecer está escondida. Faltam preços no aplicativo e no site.",
			Count: `SELECT count(*) FROM official_current_revisions c JOIN official_revisions r ON r.id = c.revision_id
WHERE r.status <> 'published'`,
		}, {
			// The averages are written with the week; official_city_week_sources_pkey.
			Name: "averages-missing", Rule: "B-BR-HIST-02", Level: Degraded, Every: time.Hour,
			Says: "Uma das últimas semanas de preços entrou sem as médias das cidades. O histórico das cidades fica com um buraco.",
			Count: `SELECT count(*) FROM official_current_revisions c
WHERE c.survey_end > (now() - interval '42 days')::date AND c.switched_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM official_city_week_sources s WHERE s.revision_id = c.revision_id)`,
		}, {
			// Every row carries the newest week, so a healthy table answers at its first
			// row, and one week is enough to fill it. There is no index by revision: once a day.
			Name: "comparison-old", Rule: "B-BR-HIST-07", Level: Degraded, Every: 24 * time.Hour,
			Says: "A comparação de preços dos postos sumiu ou ainda usa uma semana antiga, mesmo com uma semana nova no ar há mais de um dia.",
			Count: `WITH newest AS (
  SELECT revision_id, switched_at FROM official_current_revisions ORDER BY survey_start DESC, survey_end DESC LIMIT 1
)
SELECT count(*) FROM newest n
WHERE n.switched_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM official_price_comparisons k JOIN official_current_revisions c ON c.revision_id = k.revision_id
    WHERE c.survey_start = (SELECT max(survey_start) FROM official_current_revisions))`,
		}},
		Probes: []Probe{{
			Path: "/v1/prices/ranking?source=ANP_WEEKLY&fuel=GASOLINE_REGULAR&unit=L&geography=MUNICIPALITY&uf=SP&ibge_code=3550308" +
				"&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC&limit=1",
		}, {
			// The short answer that assistants cite (B-BR-AGENT-01), and its contract.
			Path: "/v1/public/fuel-prices?fuel=gasolina-comum",
		}, {
			Path: "/v1/public/openapi.json",
		}},
	}
}

func stationsContract() Contract {
	return Contract{
		Module: "stations", Label: "Postos",
		Paths: []string{"/v1/stations"},
		Jobs:  []string{"geocode-station", "registry-reconcile", "registry-discover", "suggestion-verify", "station-facts-reproject"},
		Checks: []Check{{
			// station_corrections_queue_idx.
			Name: "corrections-waiting", Rule: "B-BR-COR-05", Level: Degraded, Every: 24 * time.Hour,
			Says: "Motoristas enviaram correções de postos há mais de 45 dias e ninguém decidiu.",
			Count: `SELECT count(*) FROM station_corrections c JOIN accounts a ON a.id = c.account_id AND a.status = 'active'
WHERE c.status IN ('pending', 'auto_verified') AND c.created_at < now() - interval '45 days'`,
		}, {
			// The job of every hour accepts what the official list confirms. Nobody can
			// decide the others yet, so they do not count. The suggestions are few;
			// registry_assertions_replay_unique.
			Name: "suggestion-forgotten", Rule: "BUC-D04", Level: Degraded, Every: 24 * time.Hour,
			Says: "Postos sugeridos por motoristas já constam na lista oficial da ANP e mesmo assim não entraram no aplicativo.",
			Count: `SELECT count(*) FROM station_suggestions s JOIN accounts a ON a.id = s.account_id AND a.status = 'active'
JOIN LATERAL (SELECT o.municipality_code, o.state, r.finished_at FROM registry_assertions o JOIN registry_source_runs r ON r.id = o.run_id
  WHERE o.source IN ('registry-csv', 'registry-api') AND o.source_key = s.proposal->>'CNPJ' AND r.state = 'complete'
  ORDER BY r.finished_at DESC NULLS LAST, r.started_at DESC LIMIT 1) official ON official.finished_at < now() - interval '2 days'
WHERE s.state = 'pending' AND s.created_at < now() - interval '2 days' AND coalesce(s.proposal->>'kind', '') = ''
  AND official.municipality_code = s.proposal->>'MunicipalityCode' AND official.state = upper(s.proposal->>'State')`,
		}, {
			// The rule is on the server since 28 December 2026: what an earlier deletion
			// left is a decision of the owner. The indexes by account.
			Name: "erased-left", Rule: "B-BR-COR-07", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda aparecem ligadas às correções e aos postos que sugeriram.",
			Count: `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour' AND e.requested_at >= timestamptz '2026-12-29 00:00:00+00' AND (
  EXISTS (SELECT 1 FROM station_corrections c WHERE c.account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM station_suggestions s WHERE s.account_id = e.account_id))`,
		}},
		Probes: []Probe{
			{Path: "/v1/stations?state=SP&municipality_code=3550308&limit=1"},
			{Path: "/v1/stations/nearby?lat=-23.55&lon=-46.63&radius_m=3000&limit=1"},
		},
	}
}

func qualityContract() Contract {
	return Contract{
		Module: "quality", Label: "Qualidade do combustível e fiscalização",
		Paths: []string{"/v1/quality"},
		Jobs: []string{
			"quality-import", "quality-discovery", "quality-revalidate", "quality-recompute",
			"quality-sanctions-import", "quality-sanctions-discovery", "quality-enforcement-import", "quality-enforcement-discovery",
			"quality-report-review", "quality-report-reviewed",
		},
		Checks: []Check{{
			// One row for each kind of data.
			Name: "edition-hidden", Rule: "B-BR-FQ-05", Level: Broken, Every: time.Hour,
			Says: "Os dados de qualidade ou de multas da ANP que deviam aparecer foram retirados. A tela de qualidade fica vazia ou errada.",
			Count: `SELECT count(*) FROM quality_current_revisions c JOIN quality_revisions r ON r.id = c.revision_id
WHERE r.status <> 'published'`,
		}, {
			// A report from before the reviews has a target without a revision; the
			// unique index of the targets.
			Name: "report-unseen", Rule: "B-BR-FQ-15", Level: Broken, Every: time.Hour,
			Says: "Um relato de combustível ruim não chegou a quem decide. O motorista espera uma resposta que não virá.",
			Count: `SELECT count(*) FROM quality_reports r
WHERE r.status = 'PENDING_REVIEW' AND r.updated_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM quality_report_review_targets t
    WHERE t.report_id = r.id AND (t.report_revision = r.revision OR t.report_revision IS NULL))`,
		}},
		Probes: []Probe{{Path: "/v1/quality/revisions?stream=pmqc-assay-v1&limit=1"}},
	}
}

func chargingContract() Contract {
	return Contract{
		Module: "charging", Label: "Pontos de recarga",
		Paths: []string{"/v1/charging"},
		Checks: []Check{{
			// One row. A stop made by a person is marked as held.
			Name: "catalogue-empty", Rule: "B-BR-EV-06", Level: Broken, Every: time.Hour,
			Says: "A lista nacional de pontos de recarga sumiu. Quem tem carro elétrico não encontra onde recarregar.",
			Count: `SELECT count(*) FROM charging_catalog_current c
WHERE NOT c.held AND EXISTS (SELECT 1 FROM charging_catalog_activations)
  AND (c.batch_id IS NULL OR NOT EXISTS (SELECT 1 FROM charging_places p WHERE p.batch_id = c.batch_id))`,
		}, {
			// A closed case leaves after its own time, and a later change of the price keeps
			// the old text, so only new texts of the last week are asked; moderation_cases_target_idx.
			Name: "note-unseen", Rule: "B-BR-EV-13", Level: Degraded, Every: 24 * time.Hour,
			Says: "Um texto sobre um ponto de recarga não chegou a quem aprova. O motorista espera e o texto nunca aparece.",
			Count: `SELECT count(*) FROM charging_observations o
WHERE o.updated_at BETWEEN now() - interval '7 days' AND now() - interval '1 hour'
  AND o.revision = 1 AND NOT o.deleted AND o.hidden_at IS NULL AND o.note ~ '\S' AND o.note_approved_revision IS DISTINCT FROM o.revision
  AND NOT EXISTS (SELECT 1 FROM moderation_cases m WHERE m.target_type = 'CHARGING_OBSERVATION' AND m.target_id = o.id::text)`,
		}},
		// The reads of the catalogue answer 503 while a person holds it.
		Probes: []Probe{{Path: "/v1/charging/observations/history?place_id=00000000-0000-4000-8000-000000000000&limit=1"}},
	}
}

func mapContract() Contract {
	return Contract{
		Module: "map", Label: "Mapa",
		Paths: []string{"/v1/map"},
		Checks: []Check{{
			// At most one edition is active: map_generations_one_active.
			Name: "withdrawn-shown", Rule: "B-BR-MAP-07", Level: Broken, Every: time.Hour,
			Says: "O mapa mostra dados que perdemos o direito de usar e que já tinham sido retirados.",
			Count: `SELECT count(*) FROM map_generations g
WHERE g.status = 'ACTIVE' AND EXISTS (SELECT 1 FROM map_generation_revocations r WHERE r.generation_id = g.id)`,
		}},
		Probes: []Probe{{Path: "/v1/map/assertions?min_lat=-23.6&min_lon=-46.7&max_lat=-23.5&max_lon=-46.6&source=ANP&limit=1"}},
	}
}

func sourcesContract() Contract {
	return Contract{
		Module: "sources", Label: "Fontes de dados",
		Paths: []string{"/v1/admin/sources"},
		Jobs:  []string{"source-health"},
		Checks: []Check{{
			// The job of yesterday exists only while the daily check is on. The unique
			// job name and source_checks_day_idx.
			Name: "check-stopped", Rule: "B-BR-HEALTH-07", Level: Degraded, Every: time.Hour,
			Says: "A conferência diária das fontes de dados não aconteceu. Se uma fonte parar, ninguém fica sabendo.",
			Count: `SELECT count(*) FROM job_queue j
WHERE j.dedupe_key = 'schedule:source-health-daily:' || to_char((now() - interval '1 day') AT TIME ZONE 'UTC', 'YYYY-MM-DD')
  AND j.created_at < now() - interval '12 hours'
  AND NOT EXISTS (SELECT 1 FROM source_checks s WHERE s.checked_on >= (now() AT TIME ZONE 'UTC')::date - 1)`,
		}, {
			// Old data that a person must bring is told by the source page itself.
			Name: "source-lost", Rule: "B-BR-HEALTH-02", Level: Degraded, Every: time.Hour,
			Says: "Uma fonte de dados mudou, parou de responder ou espera uma decisão há mais de cinco dias.",
			Count: `SELECT count(*) FROM source_checks s
WHERE s.checked_on = (SELECT max(checked_on) FROM source_checks) AND s.checked_at > now() - interval '3 days'
  AND s.state IN ('HELD', 'CHANGED', 'UNREACHABLE') AND s.since < s.checked_on - 5`,
		}},
	}
}

func usageContract() Contract {
	return Contract{
		Module: "usage", Label: "Contagem de uso",
		Paths: []string{"/v1/usage", "/v1/admin/usage"},
		Checks: []Check{{
			// The counts of a day arrive every minute until its end; usage_daily_counts_pkey.
			Name: "counts-stopped", Rule: "B-BR-USAGE-03", Level: Degraded, Every: time.Hour,
			Says: "O uso do aplicativo deixou de ser contado há mais de um dia. Os números de uso do painel ficam errados.",
			Last: `SELECT (max(day) + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo' FROM usage_daily_counts`, Limit: 36 * time.Hour,
		}},
	}
}

func marketProContract() Contract {
	return Contract{
		Module: "market-pro", Label: "Mercado Pro",
		Paths: []string{"/v1/market/pro"},
		Checks: []Check{{
			// One row for each payment, here and below. Money that went back, by a refund
			// or by a dispute that ended against us, gives no access on purpose.
			Name: "paid-without-access", Rule: "B-BR-MPRO-03", Level: Broken, Every: time.Hour,
			Says: "Alguém pagou o Mercado Pro e não recebeu o acesso.",
			Count: `SELECT count(*) FROM market_pro_invoices i
LEFT JOIN market_pro_intents p ON p.invoice_digest = i.invoice_digest
LEFT JOIN market_pro_adjustments r ON r.intent_digest = p.intent_digest
WHERE i.starts_at < now() - interval '6 hours' AND i.ends_at > now() AND i.price IN (SELECT o.price FROM market_pro_orders o WHERE o.live)
  AND coalesce(r.refunded, 0) < 4990 AND NOT coalesce(r.disputed AND r.dispute_closed, false)
  AND (p.intent_digest IS NULL OR NOT EXISTS (SELECT 1 FROM market_pro_orders o
    WHERE o.subscription_digest = i.subscription_digest AND o.price = i.price
      AND (NOT i.initial OR o.invoice_digest = i.invoice_digest))
    OR NOT EXISTS (SELECT 1 FROM market_pro_contracts c WHERE c.subscription_digest = i.subscription_digest
      AND c.customer_digest = i.customer_digest AND c.price = i.price AND c.state <> 'processing'))`,
		}, {
			Name: "charged-after-leaving", Rule: "B-BR-MPRO-03", Level: Broken, Every: time.Hour,
			Says: "Alguém apagou a conta e continua sendo cobrado pelo Mercado Pro.",
			Count: `SELECT count(*) FROM market_pro_orders o JOIN accounts a ON a.id = o.account_id AND a.status = 'deleted'
JOIN market_pro_contracts c ON c.subscription_digest = o.subscription_digest AND c.price = o.price
WHERE o.live AND NOT o.archived AND c.state IN ('active', 'past_due') AND NOT c.cancelling`,
		}, {
			// A payment that the card refuses changes the state first, and before the first
			// payment the last news of the subscription counts; market_pro_invoice_period.
			Name: "renewal-missing", Rule: "B-BR-MPRO-05", Level: Broken, Every: time.Hour,
			Says: "Uma assinatura do Mercado Pro está ativa, mas o pagamento do mês não chegou aqui. O assinante está sem acesso.",
			Count: `SELECT count(*) FROM market_pro_orders o
JOIN market_pro_contracts c ON c.subscription_digest = o.subscription_digest AND c.price = o.price
WHERE o.live AND NOT o.archived AND c.state = 'active' AND NOT c.cancelling
  AND coalesce((SELECT max(i.ends_at) FROM market_pro_invoices i WHERE i.subscription_digest = o.subscription_digest),
    to_timestamp(c.observed)) < now() - interval '3 days'`,
		}},
		Probes: []Probe{{Path: "/v1/market/pro/catalog"}},
	}
}
