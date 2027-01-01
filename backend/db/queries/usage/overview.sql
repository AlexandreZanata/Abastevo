-- name: OverviewStatus :one
SELECT
    (SELECT count(*) FROM accounts WHERE status<>'deleted')::bigint AS accounts_total,
    (SELECT count(*) FROM job_queue WHERE status IN ('queued','leased'))::bigint AS pending_jobs,
    (SELECT count(*) FROM job_queue WHERE status='failed')::bigint AS failed_jobs,
    coalesce((SELECT to_char(max(survey_end),'YYYY-MM-DD') FROM official_current_revisions),'')::text AS survey_end,
    coalesce((SELECT to_char(max(day),'YYYY-MM-DD') FROM usage_play_installs),'')::text AS play_last_day,
    (SELECT count(DISTINCT c.account_id) FROM pauta_checkouts c
     JOIN accounts a ON a.id=c.account_id AND a.status='active'
     JOIN pauta_contracts s ON s.subscription_digest=c.subscription_digest
         AND s.customer_digest=c.customer_digest AND s.price=c.price
     JOIN LATERAL (
         SELECT i.ends_at, t.refunded, t.amount
         FROM pauta_paid_terms t JOIN pauta_invoices i USING(invoice_digest)
         WHERE t.checkout_id=c.id AND i.starts_at<=now()
         ORDER BY i.starts_at DESC LIMIT 1
     ) term ON true
     WHERE c.live AND NOT c.archived AND s.state IN ('active','past_due','cancelled')
       AND term.refunded<term.amount AND term.ends_at>now())::bigint AS pauta_active;

-- name: PlayDays :many
SELECT day,installs FROM usage_play_installs WHERE day BETWEEN @start_day AND @end_day ORDER BY day;

-- name: ImportPlayDay :exec
INSERT INTO usage_play_installs (day,installs,operator_id) VALUES (@day,@installs,@operator_id)
ON CONFLICT (day) DO UPDATE SET installs=excluded.installs,operator_id=excluded.operator_id,imported_at=clock_timestamp()
WHERE usage_play_installs.installs<>excluded.installs;

-- name: PurgePlayBefore :exec
DELETE FROM usage_play_installs WHERE day < sqlc.arg(before)::date;
