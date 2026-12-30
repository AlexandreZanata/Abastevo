-- name: FiscalCashRecord :exec
INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,original_id,method,direction,
 amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone,statement_centavos,allocated_centavos,reference_use,occurred_on,
 principal_centavos,interest_centavos,discount_centavos,fee_centavos,write_off_reason)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(entry_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(source_revision),sqlc.arg(kind),NULLIF(sqlc.arg(original_id)::text,'')::uuid,sqlc.arg(method),sqlc.arg(direction),
 sqlc.arg(amount_centavos),sqlc.arg(reference_digest),sqlc.arg(recorded_at),sqlc.arg(reporting_day)::text::date,sqlc.arg(reporting_zone),
 NULLIF(sqlc.arg(statement_centavos)::bigint,0),NULLIF(sqlc.arg(allocated_centavos)::bigint,0),sqlc.arg(reference_use)::bigint,NULLIF(sqlc.arg(occurred_on)::text,'')::date,
 NULLIF(sqlc.arg(principal_centavos)::bigint,0),sqlc.arg(interest_centavos),sqlc.arg(discount_centavos),sqlc.arg(fee_centavos),sqlc.arg(write_off_reason));

-- name: FiscalCashTransfer :one
-- Active payments that share one bank reference. A reversed one frees its part.
SELECT COALESCE(max(u.reference_use),0)::bigint AS uses,
 COALESCE(sum(u.amount_centavos) FILTER(WHERE u.active),0)::bigint AS allocated,
 COALESCE(max(u.total) FILTER(WHERE u.active),0)::bigint AS total,
 COALESCE(max(u.direction) FILTER(WHERE u.active),'')::text AS direction,
 COALESCE(max(u.method) FILTER(WHERE u.active),'')::text AS method,
 (count(DISTINCT (u.total,u.direction,u.method)) FILTER(WHERE u.active))::bigint AS variants
FROM (SELECT c.reference_use,c.amount_centavos,c.direction,c.method,COALESCE(c.statement_centavos,c.amount_centavos) AS total,
  NOT EXISTS(SELECT 1 FROM org_fiscal_cash r WHERE r.org_id=c.org_id AND r.original_id=c.operation_id AND r.kind='REVERSE') AS active
 FROM org_fiscal_cash c WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.reference_digest<>'' AND c.reference_digest=ANY(sqlc.arg(reference_digests)::text[])) u;

