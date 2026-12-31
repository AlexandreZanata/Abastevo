-- name: FiscalIncomeStatement :many
-- B-BR-FIS-257. One row per month, also without an entry, at one cutoff. A
-- return and the reversal of a sale carry negative revenue, so gross, returned
-- and reversed add up to the net revenue of the monthly report.
SELECT to_char(m.month,'YYYY-MM')::text AS month,count(e.operation_id)::bigint AS entries,
 COALESCE(sum(e.revenue) FILTER(WHERE e.kind IN ('SALE','SERVICE')),0)::text AS gross,
 COALESCE(-sum(e.revenue) FILTER(WHERE e.kind IN ('RETURN','CUSTOMER_RETURN')),0)::text AS returned,
 COALESCE(-sum(e.revenue) FILTER(WHERE e.kind='REVERSAL'),0)::text AS reversed,
 COALESCE(sum(e.revenue),0)::text AS revenue,COALESCE(sum(e.cost),0)::text AS cost,
 COALESCE(sum(e.expense),0)::text AS expense,COALESCE(sum(e.adjustment),0)::text AS adjustment
FROM generate_series(sqlc.arg(since)::date::timestamp,sqlc.arg(until_at)::date::timestamp-INTERVAL '1 day',INTERVAL '1 month') AS m(month)
LEFT JOIN org_fiscal_entries e ON e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND e.reporting_day>=m.month::date AND e.reporting_day<(m.month+INTERVAL '1 month')::date
GROUP BY m.month ORDER BY m.month;

-- name: FiscalOpenBalance :many
-- B-BR-FIS-258. Every open account at one cutoff, with the plan and the
-- allocation of the agenda. detail lists each open part. Without it there is
-- one row for each side and bucket. Both repeat the balance of the accounts,
-- computed before any installment, so that the reader can compare them.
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
 SELECT DISTINCT ON (s.entry_id) s.entry_id,s.due_dates,s.amounts,s.cumulative FROM org_fiscal_schedules s
 WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND s.recorded_at<=sqlc.arg(as_of)::timestamptz
 ORDER BY s.entry_id,s.recorded_at DESC
), paid AS (
 SELECT c.entry_id,sum(CASE WHEN c.direction='IN' THEN COALESCE(c.principal_centavos,c.amount_centavos) ELSE -COALESCE(c.principal_centavos,c.amount_centavos) END)::bigint AS amount
 FROM org_fiscal_cash c WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.kind<>'MATCH' AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
 GROUP BY c.entry_id
), accounts AS (
 SELECT e.operation_id,e.kind,e.sku,e.reporting_day,p.due_dates,p.amounts,p.cumulative,COALESCE(c.amount,0)::bigint AS net_paid,v.polarity,
  CASE WHEN r.operation_id IS NOT NULL THEN 0 WHEN e.kind='PURCHASE' THEN COALESCE(a.acquired_value,e.value_after-e.value_before)
   WHEN e.kind='SALE' THEN COALESCE(a.acquired_value,e.revenue)
   WHEN e.kind='EXPENSE' THEN e.expense WHEN e.kind IN ('OPENING_RECEIVABLE','OPENING_PAYABLE') THEN e.opening ELSE e.revenue END::bigint AS face,
  -- The conditions of the agenda: a corrected account, a plan that no longer
  -- adds up to the amount owed and a removed plan have no due date.
  r.operation_id IS NULL AND COALESCE(cardinality(p.due_dates),0)>0 AND NOT (a.corrects_id IS NOT NULL
   AND COALESCE(p.cumulative[cardinality(p.cumulative)]<>a.acquired_value OR v.polarity*COALESCE(c.amount,0)>a.acquired_value,false)) AS dated
 FROM org_fiscal_entries e
 CROSS JOIN LATERAL (SELECT CASE WHEN e.kind IN ('SALE','SERVICE','OPENING_RECEIVABLE') THEN 1 ELSE -1 END AS polarity) v
 LEFT JOIN adjusted a ON a.corrects_id=e.operation_id
 LEFT JOIN latest p ON p.entry_id=e.operation_id
 LEFT JOIN paid c ON c.entry_id=e.operation_id
 LEFT JOIN org_fiscal_entries r ON r.org_id=e.org_id AND r.original_id=e.operation_id AND r.recorded_at<=sqlc.arg(as_of)::timestamptz
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND e.kind IN ('SALE','SERVICE','PURCHASE','EXPENSE','OPENING_RECEIVABLE','OPENING_PAYABLE')
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines child WHERE child.org_id=e.org_id AND child.sale_id=e.operation_id AND child.line_no>1)
), parts AS (
 SELECT operation_id,kind,sku,reporting_day,0::integer AS installment,NULL::date AS due,(face*polarity-net_paid)::bigint AS net
 FROM accounts WHERE NOT dated
 UNION ALL
 SELECT a.operation_id,a.kind,a.sku,a.reporting_day,u.n::integer,u.day,
  (a.polarity*greatest(0,least(a.amounts[u.n],a.cumulative[u.n]-a.net_paid*a.polarity)))::bigint
 FROM accounts a CROSS JOIN LATERAL unnest(a.due_dates) WITH ORDINALITY AS u(day,n) WHERE a.dated
), aged AS (
 SELECT operation_id,kind,sku,reporting_day,installment,due,CASE WHEN net>0 THEN 'IN' ELSE 'OUT' END AS direction,abs(net) AS amount,
  CASE WHEN due IS NULL THEN 'UNDATED' WHEN due>=sqlc.arg(today)::text::date THEN 'NOT_DUE'
   WHEN sqlc.arg(today)::text::date-due<=30 THEN 'DAYS_1_30' WHEN sqlc.arg(today)::text::date-due<=60 THEN 'DAYS_31_60'
   WHEN sqlc.arg(today)::text::date-due<=90 THEN 'DAYS_61_90' ELSE 'OVER_90' END AS bucket
 FROM parts WHERE net<>0
), whole AS (
 SELECT COALESCE(sum(greatest(face*polarity-net_paid,0)),0) AS receivable,COALESCE(sum(greatest(net_paid-face*polarity,0)),0) AS payable FROM accounts
), shown AS (
 SELECT direction,bucket,count(*) AS parts,sum(amount) AS amount,''::text AS entry_id,''::text AS kind,''::text AS sku,''::text AS source_day,0::integer AS installment,''::text AS due
 FROM aged WHERE NOT sqlc.arg(detail)::boolean GROUP BY direction,bucket
 UNION ALL
 SELECT direction,bucket,1,amount,operation_id::text,kind,sku,to_char(reporting_day,'YYYY-MM-DD'),installment,COALESCE(to_char(due,'YYYY-MM-DD'),'')
 FROM aged WHERE sqlc.arg(detail)::boolean
)
SELECT COALESCE(s.direction,'')::text AS direction,COALESCE(s.bucket,'')::text AS bucket,COALESCE(s.parts,0)::bigint AS parts,COALESCE(s.amount,0)::text AS amount,
 COALESCE(s.entry_id,'')::text AS entry_id,COALESCE(s.kind,'')::text AS kind,COALESCE(s.sku,'')::text AS sku,COALESCE(s.source_day,'')::text AS source_day,
 COALESCE(s.installment,0)::integer AS installment,COALESCE(s.due,'')::text AS due,
 w.receivable::text AS receivable,w.payable::text AS payable
