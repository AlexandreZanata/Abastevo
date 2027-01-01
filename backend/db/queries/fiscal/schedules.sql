-- name: FiscalToday :one
SELECT to_char(statement_timestamp() AT TIME ZONE time_zone,'YYYY-MM-DD')::text AS today
FROM organizations WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: FiscalScheduleRecord :exec
INSERT INTO org_fiscal_schedules(org_id,operation_id,entry_id,actor_membership_id,source_revision,schedule_revision,
 face_centavos,due_dates,amounts,cumulative,recorded_at,reporting_day,reporting_zone)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(entry_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(source_revision),sqlc.arg(schedule_revision),sqlc.arg(face_centavos),sqlc.arg(due_dates),sqlc.arg(amounts),sqlc.arg(cumulative),
 sqlc.arg(recorded_at),sqlc.arg(reporting_day)::text::date,sqlc.arg(reporting_zone));

-- name: FiscalLatestSchedule :one
SELECT schedule_revision,face_centavos,due_dates,amounts FROM org_fiscal_schedules
WHERE org_id=sqlc.arg(org_id)::text::uuid AND entry_id=sqlc.arg(entry_id)::text::uuid
 AND recorded_at<=sqlc.arg(as_of)::timestamptz ORDER BY recorded_at DESC LIMIT 1;