-- name: FiscalCashAccounts :many
-- Resolve selected sources or a full origin month under the same watermark.
-- Calculate full totals on the first page. Later pages use authenticated
-- totals and limit sources before joining. Positive and negative net flow
-- follow the original obligation's direction even on a refund reversal.
WITH sources AS (
 SELECT e.org_id,e.operation_id,e.establishment_id,e.kind,e.sku,e.recorded_at,e.reporting_day,e.occurred_on,
  CASE WHEN e.kind='PURCHASE' THEN e.value_after-e.value_before WHEN e.kind='EXPENSE' THEN e.expense
   WHEN e.kind IN ('OPENING_RECEIVABLE','OPENING_PAYABLE') THEN e.opening ELSE COALESCE(o.total_centavos,e.revenue) END::bigint AS face,
  EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id AND r.recorded_at<=sqlc.arg(as_of)::timestamptz) AS corrected,
  a.adjustments,a.customer_returns,
  CASE WHEN e.kind='SALE' THEN COALESCE(COALESCE(o.total_centavos,e.revenue)+a.credit,0)
   ELSE COALESCE((SELECT p.acquired_value FROM org_fiscal_entries p WHERE p.org_id=e.org_id AND p.corrects_id=e.operation_id
    AND p.recorded_at<=sqlc.arg(as_of)::timestamptz ORDER BY p.sequence_no DESC LIMIT 1),0) END::bigint AS current_face
 FROM org_fiscal_entries e
 LEFT JOIN org_fiscal_orders o ON o.org_id=e.org_id AND o.order_id=e.operation_id
 -- The count advances the revision even on a zero-centavo share. Returns
 -- on any component reduce the same receivable (B-BR-FIS-277 and 278).
 CROSS JOIN LATERAL (
  SELECT count(*)::bigint AS adjustments,COALESCE(bool_and(x.kind='CUSTOMER_RETURN'),false)::boolean AS customer_returns,
   sum(x.revenue)::bigint AS credit
  FROM org_fiscal_entries x
  WHERE x.org_id=e.org_id AND x.recorded_at<=sqlc.arg(as_of)::timestamptz
   AND x.corrects_id=ANY(ARRAY[e.operation_id] || ARRAY(
     SELECT l.sale_id FROM org_fiscal_order_lines l WHERE l.org_id=e.org_id AND l.order_id=o.order_id AND l.line_no>1))
 ) a
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND e.kind IN ('PURCHASE','EXPENSE','SALE','SERVICE','OPENING_RECEIVABLE','OPENING_PAYABLE')
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines child WHERE child.org_id=e.org_id AND child.sale_id=e.operation_id AND child.line_no>1)
 AND (e.operation_id=ANY(sqlc.arg(entry_ids)::text[]::uuid[])
    OR (sqlc.arg(entry_ids)::text[] IS NULL AND date_trunc('month',e.reporting_day::timestamp)=sqlc.arg(month_start)::date
     AND (sqlc.arg(every)::boolean OR e.establishment_id=sqlc.arg(establishment_id)::text::uuid)))
 AND (e.recorded_at,e.operation_id)<(sqlc.arg(before_at)::timestamptz,sqlc.arg(before_id)::text::uuid)
 ORDER BY e.recorded_at DESC,e.operation_id DESC
 LIMIT CASE WHEN sqlc.arg(continuation)::boolean THEN 51 END
), amounts AS (
 SELECT s.operation_id,s.establishment_id,s.kind,s.sku,s.recorded_at,s.reporting_day,s.occurred_on,s.face,s.corrected,s.adjustments,s.customer_returns,s.current_face,
  (1+s.corrected::integer+s.adjustments+count(c.operation_id))::bigint AS revision,
  count(c.operation_id) FILTER(WHERE c.kind='WRITE_OFF' AND NOT EXISTS(
    SELECT 1 FROM org_fiscal_cash f WHERE f.org_id=c.org_id AND f.original_id=c.operation_id AND f.kind='REVERSE'
      AND f.recorded_at<=sqlc.arg(as_of)::timestamptz
  ))::bigint AS active_write_offs,
  count(c.operation_id) FILTER(WHERE c.kind IN ('SETTLE','REFUND') AND NOT EXISTS(
    SELECT 1 FROM org_fiscal_cash f WHERE f.org_id=c.org_id AND f.original_id=c.operation_id AND f.recorded_at<=sqlc.arg(as_of)::timestamptz
  )) AS unmatched,
  COALESCE(sum(CASE WHEN c.kind='MATCH' THEN 0
    WHEN (s.kind IN ('SALE','SERVICE','OPENING_RECEIVABLE'))=(c.direction='IN') THEN COALESCE(c.principal_centavos,c.amount_centavos) ELSE -COALESCE(c.principal_centavos,c.amount_centavos) END),0)::bigint AS paid
 FROM sources s LEFT JOIN org_fiscal_cash c ON c.org_id=s.org_id AND c.entry_id=s.operation_id AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
 GROUP BY s.operation_id,s.establishment_id,s.kind,s.sku,s.recorded_at,s.reporting_day,s.occurred_on,s.face,s.corrected,s.adjustments,s.customer_returns,s.current_face
), balances AS (
 SELECT *, (CASE WHEN corrected THEN 0 WHEN adjustments>0 THEN current_face ELSE face END-paid) *
   (CASE WHEN kind IN ('SALE','SERVICE','OPENING_RECEIVABLE') THEN 1 ELSE -1 END) AS net
 FROM amounts
), totals AS (
 SELECT *, (sum(greatest(net,0)) OVER ())::text AS receivable,
  (sum(greatest(-net,0)) OVER ())::text AS payable,
  (sum(unmatched) OVER ())::bigint AS all_unmatched
 FROM balances
)
SELECT operation_id::text AS entry_id,establishment_id::text AS establishment_id,kind,sku,recorded_at,to_char(reporting_day,'YYYY-MM-DD')::text AS source_day,
 COALESCE(to_char(occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,face,corrected,adjustments,customer_returns,current_face,revision,unmatched,active_write_offs,paid,receivable,payable,all_unmatched
FROM totals
ORDER BY recorded_at DESC,operation_id DESC LIMIT 51;

-- name: FiscalCashFlows :one
-- Actual recording month, including payments against earlier origin months.
-- Bank flows keep their observed direction. The financial components
-- follow the original direction and change sign on a later reversal.
WITH facts AS (
 SELECT amount_centavos,direction,principal_centavos,interest_centavos,discount_centavos,fee_centavos,write_off_reason,
  (direction='IN')<>(kind='REVERSE') AS receipt,CASE WHEN kind='REVERSE' THEN -1 ELSE 1 END AS sign
 FROM org_fiscal_cash WHERE org_id=sqlc.arg(org_id)::text::uuid AND kind<>'MATCH'
  AND reporting_day>=sqlc.arg(month_start)::date AND reporting_day<(sqlc.arg(month_start)::date+INTERVAL '1 month')::date
  AND recorded_at<=sqlc.arg(as_of)::timestamptz
  AND (sqlc.arg(every)::boolean OR EXISTS(SELECT 1 FROM org_fiscal_entries e WHERE e.org_id=org_fiscal_cash.org_id
   AND e.operation_id=org_fiscal_cash.entry_id AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid))
), flows AS (
 SELECT COALESCE(sum(amount_centavos) FILTER(WHERE direction='IN'),0) AS incoming,
  COALESCE(sum(amount_centavos) FILTER(WHERE direction='OUT'),0) AS outgoing,
  (count(principal_centavos)>0)::boolean AS has_components,
  COALESCE(sum(sign*CASE WHEN write_off_reason='FORGIVEN' THEN principal_centavos
   WHEN receipt THEN interest_centavos ELSE discount_centavos END),0) AS income,
  COALESCE(sum(sign*CASE WHEN write_off_reason='UNCOLLECTIBLE' THEN principal_centavos
   WHEN receipt THEN discount_centavos+fee_centavos ELSE interest_centavos+fee_centavos END),0) AS expense
 FROM facts
)
SELECT incoming::text AS inflow, outgoing::text AS outflow, (incoming-outgoing)::text AS net,
 income::text AS financial_income,expense::text AS financial_expense,has_components FROM flows;

-- name: FiscalHasWriteOff :one
-- A purchase correction points to the purchase. A document line shares
-- the account of its first sale. Neither can change an active write-off.
SELECT EXISTS (
 SELECT 1 FROM org_fiscal_entries e
 LEFT JOIN org_fiscal_order_lines l ON l.org_id=e.org_id AND l.sale_id=COALESCE(e.corrects_id,e.operation_id)
 JOIN org_fiscal_cash c ON c.org_id=e.org_id AND c.entry_id=COALESCE(l.order_id,e.corrects_id,e.operation_id) AND c.kind='WRITE_OFF'
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.operation_id=sqlc.arg(entry_id)::text::uuid
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_cash r WHERE r.org_id=c.org_id AND r.original_id=c.operation_id AND r.kind='REVERSE')
) AS active;

-- name: FiscalCashOpened :one
SELECT EXISTS(SELECT 1 FROM org_fiscal_entries e WHERE e.org_id=sqlc.arg(org_id)::text::uuid
 AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid AND e.kind='OPENING_CASH'
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id)) AS opened;

