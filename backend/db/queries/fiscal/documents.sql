-- name: ReserveFiscalDocument :exec
-- B-BR-FIS-244. Once per operation, in the transaction of the reservation.
INSERT INTO org_fiscal_documents(org_id,operation_id,term_start,term_end,plan)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(term_start),sqlc.arg(term_end),sqlc.arg(plan));

-- name: FiscalDocumentUse :one
-- The journal decides what a reservation is worth. One without a state still
-- holds its place, because unknown never frees an allowance.
SELECT count(*) FILTER (WHERE s.state='MATCHED')::bigint AS confirmed,
 count(*) FILTER (WHERE s.state IS NULL OR s.state NOT IN ('MATCHED','REJECTED','ABANDONED'))::bigint AS pending
FROM org_fiscal_documents d
LEFT JOIN LATERAL (SELECT e.state FROM org_fiscal_document_states e
 WHERE e.org_id=d.org_id AND e.operation_id=d.operation_id ORDER BY e.revision DESC LIMIT 1) s ON true
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.term_start=sqlc.arg(term_start);

-- name: FiscalJournalStatus :many
-- B-BR-FIS-246. Counts of the redacted copy. No row names an attempt.
SELECT l.kind,l.state,count(*)::bigint AS attempts,min(l.recorded_at)::timestamptz AS oldest
FROM (SELECT DISTINCT ON (s.operation_id) s.kind,s.state,s.recorded_at FROM org_fiscal_document_states s
 WHERE s.org_id=sqlc.arg(org_id)::text::uuid ORDER BY s.operation_id,s.revision DESC) l
GROUP BY l.kind,l.state;
