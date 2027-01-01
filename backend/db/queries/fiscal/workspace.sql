-- name: FiscalBalance :one
-- A mutation holds the exclusive organization root lock through commit.
SELECT unit,sequence_no,quantity_after,value_after FROM org_fiscal_entries
WHERE org_id=sqlc.arg(org_id)::text::uuid AND establishment_id=sqlc.arg(establishment_id)::text::uuid AND sku=sqlc.arg(sku)
ORDER BY sequence_no DESC LIMIT 1;

-- name: FiscalUnitInUse :one
-- A return is a real event in the old unit, so only full reversals free it.
-- An item has one unit in the whole company (B-BR-FIS-203).
SELECT EXISTS(SELECT 1 FROM org_fiscal_entries e
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.sku=sqlc.arg(sku) AND e.kind<>'REVERSAL'
 AND e.unit=ANY(array_remove(ARRAY['KG','L','M','UN'],sqlc.arg(unit)::text))
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id AND r.kind='REVERSAL')) AS other_unit;

-- name: FiscalItemUnit :one
-- The unit of an item in the whole company, whichever place holds it. Two
-- commands never share an instant, so the latest movement decides.
SELECT u.unit::text AS unit FROM unnest(ARRAY['KG','L','M','UN']) AS u(unit)
CROSS JOIN LATERAL (SELECT e.recorded_at FROM org_fiscal_entries e WHERE e.org_id=sqlc.arg(org_id)::text::uuid
 AND e.sku=sqlc.arg(sku) AND e.unit=u.unit ORDER BY e.recorded_at DESC LIMIT 1) last
ORDER BY last.recorded_at DESC LIMIT 1;

-- name: FiscalItemInUse :one
-- B-BR-FIS-130, 141. Check after the purchase to undo, or from zero for an opening.
SELECT EXISTS(SELECT 1 FROM org_fiscal_entries e
 WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid AND e.sku=sqlc.arg(sku)
 AND e.sequence_no>sqlc.arg(after_sequence)::bigint AND e.kind<>'REVERSAL'
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id AND r.kind='REVERSAL')) AS in_use;

-- name: FiscalLatestDay :one
-- B-BR-FIS-145. An undone movement and its reversal cancel out exactly.
SELECT COALESCE(to_char(max(e.reporting_day),'YYYY-MM-DD'),'')::text AS latest FROM org_fiscal_entries e
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid AND e.sku=sqlc.arg(sku) AND e.kind<>'REVERSAL'
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id AND r.kind='REVERSAL');

-- name: FiscalCounted :one
-- B-BR-FIS-145. An active count or opening already holds every earlier fact
-- of the item in its establishment. An undone one no longer does.
SELECT COALESCE(to_char(max(e.reporting_day),'YYYY-MM-DD'),'')::text AS latest,COALESCE(max(e.sequence_no),0)::bigint AS sequence_no
FROM org_fiscal_entries e
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid AND e.sku=sqlc.arg(sku)
 AND e.kind IN ('COUNT','OPENING')
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id AND r.kind='REVERSAL');