-- name: FiscalCashBalances :many
-- Earlier flows are already inside the opening amount, and so is a payment
-- undone later: a REVERSE follows the payment it names (B-BR-FIS-143). No row
-- for an establishment without an active opening on or before the last day of
-- the month. The window adds the closings without losing a centavo.
WITH opened AS (
 SELECT DISTINCT ON (o.establishment_id) o.org_id,o.establishment_id,o.operation_id,o.opening,o.reporting_day,o.recorded_at
 FROM org_fiscal_entries o WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.kind='OPENING_CASH' AND o.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (sqlc.arg(every)::boolean OR o.establishment_id=sqlc.arg(establishment_id)::text::uuid)
 AND o.reporting_day<(sqlc.arg(month_start)::date+INTERVAL '1 month')::date
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=o.org_id AND r.original_id=o.operation_id AND r.recorded_at<=sqlc.arg(as_of)::timestamptz)
 ORDER BY o.establishment_id,o.sequence_no DESC
), flows AS (
 SELECT o.establishment_id,sum(CASE WHEN c.direction='IN' THEN c.amount_centavos ELSE -c.amount_centavos END) AS net
 FROM org_fiscal_cash c
 JOIN org_fiscal_entries e ON e.org_id=c.org_id AND e.operation_id=c.entry_id
 JOIN opened o ON o.org_id=e.org_id AND o.establishment_id=e.establishment_id
 LEFT JOIN org_fiscal_cash p ON p.org_id=c.org_id AND p.operation_id=c.original_id AND c.kind='REVERSE'
 WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.kind<>'MATCH' AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (COALESCE(p.reporting_day,c.reporting_day),COALESCE(p.recorded_at,c.recorded_at))>(o.reporting_day,o.recorded_at)
 AND c.reporting_day<(sqlc.arg(month_start)::date+INTERVAL '1 month')::date
 GROUP BY o.establishment_id
)
SELECT o.establishment_id::text AS establishment_id,o.operation_id::text AS entry_id,o.opening,to_char(o.reporting_day,'YYYY-MM-DD')::text AS opening_day,
 (o.opening+COALESCE(f.net,0))::text AS closing,(sum(o.opening+COALESCE(f.net,0)) OVER ())::text AS total
