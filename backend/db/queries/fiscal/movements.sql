-- name: FiscalCashMovements :many
-- B-BR-FIS-043. Only the first page needs a monthly aggregate. Apply
-- continuation limits before the window and look up at most 51 sources.
-- Follow-ups have no month restriction; the original event sets the month.
WITH movements AS (
 SELECT c.org_id,c.operation_id,c.entry_id,c.kind,c.original_id,c.amount_centavos,
  COALESCE(c.principal_centavos,0)::bigint AS principal_centavos,c.interest_centavos,c.discount_centavos,c.fee_centavos,c.write_off_reason,
  c.direction,c.method,c.recorded_at,c.reporting_day,c.occurred_on,COALESCE(c.statement_centavos,0) AS statement_centavos,
  (m.original_id IS NOT NULL AND r.original_id IS NULL)::boolean AS matched,
  (r.original_id IS NOT NULL)::boolean AS reversed,
  (c.kind IN ('SETTLE','REFUND') AND m.original_id IS NULL AND r.original_id IS NULL)::boolean AS pending
 FROM org_fiscal_cash c
 LEFT JOIN org_fiscal_cash m ON m.org_id=c.org_id AND m.original_id=c.operation_id
  AND m.kind='MATCH' AND m.recorded_at<=sqlc.arg(as_of)::timestamptz
 LEFT JOIN org_fiscal_cash r ON r.org_id=c.org_id AND r.original_id=c.operation_id
  AND r.kind='REVERSE' AND r.recorded_at<=sqlc.arg(as_of)::timestamptz
 WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.kind<>'MATCH' AND c.amount_centavos>0
  AND c.reporting_day>=sqlc.arg(month_start)::date
  AND c.reporting_day<(sqlc.arg(month_start)::date+INTERVAL '1 month')::date
  AND c.recorded_at<=sqlc.arg(as_of)::timestamptz
  AND (sqlc.arg(every)::boolean OR EXISTS(SELECT 1 FROM org_fiscal_entries s WHERE s.org_id=c.org_id
   AND s.operation_id=c.entry_id AND s.establishment_id=sqlc.arg(establishment_id)::text::uuid))
  AND (c.reporting_day,c.recorded_at,c.operation_id)<
      (sqlc.arg(before_day)::text::date,sqlc.arg(before_at)::timestamptz,sqlc.arg(before_id)::text::uuid)
  AND (sqlc.arg(method)::text='' OR c.method=sqlc.arg(method)::text)
  AND (sqlc.arg(direction)::text='' OR c.direction=sqlc.arg(direction)::text)
  AND (NOT sqlc.arg(pending_only)::boolean OR
   (c.kind IN ('SETTLE','REFUND') AND m.original_id IS NULL AND r.original_id IS NULL))
 ORDER BY c.reporting_day DESC,c.recorded_at DESC,c.operation_id DESC
 LIMIT CASE WHEN sqlc.arg(continuation)::boolean THEN 51 END
), page AS (
 SELECT *,
  COALESCE(sum(amount_centavos) FILTER(WHERE direction='IN') OVER (),0) AS incoming,
  COALESCE(sum(amount_centavos) FILTER(WHERE direction='OUT') OVER (),0) AS outgoing,
  (count(*) FILTER(WHERE pending) OVER ())::bigint AS unmatched
 FROM movements
 ORDER BY reporting_day DESC,recorded_at DESC,operation_id DESC LIMIT 51
)
SELECT p.entry_id::text AS entry_id,e.kind AS entry_kind,e.sku,
 to_char(e.reporting_day,'YYYY-MM-DD')::text AS origin_day,
 to_char(p.reporting_day,'YYYY-MM-DD')::text AS movement_day,
 p.operation_id::text AS operation_id,p.kind,COALESCE(p.original_id::text,'')::text AS original_id,
 p.principal_centavos::bigint AS principal_centavos,p.interest_centavos,p.discount_centavos,p.fee_centavos,p.write_off_reason,
 p.amount_centavos,p.direction,p.method,p.recorded_at,COALESCE(to_char(p.occurred_on,'YYYY-MM-DD'),'')::text AS occurred_on,p.matched,p.reversed,p.statement_centavos::bigint AS statement_centavos,
 p.incoming::text AS inflow,p.outgoing::text AS outflow,(p.incoming-p.outgoing)::text AS net,p.unmatched
FROM page p JOIN org_fiscal_entries e ON e.org_id=p.org_id AND e.operation_id=p.entry_id
ORDER BY p.reporting_day DESC,p.recorded_at DESC,p.operation_id DESC;