-- name: FiscalOriginal :one
-- The purchase state comes from its latest correction or the undo of one.
SELECT e.establishment_id::text AS establishment_id,COALESCE(e.transfer_id::text,'')::text AS transfer_id,
 e.sku,e.unit,e.sequence_no,e.kind,to_char(e.reporting_day,'YYYY-MM-DD')::text AS reporting_day,e.quantity_before,e.value_before,e.quantity_after,e.value_after,
 EXISTS(SELECT 1 FROM org_fiscal_order_lines l WHERE l.org_id=e.org_id AND l.sale_id=e.operation_id) AS in_order,
 e.revenue,e.cost,e.expense,e.adjustment,e.opening,COALESCE(e.corrects_id::text,'')::text AS corrects_id,
 COALESCE(e.acquired_quantity,0)::bigint AS acquired_quantity,COALESCE(e.acquired_value,0)::bigint AS acquired_value,
 COALESCE((SELECT a.acquired_quantity FROM org_fiscal_entries a WHERE a.org_id=e.org_id
  AND a.corrects_id=COALESCE(e.corrects_id,e.operation_id) ORDER BY a.sequence_no DESC LIMIT 1),e.quantity_after-e.quantity_before)::bigint AS current_quantity,
 COALESCE((SELECT a.acquired_value FROM org_fiscal_entries a WHERE a.org_id=e.org_id
  AND a.corrects_id=COALESCE(e.corrects_id,e.operation_id) ORDER BY a.sequence_no DESC LIMIT 1),e.value_after-e.value_before)::bigint AS current_value,
 (SELECT count(*) FILTER(WHERE a.kind='CORRECTION')-count(*) FILTER(WHERE a.kind='REVERSAL') FROM org_fiscal_entries a
  WHERE a.org_id=e.org_id AND a.corrects_id=COALESCE(e.corrects_id,e.operation_id))::bigint AS active_corrections,
 EXISTS(SELECT 1 FROM org_fiscal_entries a WHERE a.org_id=e.org_id AND a.corrects_id=COALESCE(e.corrects_id,e.operation_id)
  AND a.kind IN ('CUSTOMER_RETURN','SUPPLIER_RETURN')) AS returned,
 COALESCE((SELECT a.acquired_quantity FROM org_fiscal_entries a WHERE a.org_id=e.org_id AND a.corrects_id=e.operation_id
  AND a.kind IN ('CORRECTION','REVERSAL') ORDER BY a.sequence_no DESC LIMIT 1),e.quantity_after-e.quantity_before)::bigint AS basis_quantity,
 COALESCE((SELECT a.acquired_value FROM org_fiscal_entries a WHERE a.org_id=e.org_id AND a.corrects_id=e.operation_id
  AND a.kind IN ('CORRECTION','REVERSAL') ORDER BY a.sequence_no DESC LIMIT 1),e.value_after-e.value_before)::bigint AS basis_value,
 EXISTS(SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=e.org_id AND r.original_id=e.operation_id) AS corrected
FROM org_fiscal_entries e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.operation_id=sqlc.arg(id)::text::uuid;

-- name: FiscalPost :exec
INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,original_id,
 quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone,expense_category,
 corrects_id,acquired_quantity,acquired_value,opening,occurred_on,establishment_id,transfer_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(sku),sqlc.arg(unit),sqlc.arg(sequence_no),sqlc.arg(kind),NULLIF(sqlc.arg(original_id)::text,'')::uuid,
 sqlc.arg(quantity_before),sqlc.arg(value_before),sqlc.arg(quantity_after),sqlc.arg(value_after),
 sqlc.arg(revenue),sqlc.arg(cost),sqlc.arg(expense),sqlc.arg(adjustment),sqlc.arg(recorded_at),sqlc.arg(reporting_day)::text::date,sqlc.arg(reporting_zone),sqlc.arg(expense_category),
 NULLIF(sqlc.arg(corrects_id)::text,'')::uuid,
 CASE WHEN sqlc.arg(corrects_id)::text<>'' THEN sqlc.arg(acquired_quantity)::bigint END,
 CASE WHEN sqlc.arg(corrects_id)::text<>'' THEN sqlc.arg(acquired_value)::bigint END,sqlc.arg(opening)::bigint,NULLIF(sqlc.arg(occurred_on)::text,'')::date,
 sqlc.arg(establishment_id)::text::uuid,NULLIF(sqlc.arg(transfer_id)::text,'')::uuid);

-- name: FiscalTransferSides :many
-- Both sides of one transfer, origin first (B-BR-FIS-206).
-- A later active movement blocks the undo even when the balance came back.
SELECT e.operation_id::text AS operation_id,e.establishment_id::text AS establishment_id,
 EXISTS(SELECT 1 FROM org_fiscal_entries m
  WHERE m.org_id=e.org_id AND m.establishment_id=e.establishment_id AND m.sku=e.sku AND m.sequence_no>e.sequence_no
  AND m.kind<>'REVERSAL' AND NOT EXISTS(SELECT 1 FROM org_fiscal_entries r
   WHERE r.org_id=m.org_id AND r.original_id=m.operation_id AND r.kind='REVERSAL')) AS moved
FROM org_fiscal_entries e
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.transfer_id=sqlc.arg(transfer_id)::text::uuid
ORDER BY e.quantity_after-e.quantity_before LIMIT 3;

