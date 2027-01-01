package modulehealth

import "time"

func community() []Contract {
	return []Contract{
		forumContract(), moderationContract(), safetyContract(), driversContract(), contributionsContract(),
		helpdeskContract(), feedbackContract(), notificationsContract(), contributorsContract(),
	}
}

// forumOn is true while the forum is switched on: only then does the worker make
// its daily job, and the key is read by job_queue_dedupe_unique. The quarter of
// an hour gives the job of a new day time to appear.
const forumOn = `EXISTS (SELECT 1 FROM job_queue WHERE dedupe_key = 'schedule:forum-bulletin-reconcile-daily:'
  || to_char((now() - interval '15 minutes') AT TIME ZONE 'UTC', 'YYYY-MM-DD'))`

func forumContract() Contract {
	return Contract{
		Module: "forum", Label: "Fórum",
		Paths: []string{"/v1/forum", "/v1/admin/forum"},
		Jobs:  []string{"forum-bulletin-generate", "forum-moderation-applied"},
		Checks: []Check{{
			// forum_post_schedules_due_idx.
			Name: "agenda-late", Rule: "B-BR-FOR-20", Level: Broken, Every: 5 * time.Minute,
			Says: "Um texto do fórum com hora marcada passou da hora e não foi publicado.",
			Count: `SELECT count(*) FROM forum_post_schedules
WHERE state = 'SCHEDULED' AND publish_at < now() - interval '10 minutes' AND ` + forumOn,
		}, {
			// The agenda holds a few hundred rows, so it is read whole.
			Name: "agenda-refused", Rule: "B-BR-FOR-20", Level: Degraded, Every: 15 * time.Minute,
			Says:  "Um texto com hora marcada foi recusado e não saiu. Alguém precisa revisar e marcar de novo.",
			Count: `SELECT count(*) FROM forum_post_schedules WHERE state = 'FAILED' AND ` + forumOn,
		}, {
			// forum_post_schedules_due_idx and the key of the post. Hiding a post also
			// changes its revision. The half hour is for the person who corrects a text and
			// approves it again; one whose hour comes before that is refused, and
			// agenda-refused tells it.
			Name: "agenda-changed", Rule: "B-BR-FOR-20", Level: Degraded, Every: 15 * time.Minute,
			Says: "Um texto que sai nas próximas 24 horas mudou depois da aprovação. Sem uma nova aprovação ele não será publicado.",
			Count: `SELECT count(*) FROM forum_post_schedules s JOIN forum_posts p ON p.id = s.post_id
WHERE s.state = 'SCHEDULED' AND s.publish_at < now() + interval '24 hours' AND p.revision <> s.approved_revision
  AND p.local_updated_at < now() - interval '30 minutes' AND ` + forumOn,
		}, {
			// forum_post_schedules_due_idx and the keys of the post and of the source.
			Name: "agenda-source", Rule: "B-BR-FOR-03", Level: Degraded, Every: time.Hour,
			Says: "Um texto que sai nas próximas 24 horas usa uma fonte sem autorização válida e não será publicado.",
			Count: `SELECT count(*) FROM forum_post_schedules s
JOIN forum_posts p ON p.id = s.post_id JOIN forum_sources o ON o.id = p.source_id
WHERE s.state = 'SCHEDULED' AND s.publish_at < now() + interval '24 hours' AND p.kind <> 'TOPIC'
  AND (o.rights_status <> 'APPROVED' OR NOT o.publication_enabled OR o.review_expires_at < s.publish_at)
  AND ` + forumOn,
		}, {
			// job_queue_dedupe_unique. The site is told by a job named after the revision of
			// the feed, or by the one of every six hours. The newest of those that is an hour
			// old shows that this server builds the site: with the build switched off none
			// is made. The minute covers two clocks that differ.
			Name: "site-behind", Rule: "B-BR-FOR-19", Level: Degraded, Every: time.Hour,
			Says: "O fórum mudou há mais de quatro horas e o site público ainda não recebeu a mudança.",
			Count: `SELECT count(*) FROM forum_feed_state f CROSS JOIN (
  SELECT 'schedule:enterprise-export-reconcile:' || to_char(this AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS this,
    'schedule:enterprise-export-reconcile:' || to_char((this - interval '6 hours') AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS last
  FROM date_bin('6 hours', now(), timestamptz '2000-01-01 00:00:00+00') AS this
) k
WHERE f.id = 1 AND f.revision > 0 AND f.updated_at < now() - interval '4 hours'
  AND EXISTS (SELECT 1 FROM job_queue j
    WHERE j.dedupe_key IN (k.this, k.last) AND j.created_at BETWEEN now() - interval '7 hours' AND now() - interval '1 hour')
  AND NOT EXISTS (SELECT 1 FROM job_queue j
    WHERE j.dedupe_key IN (k.this, k.last, 'enterprise-export-reconcile:forum-' || f.revision)
      AND j.status = 'done' AND j.created_at > f.updated_at - interval '1 minute')
  AND ` + forumOn,
		}, {
			// forum_comments_review_queue_idx. An edit sends a comment back to the queue.
			Name: "comments-waiting", Rule: "B-BR-FOR-08", Level: Degraded, Every: time.Hour,
			Says: "Há comentários esperando aprovação há mais de três dias. Quem escreveu ainda não aparece no fórum.",
			Count: `SELECT count(*) FROM forum_comments
WHERE publication_state = 'PENDING_REVIEW' AND visibility = 'VISIBLE'
  AND created_at < now() - interval '3 days' AND updated_at < now() - interval '3 days' AND ` + forumOn,
		}, {
			// No index has the waiting topics; the forum has some hundreds of posts.
			Name: "topics-waiting", Rule: "B-BR-FOR-08", Level: Degraded, Every: time.Hour,
			Says: "Há tópicos de motoristas esperando aprovação há mais de três dias.",
			Count: `SELECT count(*) FROM forum_posts
WHERE kind = 'TOPIC' AND publication_state = 'PENDING_REVIEW' AND visibility = 'VISIBLE' AND local_updated_at < now() - interval '3 days'
  AND ` + forumOn,
		}, {
			// forum_posts_author_created_idx, forum_comments_author_created_idx and
			// forum_reports_account_created_idx.
			Name: "erased-left", Rule: "B-BR-FOR-13", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm tópicos, comentários ou textos de denúncia no fórum.",
			Count: `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour' AND (
  EXISTS (SELECT 1 FROM forum_posts p WHERE p.author_account_id = e.account_id AND p.kind = 'TOPIC' AND p.publication_state <> 'REMOVED')
  OR EXISTS (SELECT 1 FROM forum_comments c WHERE c.author_account_id = e.account_id AND c.publication_state <> 'REMOVED')
  OR (e.requested_at >= ` + erasureRuleFrom + ` AND EXISTS (SELECT 1 FROM forum_reports r WHERE r.account_id = e.account_id AND r.detail <> '')))`,
		}},
		Probes: []Probe{{Path: "/v1/forum/posts?limit=5"}, {Path: "/v1/forum/categories"}},
	}
}

