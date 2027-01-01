-- name: FiscalCreateOrder :exec
INSERT INTO org_fiscal_orders(org_id,order_id,establishment_id,draft_id,external_number,model,
 discount_centavos,freight_centavos,total_centavos,line_count,payment_count)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(order_id)::text::uuid,sqlc.arg(establishment_id)::text::uuid,
 sqlc.arg(draft_id)::text::uuid,sqlc.arg(external_number),sqlc.arg(model),sqlc.arg(discount_centavos),
 sqlc.arg(freight_centavos),sqlc.arg(total_centavos),sqlc.arg(line_count),sqlc.arg(payment_count));

-- name: FiscalCreateOrderLine :exec
INSERT INTO org_fiscal_order_lines(org_id,order_id,line_no,sale_id,gross_centavos,discount_centavos,freight_centavos)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(order_id)::text::uuid,sqlc.arg(line_no),
 sqlc.arg(sale_id)::text::uuid,sqlc.arg(gross_centavos),sqlc.arg(discount_centavos),sqlc.arg(freight_centavos));
