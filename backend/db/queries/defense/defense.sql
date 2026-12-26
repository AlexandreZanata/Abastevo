-- name: CurrentSettings :one
SELECT mode, ai, revision, changed_at, changed_by FROM defense_settings WHERE singleton;

-- name: LockSettings :one
SELECT mode, ai, revision, changed_at, changed_by FROM defense_settings WHERE singleton FOR UPDATE;

-- name: ChangeMode :one
-- The revision proves that the owner saw the state that changes.
UPDATE defense_settings SET mode = @mode, revision = defense_settings.revision + 1, changed_at = now(),
    changed_by = 'backoffice'
WHERE defense_settings.singleton AND defense_settings.revision = @seen RETURNING defense_settings.revision;

-- name: ChangeAI :exec
-- Not a new revision: it says nothing about the mode and must not start a
-- process that the server stopped.
UPDATE defense_settings SET ai = @ai WHERE singleton;

-- name: StopFromServer :one
WITH stopped AS (
    UPDATE defense_settings SET mode = 'off', revision = defense_settings.revision + 1, changed_at = now(), changed_by = 'server'
    WHERE defense_settings.singleton AND defense_settings.mode <> 'off' RETURNING defense_settings.revision)
SELECT coalesce((SELECT stopped.revision FROM stopped), s.revision)::bigint AS revision FROM defense_settings s WHERE s.singleton;

-- name: OrdersFor :many
SELECT id, kind, incident_id, refs FROM defense_orders
WHERE id > @after AND expires_at > now() AND kind IN ('approve', 'release', 'release_all') AND (instance_id = @instance_id OR instance_id IS NULL)
ORDER BY id LIMIT 50;

-- name: AnswerOrder :exec
-- Each process adds its own answer; the lock of the row keeps both.
UPDATE defense_orders SET answers = answers || jsonb_build_object(@instance_id::text, jsonb_build_object('server', @server::text, 'result', @result::text))
WHERE id = @id;

-- name: ReportInstance :exec
INSERT INTO defense_instances (id, server, started_at, mode, why, revision, status)
VALUES (@id, @server, @started_at, @mode, @why, @revision, @status)
ON CONFLICT (id) DO UPDATE SET server = excluded.server, reported_at = now(), mode = excluded.mode, why = excluded.why,
    revision = excluded.revision, status = excluded.status, silence_noticed = false, left_at = NULL;

-- name: InstanceLeft :exec
-- The row stays: a server that does not come back must not vanish from the
-- backoffice.
UPDATE defense_instances SET left_at = now() WHERE id = @id;

-- name: SaveIncident :exec
-- Notices, diagnosis and verdict belong to the worker and the owner.
INSERT INTO defense_incidents (id, instance_id, server, rule, severity, opened_at, last_at, closed_at, close_reason, reopened, highest, threshold, minutes,
    clients, limit_hit, regions, suspects)
VALUES (@id, @instance_id, @server, @rule, @severity, @opened_at, @last_at, @closed_at, @close_reason, @reopened, @highest, @threshold, @minutes,
    @clients, @limit_hit, @regions, @suspects)
ON CONFLICT (id) DO UPDATE SET server = excluded.server, severity = excluded.severity, last_at = excluded.last_at, closed_at = excluded.closed_at,
    close_reason = excluded.close_reason, reopened = excluded.reopened, highest = excluded.highest, clients = excluded.clients,
    limit_hit = excluded.limit_hit, regions = excluded.regions, suspects = excluded.suspects
WHERE defense_incidents.instance_id = excluded.instance_id;

-- name: CloseOrphans :execrows
-- The process is gone or lost its database for long. If it comes back, its
-- next write opens the incident again.
UPDATE defense_incidents i SET closed_at = now(), close_reason = 'restart'
WHERE i.closed_at IS NULL AND NOT EXISTS (
    SELECT 1 FROM defense_instances p WHERE p.id = i.instance_id AND p.left_at IS NULL AND p.reported_at > now() - interval '5 minutes');

-- name: ChangeToNotice :one
SELECT mode, revision, changed_by FROM defense_settings WHERE singleton AND revision > noticed_revision;

-- name: NoticedChange :exec
UPDATE defense_settings SET noticed_revision = greatest(noticed_revision, @revision) WHERE singleton;

-- name: ClaimUrgent :many
-- A lease, not a lock: a failed notice goes out again after it.
UPDATE defense_incidents SET notice_lease = now() + interval '2 minutes'
WHERE id IN (SELECT id FROM defense_incidents WHERE severity >= 2 AND (noticed < severity OR limit_hit AND NOT limit_noticed)
        AND (notice_lease IS NULL OR notice_lease < now()) AND last_at > now() - interval '1 day'
    ORDER BY severity DESC, opened_at LIMIT 10 FOR UPDATE SKIP LOCKED)
RETURNING id, rule, severity, server, limit_hit, (closed_at IS NULL)::boolean AS open;

-- name: Noticed :exec
UPDATE defense_incidents SET noticed = greatest(noticed, @severity), limit_noticed = limit_noticed OR @limit_hit::boolean, notice_lease = NULL WHERE id = @id;