-- name: FiscalDefaultEstablishment :one
SELECT establishment_id::text AS establishment_id FROM org_fiscal_default_establishments WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: FiscalSetDefaultEstablishment :exec
INSERT INTO org_fiscal_default_establishments(org_id,establishment_id,operation_id,actor_membership_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(establishment_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: FiscalUsedEstablishments :many
-- Which of these withdrawn establishments still have postings.
SELECT p.id::text AS id FROM unnest(sqlc.arg(ids)::text[]::uuid[]) AS p(id)
WHERE EXISTS(SELECT 1 FROM org_fiscal_entries e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.establishment_id=p.id);

-- name: FiscalDraft :exec
INSERT INTO org_fiscal_drafts(org_id,operation_id,actor_membership_id,sale_id,model,recorded_at,reporting_day,reporting_zone,replaces_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(sale_id)::text::uuid,sqlc.arg(model),sqlc.arg(recorded_at),sqlc.arg(reporting_day)::text::date,sqlc.arg(reporting_zone),
 NULLIF(sqlc.arg(replaces_id)::text,'')::uuid);

-- name: FiscalDraftCurrent :one
-- The draft a replacement must name, and whether a numbered job already used
-- it. The organization lock also serializes the reservation of a job.
SELECT d.operation_id::text AS operation_id,d.model,
 EXISTS(SELECT 1 FROM org_audit_events a WHERE a.org_id=d.org_id AND a.target_id=d.operation_id
  AND a.target_type IN ('fiscal.nfe','fiscal.dps')) AS reserved
FROM org_fiscal_drafts d WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.sale_id=sqlc.arg(sale_id)::text::uuid
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id);

-- name: FiscalDraftEstablishment :one
SELECT e.establishment_id::text AS establishment_id FROM org_fiscal_drafts d
JOIN org_fiscal_entries e ON e.org_id=d.org_id AND e.operation_id=d.sale_id
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.operation_id=sqlc.arg(draft_id)::text::uuid;

-- name: FiscalWatermark :one
-- The organization lock serializes all postings. Carry the last committed
-- instant across pages, even during a clock regression. Epoch marks an empty ledger.
SELECT clock_timestamp()::timestamptz AS at_time, greatest('epoch'::timestamptz,
 (SELECT max(recorded_at) FROM org_fiscal_entries WHERE org_id=sqlc.arg(org_id)::text::uuid),
 (SELECT max(recorded_at) FROM org_fiscal_drafts WHERE org_id=sqlc.arg(org_id)::text::uuid),
 (SELECT max(recorded_at) FROM org_fiscal_schedules WHERE org_id=sqlc.arg(org_id)::text::uuid),
 (SELECT max(recorded_at) FROM org_fiscal_cash WHERE org_id=sqlc.arg(org_id)::text::uuid)
)::timestamptz AS last_post;

-- name: FiscalItems :many
SELECT DISTINCT ON (sku) sku,unit,sequence_no,quantity_after,value_after FROM org_fiscal_entries
WHERE org_id=sqlc.arg(org_id)::text::uuid AND establishment_id=sqlc.arg(establishment_id)::text::uuid
 AND sku<>'' AND sku>sqlc.arg(after_sku)::text
 AND recorded_at<=sqlc.arg(as_of)::timestamptz
ORDER BY sku,sequence_no DESC LIMIT 101;

-- name: FiscalRecent :many
-- A linked fact can appear on a different page from its source. Bind
-- eligibility to the same watermark as the independent draft list.
SELECT e.operation_id::text AS operation_id,e.sku,e.unit,e.kind,e.expense_category,
 COALESCE(l.order_id::text,'')::text AS document_id,COALESCE(l.line_no,0)::integer AS line_number,COALESCE(e.original_id::text,'')::text AS original_id,COALESCE(e.transfer_id::text,'')::text AS transfer_id,
 e.quantity_before,e.value_before,e.quantity_after,e.value_after,e.revenue,e.cost,e.expense,e.adjustment,e.opening,e.recorded_at,COALESCE(to_char(e.occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,
 EXISTS(SELECT 1 FROM org_fiscal_entries c WHERE c.org_id=e.org_id AND c.original_id=e.operation_id
   AND c.recorded_at<=sqlc.arg(as_of)::timestamptz) AS corrected,
 COALESCE(e.corrects_id::text,'')::text AS corrects_id,
 (a.operation_id IS NOT NULL)::boolean AS adjusted,
 (e.kind IN ('SALE','PURCHASE','CORRECTION') AND EXISTS(
  SELECT 1 FROM org_fiscal_entries x WHERE x.org_id=e.org_id AND x.corrects_id=COALESCE(e.corrects_id,e.operation_id)
   AND x.kind IN ('CUSTOMER_RETURN','SUPPLIER_RETURN') AND x.recorded_at<=sqlc.arg(as_of)::timestamptz))::boolean AS returned,
 COALESCE(a.acquired_quantity,0)::bigint AS acquired_quantity,COALESCE(a.acquired_value,0)::bigint AS acquired_value,
 COALESCE((SELECT d.model FROM org_fiscal_drafts d WHERE d.org_id=e.org_id AND d.sale_id=e.operation_id
   AND d.recorded_at<=sqlc.arg(as_of)::timestamptz ORDER BY d.recorded_at DESC LIMIT 1),'')::text AS draft_model
FROM org_fiscal_entries e
LEFT JOIN org_fiscal_order_lines l ON l.org_id=e.org_id AND l.sale_id=e.operation_id
LEFT JOIN LATERAL (SELECT x.operation_id,x.acquired_quantity,x.acquired_value FROM org_fiscal_entries x
  WHERE x.org_id=e.org_id AND x.corrects_id=e.operation_id AND x.recorded_at<=sqlc.arg(as_of)::timestamptz
  ORDER BY x.sequence_no DESC LIMIT 1) a ON e.kind IN ('PURCHASE','SALE')
-- Only the finance reads show the cash balance or its reversal.
WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.establishment_id=sqlc.arg(establishment_id)::text::uuid AND e.kind<>'OPENING_CASH'
 AND NOT (e.kind='REVERSAL' AND e.opening<0 AND EXISTS(SELECT 1 FROM org_fiscal_entries o
  WHERE o.org_id=e.org_id AND o.operation_id=e.original_id AND o.kind='OPENING_CASH')) AND e.recorded_at<=sqlc.arg(as_of)::timestamptz
 AND (e.recorded_at,e.operation_id)<(sqlc.arg(before_at)::timestamptz,sqlc.arg(before_id)::text::uuid)
ORDER BY e.recorded_at DESC,e.operation_id DESC LIMIT 101;

-- name: FiscalDrafts :many
SELECT d.operation_id::text AS operation_id,d.sale_id::text AS sale_id,d.model,d.recorded_at,
 COALESCE((SELECT o.order_id::text FROM org_fiscal_orders o WHERE o.org_id=d.org_id AND o.draft_id=d.operation_id),'')::text AS document_id
FROM org_fiscal_drafts d WHERE d.org_id=sqlc.arg(org_id)::text::uuid
 AND EXISTS (SELECT 1 FROM org_fiscal_entries s WHERE s.org_id=d.org_id AND s.operation_id=d.sale_id AND s.establishment_id=sqlc.arg(establishment_id)::text::uuid)
 AND (d.recorded_at,d.operation_id)<(sqlc.arg(before_at)::timestamptz,sqlc.arg(before_id)::text::uuid)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines l JOIN org_fiscal_entries c
   ON c.org_id=l.org_id AND c.corrects_id=l.sale_id AND c.kind='CUSTOMER_RETURN'
   WHERE l.org_id=d.org_id AND l.order_id=d.sale_id AND c.recorded_at<=sqlc.arg(as_of)::timestamptz)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_entries c WHERE c.org_id=d.org_id AND (c.original_id=d.sale_id OR c.corrects_id=d.sale_id AND c.kind='CUSTOMER_RETURN')
  AND c.recorded_at<=sqlc.arg(as_of)::timestamptz)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id AND n.recorded_at<=sqlc.arg(as_of)::timestamptz)
