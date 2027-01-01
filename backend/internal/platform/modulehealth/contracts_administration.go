package modulehealth

import "time"

func administration() []Contract {
	return []Contract{
		backofficeContract(), defenseContract(), crashesContract(), jobQueueContract(), publicSiteContract(),
		{Module: "owner-overview", Label: "Visão do dono", Paths: []string{"/v1/admin/owner-overview"}},
		{
			Module: "health", Label: "Saúde do sistema",
			Paths:  []string{"/health", "/v1/admin/module-health"},
			Probes: []Probe{{Path: "/health/live"}, {Path: "/health/ready"}},
		},
	}
}

func backofficeContract() Contract {
	return Contract{
		Module: "backoffice", Label: "Painel administrativo",
		Paths: []string{
			"/v1/admin/session", "/v1/admin/sessions", "/v1/admin/overview", "/v1/admin/second-factor", "/v1/admin/team", "/v1/admin/audit",
			"/v1/admin/roles", "/v1/admin/role-assignments",
		},
		Checks: []Check{{
			// Each request also looks at the state of the person, so the session opens
			// nothing. The index of the sessions that are not revoked, by member.
			Name: "access-after-removal", Rule: "B-BR-BO-08", Level: Degraded, Every: 5 * time.Minute,
			Says: "Uma pessoa perdeu o acesso ao painel, mas a entrada dela não foi encerrada. Ela já não consegue fazer nada com essa entrada.",
			Count: `SELECT count(*) FROM admin_sessions s JOIN backoffice_members m ON m.id = s.member_id
WHERE s.member_id IS NOT NULL AND s.revoked_at IS NULL AND s.expires_at > now() AND m.state <> 'ACTIVE'`,
		}, {
			// Both rows are written together. A session put in by hand has no login:
			// the index of the live sessions and admin_audit_events_action_idx.
			Name: "entry-without-record", Rule: "B-BR-BO-10", Level: Broken, Every: 15 * time.Minute,
			Says: "Existe uma entrada aberta no painel administrativo que não aparece no registro de ações. Pode ser um acesso indevido.",
			Count: `SELECT count(*) FROM admin_sessions s
WHERE s.revoked_at IS NULL AND s.expires_at > now()
  AND NOT EXISTS (SELECT 1 FROM admin_audit_events e
    WHERE e.action = 'admin.login' AND e.at > now() - interval '2 days' AND e.session_id = s.id)`,
		}, {
			// One row for each person, so it is read whole.
			Name: "second-factor-kept", Rule: "B-BR-BO-68", Level: Degraded, Every: 24 * time.Hour,
			Says:  "O segundo fator de uma pessoa que saiu da equipe não foi apagado.",
			Count: `SELECT count(*) FROM admin_second_factors f JOIN backoffice_members m ON m.id = f.member_id WHERE m.state = 'REMOVED'`,
		}},
	}
}