FROM opened o LEFT JOIN flows f ON f.establishment_id=o.establishment_id
ORDER BY o.establishment_id;

-- name: FiscalCashEvents :many
-- An exact event lookup and a paginated history share source and scope.
SELECT e.operation_id::text AS operation_id,e.kind,COALESCE(e.original_id::text,'')::text AS original_id,
 COALESCE(e.principal_centavos,0)::bigint AS principal_centavos,e.interest_centavos,e.discount_centavos,e.fee_centavos,e.write_off_reason,
 e.source_revision,e.amount_centavos,e.direction,e.method,e.reference_digest,e.recorded_at,
 to_char(e.reporting_day,'YYYY-MM-DD')::text AS movement_day,COALESCE(to_char(e.occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,
 COALESCE(e.statement_centavos,CASE WHEN e.reference_digest<>'' THEN e.amount_centavos ELSE 0 END)::bigint AS statement_centavos,
 (m.operation_id IS NOT NULL AND r.operation_id IS NULL)::boolean AS matched,(r.operation_id IS NOT NULL)::boolean AS reversed
FROM org_fiscal_cash e
LEFT JOIN org_fiscal_cash m ON m.org_id=e.org_id AND m.original_id=e.operation_id AND m.kind='MATCH' AND m.recorded_at<=sqlc.arg(as_of)::timestamptz
LEFT JOIN org_fiscal_cash r ON r.org_id=e.org_id AND r.original_id=e.operation_id AND r.kind='REVERSE' AND r.recorded_at<=sqlc.arg(as_of)::timestamptz
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.entry_id=sqlc.arg(entry_id)::text::uuid
 AND (sqlc.arg(event_id)::text='' OR e.operation_id=NULLIF(sqlc.arg(event_id)::text,'')::uuid)
 AND e.recorded_at<=sqlc.arg(as_of)::timestamptz AND e.source_revision<sqlc.arg(before_revision)::bigint
ORDER BY e.source_revision DESC LIMIT 51;

-- name: FiscalOpenPayables :one
-- Outgoing obligations only. A corrected paid sale becomes a refund owed.
-- Positive cash flow is inbound regardless of the source's normal direction.
WITH latest_value AS (
 SELECT DISTINCT ON (a.corrects_id) a.corrects_id,a.acquired_value FROM org_fiscal_entries a
 WHERE a.org_id=sqlc.arg(org_id)::text::uuid AND a.corrects_id IS NOT NULL ORDER BY a.corrects_id,a.sequence_no DESC
), adjusted AS (
 -- Keep independent adjustments. For an order, add every line once,
 -- at its remaining amount or its original net if none was returned.
 SELECT COALESCE(l.order_id,v.corrects_id) AS corrects_id,
  sum(COALESCE(v.acquired_value,l.gross_centavos-l.discount_centavos+l.freight_centavos))::bigint AS acquired_value
 FROM latest_value v FULL JOIN (SELECT order_id,sale_id,gross_centavos,discount_centavos,freight_centavos
  FROM org_fiscal_order_lines WHERE org_id=sqlc.arg(org_id)::text::uuid) l
  ON l.sale_id=v.corrects_id
 GROUP BY COALESCE(l.order_id,v.corrects_id)
), source_net AS (
 SELECT e.operation_id,
   CASE WHEN r.operation_id IS NOT NULL THEN 0
        WHEN e.kind='PURCHASE' THEN COALESCE(a.acquired_value,e.value_after-e.value_before)
        WHEN e.kind='SALE' THEN -COALESCE(a.acquired_value,e.revenue)
        WHEN e.kind='EXPENSE' THEN e.expense WHEN e.kind='OPENING_PAYABLE' THEN e.opening ELSE -e.revenue-e.opening END
   + COALESCE(sum(CASE WHEN c.direction='IN' THEN COALESCE(c.principal_centavos,c.amount_centavos) ELSE -COALESCE(c.principal_centavos,c.amount_centavos) END),0) AS outgoing
 FROM org_fiscal_entries e
 LEFT JOIN adjusted a ON a.corrects_id=e.operation_id
 LEFT JOIN org_fiscal_entries r ON r.org_id=e.org_id AND r.original_id=e.operation_id
 LEFT JOIN org_fiscal_cash c ON c.org_id=e.org_id AND c.entry_id=e.operation_id AND c.kind<>'MATCH'
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.kind IN ('PURCHASE','EXPENSE','SALE','SERVICE','OPENING_RECEIVABLE','OPENING_PAYABLE')
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines child WHERE child.org_id=e.org_id AND child.sale_id=e.operation_id AND child.line_no>1)
 GROUP BY e.org_id,e.operation_id,r.operation_id,a.acquired_value
)
SELECT count(*)::bigint AS obligations FROM source_net WHERE outgoing>0;

-- name: FiscalStatementCandidates :many
-- B-BR-FIS-036. Only the company digest crosses the storage boundary.
-- Any later MATCH or REVERSE removes this payment from consideration.
SELECT e.reference_digest,e.entry_id::text AS entry_id,e.operation_id::text AS operation_id,
 COALESCE(e.principal_centavos,0)::bigint AS principal_centavos,e.interest_centavos,e.discount_centavos,e.fee_centavos,e.write_off_reason,
 e.kind,e.method,e.direction,e.amount_centavos,COALESCE(e.statement_centavos,e.amount_centavos)::bigint AS statement_centavos,e.recorded_at
FROM org_fiscal_cash e
WHERE e.org_id=sqlc.arg(org_id)::text::uuid
 AND e.reference_digest<>'' AND e.reference_digest=ANY(sqlc.arg(digests)::text[])
 AND e.original_id IS NULL AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND NOT EXISTS (
   SELECT 1 FROM org_fiscal_cash f WHERE f.org_id=e.org_id
    AND f.original_id=e.operation_id AND f.recorded_at<=sqlc.arg(as_of)::timestamptz
 );

-- name: LimitFiscalRead :exec
-- Local to the current transaction or savepoint (B-BR-FIS-192).
SELECT set_config('statement_timeout',sqlc.arg(timeout)::text,true);