-- name: FiscalAgenda :many
-- Resolve supersession before applying date filters. A clear, an out-of-range
-- replacement and a correction each invalidate an otherwise matching version.
-- Aggregate payments once per source, including those in other posting months.
-- A plan only holds while it adds up to the amount owed after corrections.
WITH latest_value AS (
 SELECT DISTINCT ON (a.corrects_id) a.corrects_id,a.acquired_value FROM org_fiscal_entries a
 WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND a.corrects_id IS NOT NULL AND a.recorded_at<=sqlc.arg(as_of)::timestamptz
 ORDER BY a.corrects_id,a.sequence_no DESC
), adjusted AS (
 -- Keep independent adjustments. For an order, add every line once,
 -- at its remaining amount or its original net if none was returned.
 SELECT COALESCE(l.order_id,v.corrects_id) AS corrects_id,
  sum(COALESCE(v.acquired_value,l.gross_centavos-l.discount_centavos+l.freight_centavos))::bigint AS acquired_value
 FROM latest_value v FULL JOIN (SELECT order_id,sale_id,gross_centavos,discount_centavos,freight_centavos
  FROM org_fiscal_order_lines WHERE org_id=sqlc.arg(org_id)::text::uuid) l
  ON l.sale_id=v.corrects_id
 GROUP BY COALESCE(l.order_id,v.corrects_id)
), latest AS (
 SELECT DISTINCT ON (s.entry_id) s.entry_id,s.due_dates,s.amounts,s.cumulative
 FROM org_fiscal_schedules s
 WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND s.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (NOT sqlc.arg(undated)::boolean OR s.entry_id>sqlc.arg(after_id)::text::uuid)
 ORDER BY s.entry_id,s.recorded_at DESC
), paid AS (
 SELECT c.entry_id,sum(CASE WHEN c.direction='IN' THEN COALESCE(c.principal_centavos,c.amount_centavos) ELSE -COALESCE(c.principal_centavos,c.amount_centavos) END)::bigint AS amount
 FROM org_fiscal_cash c WHERE c.org_id=sqlc.arg(org_id)::text::uuid
 AND c.kind<>'MATCH' AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (NOT sqlc.arg(undated)::boolean OR c.entry_id>sqlc.arg(after_id)::text::uuid)
 GROUP BY c.entry_id
), accounts AS (
 SELECT e.operation_id,e.kind,e.sku,p.due_dates,p.amounts,p.cumulative,COALESCE(c.amount,0)::bigint AS net_paid,
  CASE WHEN r.operation_id IS NOT NULL THEN 0 WHEN e.kind='PURCHASE' THEN COALESCE(a.acquired_value,e.value_after-e.value_before)
   WHEN e.kind='SALE' THEN COALESCE(a.acquired_value,e.revenue)
   WHEN e.kind='EXPENSE' THEN e.expense WHEN e.kind IN ('OPENING_RECEIVABLE','OPENING_PAYABLE') THEN e.opening ELSE e.revenue END::bigint AS face,
  CASE WHEN e.kind IN ('SALE','SERVICE','OPENING_RECEIVABLE') THEN 1 ELSE -1 END AS polarity
 FROM org_fiscal_entries e
 LEFT JOIN adjusted a ON a.corrects_id=e.operation_id
 LEFT JOIN latest p ON p.entry_id=e.operation_id
 LEFT JOIN paid c ON c.entry_id=e.operation_id
 LEFT JOIN org_fiscal_entries r ON r.org_id=e.org_id AND r.original_id=e.operation_id
  AND r.recorded_at<=sqlc.arg(as_of)::timestamptz
 CROSS JOIN LATERAL (SELECT a.corrects_id IS NOT NULL AND COALESCE(p.cumulative[cardinality(p.cumulative)]<>a.acquired_value
   OR (CASE WHEN e.kind IN ('SALE','SERVICE','OPENING_RECEIVABLE') THEN 1 ELSE -1 END)*COALESCE(c.amount,0)>a.acquired_value,false) AS superseded) v
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (sqlc.arg(every)::boolean OR e.establishment_id=sqlc.arg(establishment_id)::text::uuid)
 AND e.kind IN ('SALE','SERVICE','PURCHASE','EXPENSE','OPENING_RECEIVABLE','OPENING_PAYABLE')
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines child WHERE child.org_id=e.org_id AND child.sale_id=e.operation_id AND child.line_no>1)
 AND CASE WHEN sqlc.arg(undated)::boolean THEN e.operation_id>sqlc.arg(after_id)::text::uuid
     AND (r.operation_id IS NOT NULL OR v.superseded OR COALESCE(cardinality(p.due_dates),0)=0)
  ELSE r.operation_id IS NULL AND NOT v.superseded AND p.due_dates[1]<sqlc.arg(end_day)::date
    AND p.due_dates[cardinality(p.due_dates)]>=greatest(sqlc.arg(start_day)::date,sqlc.arg(after_day)::date)
  END
), remaining AS (
 SELECT operation_id,kind,sku,0::integer AS installment,DATE '0001-01-01' AS due,(face*polarity-net_paid)::bigint AS net
 FROM accounts WHERE sqlc.arg(undated)::boolean
 UNION ALL
 SELECT a.operation_id,a.kind,a.sku,u.n::integer AS installment,u.day::date AS due,
  (a.polarity*greatest(0,least(a.amounts[u.n],a.cumulative[u.n]-a.net_paid*a.polarity)))::bigint AS net
 FROM accounts a CROSS JOIN LATERAL unnest(a.due_dates) WITH ORDINALITY AS u(day,n)
 WHERE NOT sqlc.arg(undated)::boolean AND u.day>=sqlc.arg(start_day)::date AND u.day<sqlc.arg(end_day)::date
 AND (u.day,a.operation_id,u.n)>(sqlc.arg(after_day)::date,sqlc.arg(after_id)::text::uuid,sqlc.arg(after_number)::integer)
), page_rows AS (
 SELECT operation_id,kind,sku,installment,due,net FROM remaining WHERE net<>0
 ORDER BY due,operation_id,installment
 LIMIT CASE WHEN sqlc.arg(continuation)::boolean THEN 51 END
)
SELECT operation_id::text AS entry_id,kind,sku,installment::integer,due::date,net::bigint,
 (sum(greatest(net,0)) OVER ())::text AS receivable,(sum(greatest(-net,0)) OVER ())::text AS payable
FROM page_rows ORDER BY due,operation_id,installment LIMIT 51;