func defenseContract() Contract {
	return Contract{
		Module: "defense", Label: "Defesa contra ataques",
		Paths: []string{"/v1/admin/defense"},
		Checks: []Check{{
			// A handful of rows, one for each process. While the defence is off no
			// process reports another mode.
			Name: "keeper-silent", Rule: "B-BR-DEF-19", Level: Broken, Every: 5 * time.Minute,
			Says: "A defesa está ligada, mas a parte que avisa o dono parou. Um ataque aconteceria sem ninguém ser avisado.",
			Count: `SELECT count(*) FROM (SELECT 1 FROM defense_instances
  WHERE mode <> 'off' AND left_at IS NULL AND reported_at > now() - interval '5 minutes' AND started_at < now() - interval '30 minutes'
  LIMIT 1) working
WHERE NOT EXISTS (SELECT 1 FROM defense_keeper WHERE reported_at > now() - interval '15 minutes')`,
		}, {
			// A lease that stays says that the notice was tried and did not leave.
			// Without an alert route nothing is tried. A long attack stays one
			// incident and can get worse days later; the index by opening.
			Name: "notice-not-sent", Rule: "docs/security/active-defense.md", Level: Broken, Every: 5 * time.Minute,
			Says: "A defesa percebeu um ataque sério e não conseguiu avisar o dono no celular.",
			Count: `SELECT count(*) FROM defense_incidents i
WHERE i.opened_at BETWEEN now() - interval '30 days' AND now() - interval '30 minutes' AND i.last_at > now() - interval '1 day'
  AND i.severity >= 2 AND i.notice_lease IS NOT NULL AND (i.noticed < i.severity OR i.limit_hit AND NOT i.limit_noticed)
  AND EXISTS (SELECT 1 FROM defense_keeper k WHERE k.reported_at > now() - interval '15 minutes' AND k.state->>'notices' = 'true')`,
		}, {
			// The process stays up and says it only in its log; one row for each process.
			Name: "switched-itself-off", Rule: "B-BR-DEF-10", Level: Broken, Every: 5 * time.Minute,
			Says: "A defesa se desligou sozinha depois de vários erros. Até o servidor reiniciar, um ataque não é percebido.",
			Count: `SELECT count(*) FROM defense_instances
WHERE mode = 'off' AND why = 'broken' AND left_at IS NULL AND reported_at > now() - interval '5 minutes'
  AND EXISTS (SELECT 1 FROM defense_settings WHERE mode <> 'off')`,
		}, {
			// The retention runs every hour also while the defence is off. What closed
			// so long ago opened before, and the index is by opening.
			Name: "incidents-kept", Rule: "B-BR-DEF-15", Level: Degraded, Every: 24 * time.Hour,
			Says: "O histórico de ataques passou do prazo de seis meses e não foi apagado.",
			Count: `SELECT count(*) FROM defense_incidents
WHERE opened_at < now() - interval '183 days' AND closed_at < now() - interval '183 days'`,
		}},
	}
}

func crashesContract() Contract {
	return Contract{
		Module: "crashes", Label: "Falhas do aplicativo",
		Paths: []string{"/v1/admin/crashes", "/v1/diagnostics"},
		Checks: []Check{{
			// The primary key begins with the day.
			Name: "reports-kept", Rule: "docs/operations/android-crashes.md", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Os relatos de falha do aplicativo passaram dos 90 dias prometidos e não foram apagados.",
			Count: `SELECT count(*) FROM android_crash_counts WHERE day < (now() AT TIME ZONE 'UTC')::date - 95`,
		}},
	}
}

func jobQueueContract() Contract {
	return Contract{
		Module: "job-queue", Label: "Trabalhos automáticos",
		Checks: []Check{{
			// This kind is made every minute and has no switch. The newest one is among
			// the first rows of job_queue_finished_schedule_idx, read from the end.
			Name: "schedules-stopped", Rule: "docs/operations/monitoring.md", Level: Broken, Every: 5 * time.Minute,
			Says: "Os trabalhos com hora marcada pararam: importações, avisos, limpezas e exclusões de conta deixam de acontecer.",
			Last: `SELECT greatest(
  (SELECT created_at FROM job_queue WHERE status = 'done' AND starts_with(dedupe_key, 'schedule:') AND kind = 'account-erasure-reconcile'
   ORDER BY created_at DESC LIMIT 1),
  (SELECT max(created_at) FROM job_queue WHERE status IN ('queued', 'leased') AND kind = 'account-erasure-reconcile'),
  (SELECT max(created_at) FROM job_queue WHERE status = 'dead' AND kind = 'account-erasure-reconcile'))`,
			Limit: 10 * time.Minute,
		}, {
			// These kinds skip a turn while one of them runs, so one that hangs leaves
			// nothing late behind it. Each takes seconds or minutes; job_queue_claim_idx.
			Name: "work-stuck", Rule: "docs/operations/monitoring.md", Level: Degraded, Every: 15 * time.Minute,
			Says: "Um trabalho automático que se repete a cada poucos minutos está preso há horas. Avisos de preço, preços dos motoristas ou limpezas ficam parados.",
			Count: `SELECT count(*) FROM job_queue
WHERE status = 'leased' AND not_before < now() - interval '6 hours' AND lease_expires_at > now() - interval '1 hour'
  AND kind IN ('alerts-evaluate', 'alerts-dispatch', 'consensus-boundary', 'coins-sweep', 'helpdesk-sweep', 'org-report-schedule')`,
		}, {
			// Seven days are kept; job_queue_finished_schedule_idx.
			Name: "history-kept", Rule: "docs/operations/monitoring.md", Level: Degraded, Every: 24 * time.Hour,
			Says: "O histórico dos trabalhos já terminados não está sendo limpo. O banco de dados cresce e o sistema pode ficar lento.",
			Count: `SELECT count(*) FROM (SELECT 1 FROM job_queue
  WHERE status = 'done' AND starts_with(dedupe_key, 'schedule:') AND created_at < now() - interval '9 days' LIMIT 1000) old`,
		}},
	}
}