FROM whole w LEFT JOIN shown s ON true
ORDER BY s.direction,(s.due='') DESC,s.due,s.entry_id,s.installment,s.bucket LIMIT sqlc.arg(row_limit)::bigint;

-- name: FiscalExportBasis :one
-- today is the day of the company at the cutoff, never at the build.
SELECT transaction_timestamp()::timestamptz AS generated_at,COALESCE(display_name,'')::text AS name,COALESCE(time_zone,'')::text AS time_zone,
 to_char(sqlc.arg(as_of)::timestamptz AT TIME ZONE time_zone,'YYYY-MM-DD')::text AS today
FROM organizations WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: FiscalEntryList :many
-- B-BR-FIS-259. One page of a window of days. The opening cash balance and its
-- reversal need the finance right, as in the workspace, so they stay out.
SELECT e.operation_id::text AS entry_id,e.kind,to_char(e.reporting_day,'YYYY-MM-DD')::text AS day,e.recorded_at,
 COALESCE(to_char(e.occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,e.sku,e.unit,
 (e.quantity_after-e.quantity_before)::bigint AS quantity,(e.value_after-e.value_before)::bigint AS value,
 e.revenue,e.cost,e.expense,e.adjustment,e.opening,e.expense_category,
 COALESCE(e.original_id::text,'')::text AS original_id,COALESCE(e.corrects_id::text,'')::text AS corrects_id,
 COALESCE((SELECT l.order_id::text FROM org_fiscal_order_lines l WHERE l.org_id=e.org_id AND l.sale_id=e.operation_id),'')::text AS document_id
FROM org_fiscal_entries e
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND e.reporting_day>=sqlc.arg(after_day)::text::date AND e.reporting_day<sqlc.arg(until_at)::date
 AND (e.reporting_day,e.recorded_at,e.operation_id)>(sqlc.arg(after_day)::text::date,sqlc.arg(after_at)::timestamptz,sqlc.arg(after_id)::text::uuid)
 AND e.kind<>'OPENING_CASH' AND NOT (e.kind='REVERSAL' AND e.opening<0 AND EXISTS(SELECT 1 FROM org_fiscal_entries o
  WHERE o.org_id=e.org_id AND o.operation_id=e.original_id AND o.kind='OPENING_CASH'))
ORDER BY e.reporting_day,e.recorded_at,e.operation_id LIMIT sqlc.arg(row_limit)::bigint;

-- name: FiscalCashList :many
-- B-BR-FIS-259. Payments, refunds, write-offs and reversals. A bank match
-- moves no money and clears no debt. A row without components is all principal.
SELECT c.operation_id::text AS movement_id,c.entry_id::text AS entry_id,e.kind AS entry_kind,c.kind,c.direction,c.method,c.amount_centavos,
 COALESCE(c.principal_centavos,c.amount_centavos)::bigint AS principal,COALESCE(c.interest_centavos,0)::bigint AS interest,
 COALESCE(c.discount_centavos,0)::bigint AS discount,COALESCE(c.fee_centavos,0)::bigint AS fee,COALESCE(c.write_off_reason,'')::text AS write_off_reason,
 to_char(c.reporting_day,'YYYY-MM-DD')::text AS day,c.recorded_at,COALESCE(to_char(c.occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,
 COALESCE(c.original_id::text,'')::text AS original_id
FROM org_fiscal_cash c JOIN org_fiscal_entries e ON e.org_id=c.org_id AND e.operation_id=c.entry_id
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.kind<>'MATCH' AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND c.reporting_day>=sqlc.arg(after_day)::text::date AND c.reporting_day<sqlc.arg(until_at)::date
 AND (c.reporting_day,c.recorded_at,c.operation_id)>(sqlc.arg(after_day)::text::date,sqlc.arg(after_at)::timestamptz,sqlc.arg(after_id)::text::uuid)
ORDER BY c.reporting_day,c.recorded_at,c.operation_id LIMIT sqlc.arg(row_limit)::bigint;
