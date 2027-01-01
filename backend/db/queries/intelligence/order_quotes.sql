-- name: KeepEarlierQuote :exec
-- The server before schema 000701 kept only the last quote, on the order. A new
-- quote would overwrite it, so it enters the history first, without an author.
INSERT INTO org_work_order_quotes(org_id,work_order_id,order_revision,position,selected,supplier_id,total_cents,valid_until)
SELECT w.org_id,w.id,w.revision,1,true,w.supplier_id,w.selected_quote_cents,w.quote_valid_until
FROM org_work_orders w LEFT JOIN LATERAL (
 SELECT x.supplier_id,x.total_cents,x.valid_until FROM org_work_order_quotes x
 WHERE x.org_id=w.org_id AND x.work_order_id=w.id AND x.selected ORDER BY x.order_revision DESC LIMIT 1
) q ON true
WHERE w.org_id=sqlc.arg(org_id)::text::uuid AND w.id=sqlc.arg(work_order_id)::text::uuid AND w.selected_quote_cents IS NOT NULL
 AND (q.supplier_id,q.total_cents,q.valid_until) IS DISTINCT FROM (w.supplier_id,w.selected_quote_cents,w.quote_valid_until);

-- name: RecordQuote :exec
INSERT INTO org_work_order_quotes(org_id,work_order_id,order_revision,position,selected,supplier_id,total_cents,valid_until,offer,recorded_by)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(work_order_id)::text::uuid,sqlc.arg(order_revision),sqlc.arg(position),sqlc.arg(selected),
 NULLIF(sqlc.arg(supplier_id)::text,'')::uuid,sqlc.arg(total_cents),sqlc.narg(valid_until),sqlc.narg(offer),sqlc.arg(member_id)::text::uuid);
