-- name: FiscalOrderPaymentFace :one
-- B-BR-FIS-279. The caller has already recorded the header in this transaction.
SELECT total_centavos FROM org_fiscal_orders
WHERE org_id=sqlc.arg(org_id)::text::uuid AND order_id=sqlc.arg(order_id)::text::uuid;

-- name: FiscalRecordOrderPayment :exec
-- Retain the card type on the order alongside the cash settlement.
INSERT INTO org_fiscal_order_payments(org_id,order_id,payment_no,method,amount_centavos,cash_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(order_id)::text::uuid,sqlc.arg(payment_no),
 sqlc.arg(method),sqlc.arg(amount_centavos),sqlc.arg(cash_id)::text::uuid);