func publicSiteContract() Contract {
	return Contract{
		Module: "public-site", Label: "Site público",
		Jobs: []string{"enterprise-export-build", "enterprise-export-reconcile", "enterprise-portal-refresh"},
		Checks: []Check{{
			// While one refresh runs no other is queued, so one that never ends stops the
			// site in silence. A job made long ago can be new work, after a replay or a
			// wait, so its age counts from when it was due. A lease that nobody renews
			// belongs to a switch turned off; job_queue_claim_idx reads what is running.
			Name: "build-stuck", Rule: "docs/operations/portal-releases.md", Level: Broken, Every: 15 * time.Minute,
			Says: "A montagem do site está presa há mais de 12 horas. O site continua no ar, mas sem novidades e sem correções.",
			Count: `SELECT count(*) FROM job_queue
WHERE kind IN ('enterprise-export-build', 'enterprise-export-reconcile', 'enterprise-portal-refresh')
  AND status = 'leased' AND not_before < now() - interval '12 hours' AND lease_expires_at > now() - interval '1 hour'`,
		}, {
			// A reconcile that ended after the publication says that the export is on and
			// had its second chance; job_queue_finished_schedule_idx. The weeks are some
			// hundreds of rows. Ended work is never deleted, so the build is looked for from
			// the publication on in job_queue_claim_idx, and OFFSET 0 keeps that order.
			Name: "new-week-missing", Rule: "docs/enterprise/portal-routes.md", Level: Degraded, Every: time.Hour,
			Says: "A nova semana de preços da ANP já está no aplicativo, mas não chegou ao site. Quem abre o site vê preços antigos.",
			Count: `WITH newest AS (
  SELECT r.published_at FROM official_current_revisions c JOIN official_revisions r ON r.id = c.revision_id
  WHERE r.status = 'published' ORDER BY c.survey_end DESC, c.survey_start DESC LIMIT 1
)
SELECT count(*) FROM newest n
WHERE n.published_at BETWEEN now() - interval '6 days' AND now() - interval '12 hours'
  AND EXISTS (SELECT 1 FROM job_queue j WHERE j.status = 'done' AND starts_with(j.dedupe_key, 'schedule:')
    AND j.kind = 'enterprise-export-reconcile'
    AND j.created_at > (SELECT published_at FROM newest) AND j.created_at < now() - interval '4 hours')
  AND NOT EXISTS (SELECT 1 FROM (SELECT kind FROM job_queue
      WHERE status = 'done' AND not_before >= (SELECT published_at FROM newest) - interval '5 minutes' ORDER BY not_before OFFSET 0) j
    WHERE j.kind = 'enterprise-export-build')`,
		}},
	}
}