func moderationContract() Contract {
	return Contract{
		Module: "moderation", Label: "Moderação",
		Paths: []string{"/v1/admin/moderation"},
		Checks: []Check{{
			// moderation_cases_open_queue_idx.
			Name: "urgent-waiting", Rule: "B-BR-012", Level: Degraded, Every: time.Hour,
			Says: "Uma denúncia urgente espera decisão há mais de um dia.",
			Count: `SELECT count(*) FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW') AND priority = 'P1' AND opened_at < now() - interval '1 day'`,
		}, {
			// moderation_cases_open_queue_idx. Reports about a person are in safety.
			Name: "cases-waiting", Rule: "B-BR-012", Level: Degraded, Every: time.Hour,
			Says: "Há denúncias esperando decisão há mais de sete dias.",
			Count: `SELECT count(*) FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW') AND priority IN ('P2', 'P3') AND opened_at < now() - interval '7 days'
  AND target_type <> 'COMMUNITY_ACCOUNT'`,
		}},
	}
}

func safetyContract() Contract {
	return Contract{
		Module: "safety", Label: "Bloqueios e denúncias de pessoas",
		Paths: []string{"/v1/community/blocks", "/v1/community/user-reports"},
		Checks: []Check{{
			// moderation_cases_open_queue_idx.
			Name: "reports-waiting", Rule: "B-BR-SAFE-04", Level: Degraded, Every: time.Hour,
			Says: "Alguém denunciou uma pessoa há mais de três dias e ninguém decidiu ainda.",
			Count: `SELECT count(*) FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW') AND priority IN ('P1', 'P2', 'P3') AND opened_at < now() - interval '3 days'
  AND target_type = 'COMMUNITY_ACCOUNT'`,
		}, {
			// The indexes by account of the blocks and of the reports.
			Name: "erased-left", Rule: "B-BR-SAFE-08", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm bloqueios ou textos de denúncia guardados.",
			Count: `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour' AND (
  EXISTS (SELECT 1 FROM community_user_blocks b WHERE b.blocker_account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM community_user_blocks b WHERE b.blocked_account_id = e.account_id)
  OR EXISTS (SELECT 1 FROM community_user_reports r WHERE r.reporter_account_id = e.account_id AND r.detail <> ''))`,
		}},
	}
}