-- name: ClaimDigest :one
UPDATE defense_settings SET digest_at = now()
WHERE singleton AND digest_at < now() - interval '6 hours'
    AND EXISTS (SELECT 1 FROM defense_incidents WHERE severity = 1 AND noticed < 1 AND last_at > now() - interval '1 day')
RETURNING digest_at;

-- name: DigestFailed :exec
UPDATE defense_settings SET digest_at = now() - interval '5 hours 58 minutes' WHERE singleton;

-- name: DigestIncidents :many
SELECT id, rule FROM defense_incidents WHERE severity = 1 AND noticed < 1 AND last_at > now() - interval '1 day' ORDER BY opened_at LIMIT 200;

-- name: ClaimSilent :many
-- Only the newest process of a server speaks for it, so a server is told once.
UPDATE defense_instances s SET silence_noticed = true
WHERE s.mode <> 'off' AND NOT s.silence_noticed AND s.reported_at < now() - interval '5 minutes' AND s.reported_at > now() - interval '1 day'
    AND NOT EXISTS (SELECT 1 FROM defense_instances o WHERE o.server = s.server AND (o.reported_at, o.id) > (s.reported_at, s.id))
RETURNING s.id, s.server;

-- name: SilenceNotNoticed :exec
UPDATE defense_instances SET silence_noticed = false WHERE id = @id;