ORDER BY d.recorded_at DESC,d.operation_id DESC LIMIT 101;

-- name: FiscalReport :one
-- Half-open local calendar boundaries. SUM(bigint) is numeric. Preserve
-- exact totals as decimal strings all the way to the browser.
WITH bounds AS (
 SELECT sqlc.arg(org_id)::text::uuid AS org_id, sqlc.arg(month_start)::date AS since,
  (sqlc.arg(month_start)::date + INTERVAL '1 month')::date AS until_at
), totals AS (
 SELECT COUNT(*) AS entries,COUNT(*) FILTER(WHERE e.kind IN ('SALE','SERVICE')) AS sales,
  COALESCE(sum(e.revenue),0) AS revenue,COALESCE(sum(e.cost),0) AS cost,
  COALESCE(sum(e.expense),0) AS expense,COALESCE(sum(e.adjustment),0) AS adjustment
 FROM org_fiscal_entries e JOIN bounds b ON b.org_id=e.org_id
 WHERE e.reporting_day>=b.since AND e.reporting_day<b.until_at AND (sqlc.arg(every)::boolean OR e.establishment_id=sqlc.arg(establishment_id)::text::uuid)
), buckets AS (
 -- Gate the second scan on the opt-in flag. Read amounts and original
 -- classifications in the same statement snapshot as the result.
 SELECT CASE WHEN COALESCE(src.kind,e.kind)='WITHDRAWAL' THEN 'STOCK_CONSUMPTION'
             ELSE COALESCE(NULLIF(COALESCE(src.expense_category,e.expense_category),''),'UNCLASSIFIED')
        END AS category,
   sum(greatest(e.expense,0)) AS charges, sum(greatest(-e.expense,0)) AS reversed
 FROM org_fiscal_entries e JOIN bounds b ON b.org_id=e.org_id
 LEFT JOIN org_fiscal_entries src ON e.kind='REVERSAL' AND src.org_id=e.org_id AND src.operation_id=e.original_id
 WHERE sqlc.arg(include_expenses)::boolean AND (sqlc.arg(every)::boolean OR e.establishment_id=sqlc.arg(establishment_id)::text::uuid)
   AND e.reporting_day>=b.since AND e.reporting_day<b.until_at
   AND e.kind IN ('EXPENSE','WITHDRAWAL','REVERSAL') AND COALESCE(src.kind,e.kind) IN ('EXPENSE','WITHDRAWAL')
 GROUP BY 1
)
SELECT t.entries,
 -- A document counts once, however many products it has (B-BR-FIS-278).
 (t.sales-(SELECT COALESCE(sum(o.line_count-1),0) FROM org_fiscal_orders o JOIN org_fiscal_entries f ON f.org_id=o.org_id AND f.operation_id=o.order_id
  WHERE o.org_id=b.org_id AND f.reporting_day>=b.since AND f.reporting_day<b.until_at
  AND (sqlc.arg(every)::boolean OR o.establishment_id=sqlc.arg(establishment_id)::text::uuid)))::bigint AS sales,
 t.revenue::text AS revenue,t.cost::text AS cost,t.expense::text AS expense,t.adjustment::text AS adjustment,
 (t.revenue-t.cost-t.expense+t.adjustment)::text AS result,
 (SELECT count(*) FROM org_fiscal_drafts d WHERE d.org_id=b.org_id AND d.reporting_day>=b.since AND d.reporting_day<b.until_at
  AND (sqlc.arg(every)::boolean OR EXISTS (SELECT 1 FROM org_fiscal_entries s WHERE s.org_id=d.org_id AND s.operation_id=d.sale_id
   AND s.establishment_id=sqlc.arg(establishment_id)::text::uuid))
  AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines l JOIN org_fiscal_entries c
   ON c.org_id=l.org_id AND c.corrects_id=l.sale_id AND c.kind='CUSTOMER_RETURN'
   WHERE l.org_id=d.org_id AND l.order_id=d.sale_id)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_entries c WHERE c.org_id=d.org_id AND (c.original_id=d.sale_id OR c.corrects_id=d.sale_id AND c.kind='CUSTOMER_RETURN'))
  AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id))::bigint AS open_drafts,
 (SELECT COALESCE(json_agg(json_build_object(
    'category',category,'charges_centavos',charges::text,'reversed_centavos',reversed::text,
    'net_centavos',(charges-reversed)::text) ORDER BY category COLLATE "C"),'[]'::json)
    FROM buckets)::text AS expense_breakdown
FROM bounds b CROSS JOIN totals t;

-- name: FiscalReviewService :one
-- This read checks the current source under the organization lock. A
-- correction after the overview watermark already invalidates the draft.
SELECT d.sale_id::text AS sale_id, e.revenue, statement_timestamp()::timestamptz AS review_at,
 to_char(statement_timestamp() AT TIME ZONE 'America/Cuiaba', 'YYYY-MM-DD')::text AS review_day
FROM org_fiscal_drafts d
JOIN org_fiscal_entries e ON e.org_id=d.org_id AND e.operation_id=d.sale_id
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.operation_id=sqlc.arg(draft_id)::text::uuid
 AND d.model='NFSE' AND e.kind='SERVICE'
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=d.org_id AND r.original_id=d.sale_id);