func driversContract() Contract {
	return Contract{
		Module: "drivers", Label: "Motoristas da comunidade",
		Paths: []string{"/v1/community/drivers"},
		Checks: []Check{{
			// community_driver_photo_cleanup. Each try moves the date two minutes ahead and a
			// good one removes the row, so a photo taken down with such a date was tried and
			// is still there. A date further ahead is an upload that its owner replaced: it
			// passes once through the last two minutes, so two looks never agree on it.
			Name: "photos-kept", Rule: "B-BR-DRIVER-PHOTO-01", Level: Degraded, Every: 15 * time.Minute,
			Says: "Fotos de perfil que o motorista trocou ou tirou não estão sendo apagadas. Ninguém as vê, mas elas continuam guardadas.",
			Count: `SELECT count(*) FROM community_driver_photos
WHERE cleanup_after < now() - interval '1 hour'
  OR (state = 'retired' AND cleanup_after > now() AND cleanup_after <= now() + interval '2 minutes')`,
		}},
		Probes: []Probe{{Path: "/v1/community/drivers/ranking?state=MT&municipality_code=5103403&limit=5"}},
	}
}

func contributionsContract() Contract {
	return Contract{
		Module: "contributions", Label: "Preços e fotos dos motoristas",
		Paths: []string{
			"/v1/observations", "/v1/uploads", "/v1/photo-captures", "/v1/contributors/me/observations", "/v1/community",
		},
		Jobs: []string{
			"validate-observation", "verify-evidence", "community-consensus", "consensus-boundary",
			"trust-affected-recompute", "evidence-sweep",
		},
		Checks: []Check{{
			// job_queue_dedupe_unique. One failed pass closes the intake for a minute and is
			// normal: this asks for ten minutes in which no pass ended well.
			Name: "photo-intake", Rule: "B-BR-C03", Level: Broken, Every: 5 * time.Minute,
			Says: "O envio de fotos de preço está fechado há mais de dez minutos porque a limpeza das fotos antigas não termina.",
			Count: `SELECT count(*) FROM evidence_sweep_observation o
WHERE COALESCE(o.last_success_at, '-infinity') < now() - interval '10 minutes' AND (
  SELECT count(*) >= 5 AND count(*) FILTER (WHERE j.status = 'done') = 0 FROM job_queue j
  WHERE j.dedupe_key = ANY (ARRAY(SELECT 'schedule:evidence-sweep-every-minute:'
      || to_char((now() - ago * interval '1 minute') AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:"00Z"')
    FROM generate_series(1, 10) AS ago)))`,
		}, {
			// evidence_original_cleanup_idx, evidence_final_output_pending_idx and
			// evidence_objects_final_retention_idx.
			Name: "photos-kept", Rule: "B-BR-C03", Level: Broken, Every: 15 * time.Minute,
			Says: "Fotos de preço continuam guardadas depois das 24 horas prometidas aos motoristas.",
			Count: `SELECT (SELECT count(*) FROM evidence_sessions
    WHERE quarantine_deleted_at IS NULL AND created_at < now() - interval '25 hours')
  + (SELECT count(*) FROM evidence_final_outputs
    WHERE state <> 'PURGED' AND deadline_at < now() - interval '1 hour')
  + (SELECT count(*) FROM evidence_objects o WHERE o.final_deleted_at IS NULL AND o.created_at < now() - interval '25 hours'
    AND NOT EXISTS (SELECT 1 FROM evidence_final_outputs f WHERE f.final_key = o.final_key AND f.state <> 'PURGED'))`,
		}, {
			// community_current_prices_expiry_idx. A price past its expiry keeps its old
			// date on purpose: nobody sees it.
			Name: "prices-late", Rule: "B-BR-C01", Level: Broken, Every: 15 * time.Minute,
			Says: "Preços informados pelos motoristas deixaram de ser recalculados há mais de duas horas e podem estar errados no aplicativo.",
			Count: `SELECT count(*) FROM community_current_prices
WHERE next_recompute_at < now() - interval '2 hours' AND expires_at > now()`,
		}, {
			// No index has the date alone; the week bounds the reads of the decisions. A
			// price that needs its photo may wait 24 hours for it.
			Name: "answers-late", Rule: "B-BR-C02", Level: Degraded, Every: time.Hour,
			Says: "Motoristas enviaram preços há mais de um dia e ainda não receberam resposta.",
			Count: `SELECT count(*) FROM community_observations o
WHERE o.received_at BETWEEN now() - interval '7 days' AND now() - interval '26 hours'
  AND o.hidden_at IS NULL AND o.deleted_at IS NULL
  AND COALESCE((SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
    ORDER BY d.sequence DESC LIMIT 1), 'RECEIVED') NOT IN ('VALIDATED', 'REJECTED')`,
		}, {
			// community_photo_captures_expiry.
			Name: "captures-kept", Rule: "B-BR-016", Level: Degraded, Every: 24 * time.Hour,
			Says:  "Registros de quem fotografou cada posto continuam guardados uma semana depois do prazo.",
			Count: `SELECT count(*) FROM community_photo_captures WHERE expires_at < now() - interval '7 days'`,
		}},
		Probes: []Probe{
			{Path: "/v1/community/summary?state=MT&municipality_code=5103403"},
			{Path: "/v1/community/feed?state=MT&municipality_code=5103403&fuel_product=ETHANOL&limit=5"},
		},
	}
}