-- name: ClaimTest :one
UPDATE defense_orders SET result = 'running', result_at = now()
WHERE defense_orders.id = (SELECT o.id FROM defense_orders o WHERE o.kind = @kind AND o.result = '' AND o.expires_at > now()
    ORDER BY o.id LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING defense_orders.id;

-- name: FinishTest :exec
UPDATE defense_orders SET result = @result, result_at = now() WHERE id = @id;

-- name: ClaimQuestion :one
-- An owner's question first, then the most serious incident not yet explained
-- at its severity. Each one is claimed once: a repeat would be paid again.
WITH picked AS (
    SELECT id, ai_state = 'wanted' AS by_owner FROM defense_incidents
    WHERE ai_state = 'wanted'
        OR (@automatic::boolean AND severity >= 1 AND ai_severity < severity AND ai_state <> 'asking' AND closed_at IS NULL)
    ORDER BY (ai_state = 'wanted') DESC, severity DESC, opened_at DESC LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE defense_incidents i SET ai_state = 'asking', ai_at = now(), ai_severity = i.severity
FROM picked WHERE i.id = picked.id
RETURNING i.id, i.instance_id, i.rule, i.severity, i.opened_at, i.last_at, i.reopened, i.highest, i.threshold, i.minutes, i.clients, i.limit_hit, i.regions,
    picked.by_owner;

-- name: GiveUpQuestions :exec
-- The worker died with the question open, or was away when the owner asked.
UPDATE defense_incidents SET ai_failure = CASE ai_state WHEN 'asking' THEN 'interrupted' ELSE 'not_asked' END, ai_state = 'failed', ai_at = now()
WHERE ai_state = 'asking' AND ai_at < now() - interval '10 minutes' OR ai_state = 'wanted' AND ai_at < now() - interval '15 minutes';

-- name: GiveUpTests :exec
UPDATE defense_orders SET result = 'interrupted', result_at = now() WHERE result = 'running' AND result_at < now() - interval '10 minutes';

-- name: CaseSurroundings :one
SELECT (SELECT coalesce(array_agg(DISTINCT rule), '{}')::text[] FROM defense_incidents o WHERE o.closed_at IS NULL AND o.id <> @id) AS other_rules,
    (SELECT status FROM defense_instances p WHERE p.id = @instance_id) AS status;

-- name: Answered :exec
UPDATE defense_incidents SET ai_state = 'answered', ai_at = now(), ai_provider = @provider, ai_cause = @cause, ai_advice = @advice,
    ai_confidence = @confidence, ai_failure = '' WHERE id = @id;

-- name: NotAnswered :exec
UPDATE defense_incidents SET ai_state = 'failed', ai_at = now(), ai_failure = @failure WHERE id = @id;

-- name: OpenSpendingDay :exec
INSERT INTO defense_ai_spending (provider, day) VALUES (@provider, (now() AT TIME ZONE 'UTC')::date) ON CONFLICT DO NOTHING;

-- name: ReserveSpending :one
-- One statement on the row of today: two workers cannot pass the ceiling
-- together (B-BR-DEF-14).
UPDATE defense_ai_spending s SET calls = s.calls + 1, cost_micro = s.cost_micro + sqlc.arg('worst')
WHERE s.provider = sqlc.arg('provider') AND s.day = (now() AT TIME ZONE 'UTC')::date AND NOT s.halted AND s.calls < sqlc.arg('most_calls')
    AND s.cost_micro + sqlc.arg('worst') <= sqlc.arg('daily')
    AND s.cost_micro + sqlc.arg('worst') + (SELECT coalesce(sum(o.cost_micro), 0) FROM defense_ai_spending o
        WHERE o.provider = s.provider AND o.day < s.day AND o.day >= date_trunc('month', s.day)::date) <= sqlc.arg('monthly')
RETURNING s.day;

-- name: SettleSpending :exec
-- correction is what was really spent less what was reserved.
UPDATE defense_ai_spending s SET cost_micro = greatest(0, s.cost_micro + @correction), halted = s.halted OR @correction > 0
WHERE s.provider = @provider AND s.day = @day;

-- name: Spending :many
SELECT provider, coalesce(sum(cost_micro) FILTER (WHERE day = (now() AT TIME ZONE 'UTC')::date), 0)::bigint AS today,
    coalesce(sum(calls) FILTER (WHERE day = (now() AT TIME ZONE 'UTC')::date), 0)::bigint AS calls_today,
    sum(cost_micro)::bigint AS month, sum(calls)::bigint AS calls_month,
    coalesce(bool_or(halted) FILTER (WHERE day = (now() AT TIME ZONE 'UTC')::date), false)::boolean AS halted
FROM defense_ai_spending WHERE day >= date_trunc('month', (now() AT TIME ZONE 'UTC')::date)::date GROUP BY provider ORDER BY provider;

-- name: PurgeIncidents :exec
DELETE FROM defense_incidents WHERE closed_at < now() - interval '180 days';

-- name: PurgeInstances :exec
-- The newest row of a server that is gone stays a month.
DELETE FROM defense_instances s WHERE s.reported_at < now() - interval '30 days' OR s.reported_at < now() - interval '1 day'
    AND EXISTS (SELECT 1 FROM defense_instances o WHERE o.server = s.server AND (o.reported_at, o.id) > (s.reported_at, s.id));

-- name: PurgeOrders :exec
DELETE FROM defense_orders WHERE created_at < now() - interval '7 days';

-- name: PurgeSpending :exec
DELETE FROM defense_ai_spending WHERE day < (now() AT TIME ZONE 'UTC')::date - 400;

-- name: Instances :many
-- Every process that works, and for a server without one the last that did.
WITH processes AS (
    SELECT i.*, i.left_at IS NULL AND i.reported_at > now() - interval '3 minutes' AS fresh,
        row_number() OVER (PARTITION BY i.server ORDER BY i.reported_at DESC, i.id DESC) AS newest
    FROM defense_instances i)
SELECT id, server, started_at, reported_at, mode, why, revision, status, fresh::boolean AS fresh, (left_at IS NOT NULL)::boolean AS ended FROM processes p
WHERE p.fresh OR p.newest = 1 AND NOT EXISTS (SELECT 1 FROM processes o WHERE o.server = p.server AND o.fresh)
ORDER BY server DESC, reported_at DESC LIMIT 20;

-- name: Incidents :many
SELECT id, instance_id, server, rule, severity, opened_at, last_at, closed_at, close_reason, reopened, highest, threshold, minutes, clients, limit_hit,
    regions, suspects, ai_state, ai_at, ai_provider, ai_cause, ai_advice, ai_confidence, ai_failure, verdict
FROM defense_incidents
WHERE (NOT @only_open::boolean OR closed_at IS NULL) AND (sqlc.narg('id')::uuid IS NULL OR id = sqlc.narg('id'))
    AND (sqlc.narg('before_at')::timestamptz IS NULL OR (opened_at, id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY opened_at DESC, id DESC LIMIT @page;

-- name: IncidentForChange :one
SELECT instance_id, rule, (closed_at IS NULL)::boolean AS open, ai_state, verdict FROM defense_incidents WHERE id = @id FOR UPDATE;

-- name: OpenIncidents :one
SELECT count(*) FROM defense_incidents WHERE closed_at IS NULL AND severity >= 1;

-- name: Tally :one
-- What the owner needs before he leaves observe.
SELECT count(*) FILTER (WHERE verdict = 'real') AS real, count(*) FILTER (WHERE verdict = 'false_alarm') AS false_alarms, count(*) FILTER (WHERE verdict = '') AS unjudged
FROM defense_incidents WHERE opened_at > now() - interval '14 days';

-- name: Order :one
INSERT INTO defense_orders (kind, instance_id, incident_id, refs, expires_at)
VALUES (@kind, sqlc.narg('instance_id'), sqlc.narg('incident_id'), @refs, now() + interval '2 minutes') RETURNING id;

-- name: RecentOrders :many
SELECT id, kind, instance_id, incident_id, created_at, expires_at, result, answers FROM defense_orders ORDER BY id DESC LIMIT 20;

-- name: WantDiagnosis :execrows
UPDATE defense_incidents SET ai_state = 'wanted', ai_at = now() WHERE id = @id AND ai_state <> 'asking';

-- name: SetVerdict :execrows
UPDATE defense_incidents SET verdict = @verdict WHERE id = @id;

-- name: InstanceExists :one
SELECT EXISTS (SELECT 1 FROM defense_instances WHERE id = @id AND left_at IS NULL);

-- name: ReportKeeper :exec
INSERT INTO defense_keeper (reported_at, state) VALUES (now(), @state)
ON CONFLICT (singleton) DO UPDATE SET reported_at = now(), state = excluded.state;

-- name: Keeper :one
SELECT reported_at, state, reported_at > now() - interval '3 minutes' AS fresh FROM defense_keeper;