func helpdeskContract() Contract {
	return Contract{
		Module: "helpdesk", Label: "Atendimento",
		Paths: []string{"/v1/helpdesk", "/v1/admin/helpdesk"},
		Jobs:  []string{"helpdesk-process", "helpdesk-sweep"},
		Checks: []Check{{
			// helpdesk_reports_queue_idx. Writing again does not restart the wait.
			Name: "answer-waiting", Rule: "B-BR-HELP-06", Level: Degraded, Every: 15 * time.Minute,
			Says: "Um pedido de ajuda espera resposta do suporte há mais de 24 horas.",
			Count: `SELECT count(*) FROM helpdesk_reports
WHERE status = 'WAITING_SUPPORT' AND status_changed_at < now() - interval '24 hours'`,
		}, {
			// helpdesk_files_held_idx. The check of a file is tried for 45 minutes after its
			// last part, and held_until is two hours after that part.
			Name: "file-stuck", Rule: "B-BR-HELP-05", Level: Degraded, Every: 15 * time.Minute,
			Says:  "Um arquivo enviado no pedido de ajuda está parado na conferência e o suporte não consegue abrir.",
			Count: `SELECT count(*) FROM helpdesk_files WHERE state = 'UPLOADED' AND held_until < now() - interval '1 hour'`,
		}, {
			// helpdesk_purge_due_idx.
			Name: "purge-late", Rule: "B-BR-HELP-10", Level: Broken, Every: time.Hour,
			Says:  "Arquivos de pedidos de ajuda que já deviam ter sido apagados continuam guardados há mais de um dia.",
			Count: `SELECT count(*) FROM helpdesk_purge WHERE due_at < now() - interval '1 day'`,
		}, {
			// helpdesk_files_age_idx and the key of the report.
			Name: "files-old", Rule: "B-BR-HELP-10", Level: Broken, Every: 24 * time.Hour,
			Says: "Arquivos de pedidos de ajuda passaram do prazo de guarda e ninguém mandou apagar.",
			Count: `SELECT count(*) FROM helpdesk_files f LEFT JOIN helpdesk_reports r ON r.id = f.report_id
WHERE f.state = 'READY' AND (f.created_at < now() - interval '182 days' OR r.closed_at < now() - interval '32 days')`,
		}},
	}
}

func feedbackContract() Contract {
	return Contract{
		Module: "feedback", Label: "Avaliações e comentários dos postos",
		Paths: []string{"/v1/feedback"},
		Checks: []Check{{
			// feedback_ratings_target_idx; once a day because it adds up every live rating.
			Name: "stars-wrong", Rule: "B-BR-F02", Level: Degraded, Every: 24 * time.Hour,
			Says: "A nota de alguns postos não bate com as avaliações que os motoristas deram.",
			Count: `SELECT count(*) FROM feedback_rating_stats s
FULL JOIN (SELECT station_id, product, count(*) AS ratings, sum(stars) AS stars
  FROM feedback_ratings WHERE deleted_at IS NULL GROUP BY station_id, product) r
  ON r.station_id = s.station_id AND r.product = s.product
WHERE COALESCE(s.ratings_count, 0) <> COALESCE(r.ratings, 0) OR COALESCE(s.stars_sum, 0) <> COALESCE(r.stars, 0)`,
		}, {
			// feedback_votes_tally_idx; once a day because it adds up every live vote.
			Name: "votes-wrong", Rule: "B-BR-C04", Level: Degraded, Every: 24 * time.Hour,
			Says: "A contagem de votos de alguns comentários de postos não bate com os votos dados.",
			Count: `SELECT count(*) FROM feedback_tallies t
FULL JOIN (SELECT comment_id, comment_revision, count(*) FILTER (WHERE choice = 'VALID') AS valid,
    count(*) FILTER (WHERE choice = 'INVALID') AS invalid
  FROM feedback_votes WHERE deleted_at IS NULL GROUP BY comment_id, comment_revision) v
  ON v.comment_id = t.comment_id AND v.comment_revision = t.revision
WHERE COALESCE(t.valid_count, 0) <> COALESCE(v.valid, 0) OR COALESCE(t.invalid_count, 0) <> COALESCE(v.invalid, 0)`,
		}, {
			// feedback_comments_account_idx, feedback_comments_erasure_idx,
			// feedback_ratings_account_idx and feedback_votes_account_idx. The text of a
			// comment that its author had deleted goes too, under the later rule.
			Name: "erased-left", Rule: "B-BR-F07", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm comentários, notas ou votos nos postos.",
			Count: `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour' AND (
  EXISTS (SELECT 1 FROM feedback_comments c WHERE c.account_id = e.account_id AND c.deleted_at IS NULL)
  OR EXISTS (SELECT 1 FROM feedback_ratings r WHERE r.account_id = e.account_id AND r.deleted_at IS NULL)
  OR EXISTS (SELECT 1 FROM feedback_votes v WHERE v.account_id = e.account_id AND v.deleted_at IS NULL)
  OR (e.requested_at >= ` + erasureRuleFrom + ` AND EXISTS (SELECT 1 FROM feedback_comments c WHERE c.account_id = e.account_id AND c.text <> '')))`,
		}},
		Probes: []Probe{{Path: "/v1/feedback/capabilities"}},
	}
}

func notificationsContract() Contract {
	return Contract{
		Module: "notifications", Label: "Avisos no celular",
		Paths: []string{"/v1/notifications", "/v1/alerts/push"},
		Jobs:  []string{"anp-week-notice"},
		Checks: []Check{{
			// job_queue_dedupe_unique; the published weeks are some hundreds. The job of the
			// last quarter of an hour exists only where push is set up.
			Name: "week-untold", Rule: "B-BR-NOTIF-07", Level: Degraded, Every: time.Hour,
			Says: "Saiu uma semana nova de preços da ANP há mais de seis horas e os celulares não foram avisados.",
			Count: `SELECT count(*) FROM (
  SELECT r.survey_end, r.published_at FROM official_current_revisions c JOIN official_revisions r ON r.id = c.revision_id
  WHERE r.status = 'published' ORDER BY r.survey_end DESC, r.survey_start DESC LIMIT 1
) w LEFT JOIN anp_week_notices n ON n.survey_end = w.survey_end
WHERE w.published_at < now() - interval '6 hours'
  AND (n.state IN ('pending', 'sending')
    OR (n.survey_end IS NULL AND w.survey_end > (SELECT max(survey_end) FROM anp_week_notices)))
  AND EXISTS (SELECT 1 FROM job_queue WHERE dedupe_key = 'schedule:anp-week-notice:'
    || to_char(date_bin('15 minutes', now() - interval '15 minutes', timestamptz '2000-01-01 00:00:00+00')
      AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))`,
		}, {
			// account_notifications_feed_idx. The inbox and its erasure came together.
			Name: "erased-left", Rule: "B-BR-NOTIF-02", Level: Broken, Every: 24 * time.Hour,
			Says: "Contas já apagadas ainda têm avisos guardados.",
			Count: `SELECT count(*) FROM account_erasure_requests e
WHERE e.completed_at < now() - interval '1 hour'
  AND EXISTS (SELECT 1 FROM account_notifications n WHERE n.account_id = e.account_id)`,
		}},
	}
}

func contributorsContract() Contract {
	return Contract{
		Module: "contributors", Label: "Colaboradores e GitHub",
		Paths: []string{
			"/v1/contributors", "/v1/contributor", "/v1/admin/github", "/v1/admin/contributor-claims",
			"/v1/admin/contributor-profiles", "/v1/admin/accounts/{id}/github-link",
		},
		Checks: []Check{{
			// contributor_claims_one_open. Nothing records when the proof came, so the
			// sentence speaks of the age of the request.
			Name: "claims-waiting", Rule: "CTB-05", Level: Degraded, Every: time.Hour,
			Says: "Um colaborador fez um pedido há mais de três dias, já provou que a conta do GitHub é dele e espera uma decisão.",
			Count: `SELECT count(*) FROM contributor_claims
WHERE state = 'PENDING' AND proof_status = 'VERIFIED' AND expires_at > now() AND created_at < now() - interval '3 days'`,
		}},
		Probes: []Probe{{Path: "/v1/contributors?limit=5"}},
	}
}
