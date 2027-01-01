-- name: FindingRules :one
SELECT duplicate_window_minutes,max_speed_kmh,tank_tolerance_percent,outlier_threshold_percent,min_sample_intervals,
 price_threshold_percent,price_min_diff_cents,reference_source,
 ARRAY(SELECT jsonb_array_elements_text(enabled_types_json))::text[] AS enabled
FROM org_finding_settings WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: FindingSettings :one
SELECT duplicate_window_minutes,max_speed_kmh,tank_tolerance_percent,outlier_threshold_percent,doc_quantity_tolerance_percent,
 doc_date_tolerance_days,price_threshold_percent,price_min_diff_cents,late_entry_days,min_sample_intervals,missing_reading_days,reference_source,revision,
 ARRAY(SELECT jsonb_array_elements_text(enabled_types_json))::text[] AS enabled
FROM org_finding_settings WHERE org_id=sqlc.arg(org_id)::text::uuid;

-- name: MinimumSample :one
-- BR-KPI-016. The closed intervals that a rate needs to be a full sample.
SELECT COALESCE((SELECT min_sample_intervals FROM org_finding_settings WHERE org_id=sqlc.arg(org_id)::text::uuid),3)::int AS intervals;

-- name: FindingRecordInstant :one
-- The instant of the record that a question names, for a run over it alone.
SELECT occurred_at FROM org_fuelings WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(record_id)::text::uuid AND NOT sqlc.arg(reading)::boolean
UNION ALL
SELECT occurred_at FROM org_meter_readings WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(record_id)::text::uuid AND sqlc.arg(reading)::boolean
UNION ALL
SELECT occurred_at FROM org_expenses WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(record_id)::text::uuid AND NOT sqlc.arg(reading)::boolean;

-- name: LastFindingRun :one
SELECT started_at FROM org_finding_runs WHERE org_id=sqlc.arg(org_id)::text::uuid AND state='COMPLETED' ORDER BY started_at DESC LIMIT 1;

-- name: FindingSourcesChanged :one
-- Whether anything a detector reads was stored since the last run.
SELECT (EXISTS(SELECT 1 FROM org_fueling_review_entries e WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_meter_readings r WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.received_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_meter_reading_states s WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND s.recorded_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_document_links l WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind IN('FUELING','EXPENSE') AND l.created_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_document_evidence ev WHERE ev.org_id=sqlc.arg(org_id)::text::uuid AND ev.recorded_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_document_balances b WHERE b.org_id=sqlc.arg(org_id)::text::uuid AND b.created_at>=sqlc.arg(since))
 OR EXISTS(SELECT 1 FROM org_finding_settings c WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.updated_at>=sqlc.arg(since)))::boolean AS changed;

-- name: FindingWindowStart :one
-- The recent window grows to reach a record that was accepted late, one that
-- got a receipt late and the oldest difference that still waits for a decision.
SELECT GREATEST(sqlc.arg(floor)::timestamptz,LEAST(sqlc.arg(recent)::timestamptz,
 (SELECT min(f.occurred_at) FROM org_fueling_review_entries e JOIN org_fuelings f ON (f.org_id,f.id)=(e.org_id,e.fueling_id)
  WHERE e.org_id=sqlc.arg(org_id)::text::uuid AND e.recorded_at>=sqlc.arg(since)),
 (SELECT min(f.occurred_at) FROM org_document_links l JOIN org_fuelings f ON (f.org_id,f.id)=(l.org_id,l.fueling_id)
  WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind='FUELING' AND l.created_at>=sqlc.arg(since)),
 (SELECT min(f.occurred_at) FROM org_document_evidence ev JOIN org_document_links l ON (l.org_id,l.document_id)=(ev.org_id,ev.document_id) AND l.target_kind='FUELING'
  JOIN org_fuelings f ON (f.org_id,f.id)=(l.org_id,l.fueling_id)
  WHERE ev.org_id=sqlc.arg(org_id)::text::uuid AND ev.recorded_at>=sqlc.arg(since)),
 (SELECT min(f.occurred_at) FROM org_document_balances b JOIN org_document_links l ON (l.org_id,l.document_id)=(b.org_id,b.document_id) AND l.target_kind='FUELING'
  JOIN org_fuelings f ON (f.org_id,f.id)=(l.org_id,l.fueling_id)
  WHERE b.org_id=sqlc.arg(org_id)::text::uuid AND b.created_at>=sqlc.arg(since)),
 (SELECT min((d.evidence_json->>'occurred_at')::timestamptz) FROM org_findings d
  WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.state IN('OPEN','IN_REVIEW'))))::timestamptz AS starts_at;

-- name: RepeatedFuelings :many
-- FT-001. Two accepted fuelings with the same vehicle, product, quantity and
-- total inside the window; a rejected or voided one no longer counts. A pair
-- that a person kept is not asked again. Each later fueling is one row, with
-- the nearest earlier one, so the limit counts questions and not pairs.
WITH accepted AS (
 SELECT f.org_id,f.id,f.asset_id,f.product,f.unit,f.occurred_at,f.author_membership_id,f.unit_id,f.cost_centre_id,h.revision,
  COALESCE(h.corrected_quantity,f.quantity) AS quantity,COALESCE(h.corrected_paid_centavos,f.paid_centavos) AS paid
 FROM org_fuelings f JOIN LATERAL (
  SELECT a.state,a.revision,a.corrected_quantity,a.corrected_paid_centavos FROM org_fueling_review_entries a
  WHERE (a.org_id,a.fueling_id)=(f.org_id,f.id) ORDER BY a.sequence DESC LIMIT 1
 ) h ON h.state NOT IN('REJECTED','CANCELLED','VOIDED')
 WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.occurred_at<sqlc.arg(ends_at)
  AND f.occurred_at>=sqlc.arg(starts_at)::timestamptz-make_interval(mins=>sqlc.arg(window_minutes)::int)
)
SELECT DISTINCT ON(b.occurred_at,b.id) a.id::text AS first_id,b.id::text AS second_id,b.asset_id::text AS asset_id,b.author_membership_id::text AS author_id,
 COALESCE(b.unit_id::text,'')::text AS unit_id,COALESCE(b.cost_centre_id::text,'')::text AS cost_centre_id,
 a.occurred_at AS first_at,b.occurred_at AS second_at,b.product,b.quantity::bigint AS quantity,b.paid::bigint AS paid
FROM accepted a JOIN accepted b ON (a.asset_id,a.product,a.unit,a.quantity,a.paid)=(b.asset_id,b.product,b.unit,b.quantity,b.paid)
 AND (a.occurred_at,a.id)<(b.occurred_at,b.id) AND b.occurred_at-a.occurred_at<=make_interval(mins=>sqlc.arg(window_minutes)::int)
WHERE b.occurred_at>=sqlc.arg(starts_at)::timestamptz AND NOT EXISTS (
 SELECT 1 FROM org_fueling_duplicate_decisions d WHERE d.org_id=a.org_id AND (d.fueling_id,d.other_id)=(LEAST(a.id,b.id),GREATEST(a.id,b.id))
  AND (d.revision,d.other_revision)=(CASE WHEN a.id<b.id THEN a.revision ELSE b.revision END,CASE WHEN a.id<b.id THEN b.revision ELSE a.revision END))
ORDER BY b.occurred_at DESC,b.id,a.occurred_at DESC,a.id DESC LIMIT sqlc.arg(row_limit);

-- name: SharedReceipts :many
-- FT-001. Two accepted fuelings that carry the same receipt: one document, or
-- two stored files with the same bytes (B-BR-EMP-843), at any distance in time.
-- Two products of one vehicle inside the window are one stop that shares its
-- receipt (BR-FUEL-001). One row for each later fueling, as above. One invoice
-- may cover every fueling of a month, so the pairs of a receipt are never
-- listed: each later fueling walks back to the nearest one that is a question.
WITH RECURSIVE linked AS (
 SELECT DISTINCT l.org_id,l.target_id AS fueling_id,
  CASE WHEN d.storage_state='STORED' THEN d.original_sha256 ELSE d.id::text END AS receipt
 FROM org_document_links l
 JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
 WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind='FUELING'
 UNION
 SELECT DISTINCT l.org_id,l.target_id AS fueling_id,'fiscal:'||ev.fiscal_access_key AS receipt
 FROM org_document_links l
 JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id) AND d.storage_state='STORED'
 JOIN org_document_evidence ev ON (ev.org_id,ev.document_id)=(d.org_id,d.id) AND ev.fiscal_access_key IS NOT NULL
 WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind='FUELING'
),repeated AS (
 SELECT r.org_id,r.fueling_id,r.receipt FROM (SELECT linked.*,count(*) OVER(PARTITION BY linked.receipt) AS fuelings FROM linked) r WHERE r.fuelings>1
),accepted AS (
 SELECT row_number() OVER(ORDER BY r.receipt,f.occurred_at,f.id) AS place,row_number() OVER(PARTITION BY r.receipt ORDER BY f.occurred_at,f.id)>1 AS follows,
  f.org_id,f.id,f.asset_id,f.product,f.occurred_at,f.author_membership_id,f.unit_id,f.cost_centre_id,h.revision,
  COALESCE(h.corrected_quantity,f.quantity) AS quantity,COALESCE(h.corrected_paid_centavos,f.paid_centavos) AS paid
 FROM repeated r JOIN org_fuelings f ON (f.org_id,f.id)=(r.org_id,r.fueling_id) JOIN LATERAL (
  SELECT a.state,a.revision,a.corrected_quantity,a.corrected_paid_centavos FROM org_fueling_review_entries a
  WHERE (a.org_id,a.fueling_id)=(f.org_id,f.id) ORDER BY a.sequence DESC LIMIT 1
 ) h ON h.state NOT IN('REJECTED','CANCELLED','VOIDED')
 WHERE f.occurred_at<sqlc.arg(ends_at)
),walk AS (
 SELECT b.id,b.asset_id,b.product,b.occurred_at,b.author_membership_id,b.unit_id,b.cost_centre_id,b.revision,b.quantity,b.paid,
  b.id AS first_id,b.occurred_at AS first_at,b.quantity AS first_quantity,b.paid AS first_paid,b.place,b.follows,true AS skipped
 FROM accepted b WHERE b.occurred_at>=sqlc.arg(starts_at)::timestamptz
 UNION ALL
 SELECT b.id,b.asset_id,b.product,b.occurred_at,b.author_membership_id,b.unit_id,b.cost_centre_id,b.revision,b.quantity,b.paid,
  a.id,a.occurred_at,a.quantity,a.paid,a.place,a.follows,
  (a.asset_id=b.asset_id AND a.product<>b.product AND b.occurred_at-a.occurred_at<=make_interval(mins=>sqlc.arg(window_minutes)::int)) OR EXISTS (
   SELECT 1 FROM org_fueling_duplicate_decisions d WHERE d.org_id=a.org_id AND (d.fueling_id,d.other_id)=(LEAST(a.id,b.id),GREATEST(a.id,b.id))
    AND (d.revision,d.other_revision)=(CASE WHEN a.id<b.id THEN a.revision ELSE b.revision END,CASE WHEN a.id<b.id THEN b.revision ELSE a.revision END))
 FROM walk b JOIN accepted a ON a.place=b.place-1 WHERE b.skipped AND b.follows
)
SELECT DISTINCT ON(b.occurred_at,b.id) b.first_id::text AS first_id,b.id::text AS second_id,b.asset_id::text AS asset_id,b.author_membership_id::text AS author_id,
 COALESCE(b.unit_id::text,'')::text AS unit_id,COALESCE(b.cost_centre_id::text,'')::text AS cost_centre_id,
 b.first_at::timestamptz AS first_at,b.occurred_at AS second_at,b.product,b.quantity::bigint AS quantity,b.paid::bigint AS paid,
 b.first_quantity::bigint AS first_quantity,b.first_paid::bigint AS first_paid
FROM walk b WHERE NOT b.skipped
ORDER BY b.occurred_at DESC,b.id,b.first_at DESC,b.first_id LIMIT sqlc.arg(row_limit);

-- name: SharedDocuments :many
-- The receipts that the two fuelings of each pair share, by the same rule.
SELECT p.first_id::text AS first_id,p.second_id::text AS second_id,array_agg(DISTINCT d.id::text ORDER BY d.id::text)::text[] AS document_ids
FROM (SELECT unnest(sqlc.arg(first_ids)::text[]::uuid[]) AS first_id,unnest(sqlc.arg(second_ids)::text[]::uuid[]) AS second_id) p
CROSS JOIN LATERAL (VALUES(p.first_id,p.second_id),(p.second_id,p.first_id)) AS side(own,other)
JOIN org_document_links l ON (l.org_id,l.target_kind,l.target_id)=(sqlc.arg(org_id)::text::uuid,'FUELING',side.own)
JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
LEFT JOIN org_document_evidence ed ON (ed.org_id,ed.document_id)=(d.org_id,d.id)
JOIN org_document_links o ON (o.org_id,o.target_kind,o.target_id)=(l.org_id,'FUELING',side.other)
JOIN org_documents s ON (s.org_id,s.id)=(o.org_id,o.document_id)
LEFT JOIN org_document_evidence es ON (es.org_id,es.document_id)=(s.org_id,s.id)
WHERE s.id=d.id
 OR (s.original_sha256,s.storage_state,d.storage_state)=(d.original_sha256,'STORED','STORED')
 OR (s.storage_state='STORED' AND d.storage_state='STORED' AND ed.fiscal_access_key IS NOT NULL AND ed.fiscal_access_key=es.fiscal_access_key)
GROUP BY p.first_id,p.second_id;

-- name: SuspectReadings :many
-- FT-002. The meter rules marked the reading and nobody decided it yet. The
-- valid readings around it, the fuelings and the trips that use it, and
-- whether one of those trips was approved. The newest ones are chosen first:
-- what stands around a reading is searched for these and no other.
WITH suspect AS MATERIALIZED (
 SELECT r.org_id,r.id,r.meter_id,m.asset_id,m.kind,r.value,r.occurred_at,r.occurred_submicro,r.author_membership_id,r.origin,s.flags
 FROM org_meter_readings r
 JOIN org_meters m ON (m.org_id,m.id)=(r.org_id,r.meter_id)
 JOIN LATERAL (
  SELECT x.state,x.flags FROM org_meter_reading_states x WHERE (x.org_id,x.meter_id,x.reading_id)=(r.org_id,r.meter_id,r.id) ORDER BY x.revision DESC LIMIT 1
 ) s ON s.state='SUSPECT' AND s.flags && ARRAY['READING_BELOW_PREVIOUS','IMPLAUSIBLE_RATE']
 WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.occurred_at>=sqlc.arg(starts_at) AND r.occurred_at<sqlc.arg(ends_at)
 ORDER BY r.occurred_at DESC,r.id LIMIT sqlc.arg(row_limit)
)
SELECT r.id::text AS id,r.asset_id::text AS asset_id,r.kind,r.value,r.occurred_at,r.author_membership_id::text AS author_id,r.origin,r.flags,
 COALESCE(p.id::text,'')::text AS previous_id,COALESCE(p.value,0)::bigint AS previous_value,p.occurred_at AS previous_at,
 COALESCE(n.id::text,'')::text AS next_id,COALESCE(n.value,0)::bigint AS next_value,n.occurred_at AS next_at,
 ARRAY(SELECT f.id::text FROM org_fuelings f WHERE (f.org_id,f.asset_id,f.meter_id,f.reading_id)=(r.org_id,r.asset_id,r.meter_id,r.id) ORDER BY f.id)::text[] AS fueling_ids,
 ARRAY(SELECT t.id::text FROM org_trips t LEFT JOIN org_trip_finishes e ON (e.org_id,e.trip_id)=(t.org_id,t.id)
  WHERE (t.org_id,t.asset_id)=(r.org_id,r.asset_id) AND r.id IN(t.reading_id,e.reading_id) ORDER BY t.id)::text[] AS trip_ids,
 EXISTS(SELECT 1 FROM org_trips t LEFT JOIN org_trip_finishes e ON (e.org_id,e.trip_id)=(t.org_id,t.id)
  CROSS JOIN LATERAL (SELECT h.state FROM org_trip_review_entries h WHERE (h.org_id,h.trip_id)=(t.org_id,t.id) ORDER BY h.sequence DESC LIMIT 1) v
  WHERE (t.org_id,t.asset_id)=(r.org_id,r.asset_id) AND r.id IN(t.reading_id,e.reading_id) AND v.state='APPROVED') AS approved_trip
FROM suspect r
LEFT JOIN LATERAL (
 SELECT q.id,q.value,q.occurred_at FROM org_meter_readings q
 WHERE (q.org_id,q.meter_id)=(r.org_id,r.meter_id) AND (q.occurred_at,q.occurred_submicro,q.id)<(r.occurred_at,r.occurred_submicro,r.id)
  AND org_meter_reading_state(q.org_id,q.meter_id,q.id)='VALID'
 ORDER BY q.occurred_at DESC,q.occurred_submicro DESC,q.id DESC LIMIT 1
) p ON true
LEFT JOIN LATERAL (
 SELECT q.id,q.value,q.occurred_at FROM org_meter_readings q
 WHERE (q.org_id,q.meter_id)=(r.org_id,r.meter_id) AND (q.occurred_at,q.occurred_submicro,q.id)>(r.occurred_at,r.occurred_submicro,r.id)
  AND org_meter_reading_state(q.org_id,q.meter_id,q.id)='VALID'
 ORDER BY q.occurred_at,q.occurred_submicro,q.id LIMIT 1
) n ON true
ORDER BY r.occurred_at DESC,r.id;

-- name: OdometerSpeedCandidates :many
-- FT-002 (BR-FIND-003): consecutive non-voided odometer readings in the same
-- meter segment so the detector can apply the company's max_speed_kmh setting.
WITH ordered AS MATERIALIZED (
 SELECT r.org_id,r.id,r.meter_id,r.segment_id,m.asset_id,r.value,r.occurred_at,r.occurred_submicro,r.author_membership_id,r.origin,
  COALESCE(s.state,r.state) AS current_state,COALESCE(s.flags,'{}'::text[]) AS flags
 FROM org_meter_readings r
 JOIN org_meters m ON (m.org_id,m.id)=(r.org_id,r.meter_id) AND m.kind='ODOMETER'
 LEFT JOIN LATERAL (
  SELECT x.state,x.flags FROM org_meter_reading_states x
  WHERE (x.org_id,x.meter_id,x.reading_id)=(r.org_id,r.meter_id,r.id)
  ORDER BY x.revision DESC LIMIT 1
 ) s ON true
 WHERE r.org_id=sqlc.arg(org_id)::text::uuid
  AND COALESCE(s.state,r.state)<>'VOIDED'
  AND r.occurred_at>=sqlc.arg(starts_at)
  AND r.occurred_at<sqlc.arg(ends_at)
 ORDER BY r.occurred_at DESC,r.id LIMIT sqlc.arg(row_limit)
)
SELECT r.id::text AS id,r.asset_id::text AS asset_id,r.value,r.occurred_at,
 r.author_membership_id::text AS author_id,r.origin,r.flags,
 p.id::text AS previous_id,p.value::bigint AS previous_value,p.occurred_at AS previous_at,
 ARRAY(SELECT f.id::text FROM org_fuelings f WHERE (f.org_id,f.asset_id,f.meter_id,f.reading_id)=(r.org_id,r.asset_id,r.meter_id,r.id) ORDER BY f.id)::text[] AS fueling_ids,
 ARRAY(SELECT t.id::text FROM org_trips t LEFT JOIN org_trip_finishes e ON (e.org_id,e.trip_id)=(t.org_id,t.id)
  WHERE (t.org_id,t.asset_id)=(r.org_id,r.asset_id) AND r.id IN(t.reading_id,e.reading_id) ORDER BY t.id)::text[] AS trip_ids,
 EXISTS(SELECT 1 FROM org_trips t LEFT JOIN org_trip_finishes e ON (e.org_id,e.trip_id)=(t.org_id,t.id)
  CROSS JOIN LATERAL (SELECT h.state FROM org_trip_review_entries h WHERE (h.org_id,h.trip_id)=(t.org_id,t.id) ORDER BY h.sequence DESC LIMIT 1) v
  WHERE (t.org_id,t.asset_id)=(r.org_id,r.asset_id) AND r.id IN(t.reading_id,e.reading_id) AND v.state='APPROVED') AS approved_trip
FROM ordered r
JOIN LATERAL (
 SELECT q.id,q.value,q.occurred_at FROM org_meter_readings q
 WHERE (q.org_id,q.meter_id,q.segment_id)=(r.org_id,r.meter_id,r.segment_id)
  AND (q.occurred_at,q.occurred_submicro,q.id)<(r.occurred_at,r.occurred_submicro,r.id)
  AND org_meter_reading_state(q.org_id,q.meter_id,q.id)='VALID'
 ORDER BY q.occurred_at DESC,q.occurred_submicro DESC,q.id DESC LIMIT 1
) p ON true
WHERE r.value>=p.value AND r.occurred_at>p.occurred_at
ORDER BY r.occurred_at DESC,r.id;

-- name: DocumentFuelingComparisons :many
-- FT-005 (BR-FIND-003): accepted fuelings and direct expenses linked to stored
-- receipts carrying document evidence (or a single-link document balance total).
WITH doc_counts AS (
 SELECT l.org_id,l.document_id,count(*)::bigint AS links
 FROM org_document_links l
 WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind IN('FUELING','EXPENSE')
 GROUP BY l.org_id,l.document_id
),fuel_docs AS (
 SELECT d.id::text AS document_id,'FUELING'::text AS target_kind,f.id::text AS target_id,
  f.asset_id::text AS asset_id,COALESCE(f.unit_id::text,'')::text AS unit_id,
  COALESCE(f.cost_centre_id::text,'')::text AS cost_centre_id,f.author_membership_id::text AS author_id,
  f.occurred_at,
  COALESCE(h.corrected_paid_centavos,f.paid_centavos)::bigint AS recorded_centavos,
  COALESCE(ev.document_total_centavos,CASE WHEN dc.links=1 THEN bal.total_centavos END)::bigint AS document_centavos,
  COALESCE(ev.issuer_mismatch,false)::boolean AS issuer_mismatch,
  (ev.document_total_centavos IS NOT NULL OR (dc.links=1 AND bal.total_centavos IS NOT NULL) OR COALESCE(ev.issuer_mismatch,false))::boolean AS comparable
 FROM org_document_links l
 JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id) AND d.storage_state='STORED'
 JOIN doc_counts dc ON (dc.org_id,dc.document_id)=(l.org_id,l.document_id)
 LEFT JOIN org_document_evidence ev ON (ev.org_id,ev.document_id)=(d.org_id,d.id)
 LEFT JOIN LATERAL (
  SELECT b.total_centavos FROM org_document_balances b
  WHERE (b.org_id,b.document_id)=(d.org_id,d.id) ORDER BY b.revision DESC LIMIT 1
 ) bal ON true
 JOIN org_fuelings f ON (f.org_id,f.id)=(l.org_id,l.fueling_id)
 JOIN LATERAL (
  SELECT a.state,a.corrected_paid_centavos FROM org_fueling_review_entries a
  WHERE (a.org_id,a.fueling_id)=(f.org_id,f.id) ORDER BY a.sequence DESC LIMIT 1
 ) h ON h.state NOT IN('REJECTED','CANCELLED','VOIDED')
 WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind='FUELING'
  AND f.occurred_at>=sqlc.arg(starts_at) AND f.occurred_at<sqlc.arg(ends_at)
),exp_docs AS (
 SELECT d.id::text AS document_id,'EXPENSE'::text AS target_kind,e.id::text AS target_id,
  e.asset_id::text AS asset_id,COALESCE(e.unit_id::text,'')::text AS unit_id,
  COALESCE(e.cost_centre_id::text,'')::text AS cost_centre_id,e.author_membership_id::text AS author_id,
  e.occurred_at,
  COALESCE(h.paid_centavos,e.paid_centavos)::bigint AS recorded_centavos,
  COALESCE(ev.document_total_centavos,CASE WHEN dc.links=1 THEN bal.total_centavos END)::bigint AS document_centavos,
  COALESCE(ev.issuer_mismatch,false)::boolean AS issuer_mismatch,
  (ev.document_total_centavos IS NOT NULL OR (dc.links=1 AND bal.total_centavos IS NOT NULL) OR COALESCE(ev.issuer_mismatch,false))::boolean AS comparable
 FROM org_document_links l
 JOIN org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id) AND d.storage_state='STORED'
 JOIN doc_counts dc ON (dc.org_id,dc.document_id)=(l.org_id,l.document_id)
 LEFT JOIN org_document_evidence ev ON (ev.org_id,ev.document_id)=(d.org_id,d.id)
 LEFT JOIN LATERAL (
  SELECT b.total_centavos FROM org_document_balances b
  WHERE (b.org_id,b.document_id)=(d.org_id,d.id) ORDER BY b.revision DESC LIMIT 1
 ) bal ON true
 JOIN org_expenses e ON (e.org_id,e.id)=(l.org_id,l.expense_id) AND e.origin_kind='DIRECT'
 LEFT JOIN LATERAL (
  SELECT a.state,a.paid_centavos FROM org_expense_review_entries a
  WHERE (a.org_id,a.expense_id)=(e.org_id,e.id) ORDER BY a.sequence DESC LIMIT 1
 ) h ON true
 WHERE l.org_id=sqlc.arg(org_id)::text::uuid AND l.target_kind='EXPENSE'
  AND COALESCE(h.state,'SUBMITTED') NOT IN('REJECTED','CANCELLED','VOIDED')
  AND e.occurred_at>=sqlc.arg(starts_at) AND e.occurred_at<sqlc.arg(ends_at)
)
SELECT document_id,target_kind,target_id,asset_id,unit_id,cost_centre_id,author_id,occurred_at,
 recorded_centavos,COALESCE(document_centavos,0)::bigint AS document_centavos,issuer_mismatch,
 (document_centavos IS NOT NULL)::boolean AS has_total
FROM (
 SELECT * FROM fuel_docs WHERE comparable
 UNION ALL
 SELECT * FROM exp_docs WHERE comparable
) combined
ORDER BY occurred_at DESC,document_id,target_id LIMIT sqlc.arg(row_limit);

-- name: TankMismatches :many
-- FT-003. The fueling carries the tank warning that was in force when the
-- server stored it, so there is one rule and not two.
SELECT f.id::text AS id,f.asset_id::text AS asset_id,f.author_membership_id::text AS author_id,COALESCE(f.unit_id::text,'')::text AS unit_id,
 COALESCE(f.cost_centre_id::text,'')::text AS cost_centre_id,f.occurred_at,f.product,COALESCE(h.corrected_quantity,f.quantity)::bigint AS quantity,
 COALESCE((SELECT sum(t.capacity) FROM org_asset_tanks t WHERE (t.org_id,t.asset_id,t.unit)=(f.org_id,f.asset_id,f.unit)
  AND EXISTS(SELECT 1 FROM org_asset_tank_products p WHERE (p.org_id,p.asset_id,p.tank_position,p.product)=(t.org_id,t.asset_id,t.position,f.product))),0)::bigint AS capacity,
 COALESCE(f.tank_limit,0)::bigint AS tank_limit,
 ('PRODUCT_NOT_ACCEPTED'=ANY(w.codes))::boolean AS incompatible
FROM org_fuelings f
JOIN LATERAL (
 SELECT a.state,a.revision,a.corrected_quantity FROM org_fueling_review_entries a WHERE (a.org_id,a.fueling_id)=(f.org_id,f.id) ORDER BY a.sequence DESC LIMIT 1
) h ON h.state NOT IN('REJECTED','CANCELLED','VOIDED')
CROSS JOIN LATERAL (SELECT org_fueling_warning_codes(f.org_id,f.id,h.revision) AS codes) w
WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.occurred_at>=sqlc.arg(starts_at) AND f.occurred_at<sqlc.arg(ends_at)
 AND w.codes && ARRAY['OVER_CAPACITY','PRODUCT_NOT_ACCEPTED']
ORDER BY f.occurred_at DESC,f.id LIMIT sqlc.arg(row_limit);

-- name: FuelingOwners :many
SELECT f.id::text AS id,f.author_membership_id::text AS author_id,COALESCE(f.unit_id::text,'')::text AS unit_id,COALESCE(f.cost_centre_id::text,'')::text AS cost_centre_id
FROM org_fuelings f WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=ANY(sqlc.arg(ids)::text[]::uuid[]);

-- name: StartFindingRun :exec
INSERT INTO org_finding_runs(org_id,id,operation_id,method_version,period_start,period_end,state,requested_by_membership_id,parameters_json)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(method_version),sqlc.arg(period_start),sqlc.arg(period_end),'RUNNING',
 NULLIF(sqlc.arg(member_id)::text,'')::uuid,sqlc.arg(parameters));

-- name: InsertDetectedFinding :execrows
-- One question per difference: an open or a decided one is not asked again.
INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,unit_id,cost_centre_id,author_membership_id,severity,state,method_version,title,non_proof_note,evidence_json,run_id)
SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(finding_type),sqlc.arg(subject_key),sqlc.arg(asset_id)::text::uuid,
 NULLIF(sqlc.arg(unit_id)::text,'')::uuid,NULLIF(sqlc.arg(cost_centre_id)::text,'')::uuid,sqlc.arg(author_id)::text::uuid,sqlc.arg(severity),'OPEN',
 sqlc.arg(method_version),sqlc.arg(title),sqlc.arg(non_proof_note),sqlc.arg(evidence),sqlc.arg(run_id)::text::uuid
WHERE NOT EXISTS (SELECT 1 FROM org_findings d WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.finding_type=sqlc.arg(finding_type)
 AND d.subject_key=sqlc.arg(subject_key) AND d.method_version=sqlc.arg(method_version) AND d.state<>'SUPERSEDED')
ON CONFLICT DO NOTHING;

-- name: SupersedeFindings :execrows
-- A difference that its record no longer supports stops waiting. A decided one
-- keeps its outcome. Signals without an instant leave only on a manual run.
UPDATE org_findings SET state='SUPERSEDED',superseded_by_run_id=sqlc.arg(run_id)::text::uuid,revision=revision+1,updated_at=clock_timestamp()
WHERE org_id=sqlc.arg(org_id)::text::uuid AND state IN('OPEN','IN_REVIEW')
 AND NOT (finding_type||' '||subject_key)=ANY(sqlc.arg(supported)::text[])
 AND CASE WHEN evidence_json ? 'occurred_at'
  THEN finding_type=ANY(sqlc.arg(evaluated)::text[]) AND (evidence_json->>'occurred_at')::timestamptz>=sqlc.arg(starts_at)::timestamptz
   AND (evidence_json->>'occurred_at')::timestamptz<sqlc.arg(ends_at)::timestamptz
  ELSE sqlc.arg(untracked)::boolean END;

-- name: ClearUnsupportedNotes :execrows
-- BR-FIND-011. A run that finds the difference of a decided finding again takes
-- the note away: a limit that went back, or a record that was corrected again.
UPDATE org_findings SET unsupported_by_run_id=NULL
WHERE org_id=sqlc.arg(org_id)::text::uuid AND unsupported_by_run_id IS NOT NULL AND (finding_type||' '||subject_key)=ANY(sqlc.arg(supported)::text[]);

-- name: NoteUnsupportedFindings :execrows
-- BR-FIND-011. A decided finding keeps its outcome; the first run that no
-- longer finds its difference is noted beside it and moves no revision.
UPDATE org_findings SET unsupported_by_run_id=sqlc.arg(run_id)::text::uuid
WHERE org_id=sqlc.arg(org_id)::text::uuid AND state IN('CONFIRMED','EXPLAINED','FALSE_POSITIVE','DISMISSED') AND unsupported_by_run_id IS NULL
 AND NOT (finding_type||' '||subject_key)=ANY(sqlc.arg(supported)::text[]) AND finding_type=ANY(sqlc.arg(evaluated)::text[])
 AND evidence_json ? 'occurred_at' AND (evidence_json->>'occurred_at')::timestamptz>=sqlc.arg(starts_at)::timestamptz
 AND (evidence_json->>'occurred_at')::timestamptz<sqlc.arg(ends_at)::timestamptz;

-- name: FindingBySubject :one
SELECT id::text AS id,state,severity FROM org_findings WHERE org_id=sqlc.arg(org_id)::text::uuid AND finding_type=sqlc.arg(finding_type)
 AND subject_key=sqlc.arg(subject_key) AND method_version=sqlc.arg(method_version) AND state<>'SUPERSEDED' ORDER BY created_at DESC LIMIT 1;

-- name: FinishFindingRun :exec
UPDATE org_finding_runs SET state='COMPLETED',raised_count=sqlc.arg(raised),superseded_count=sqlc.arg(superseded),completed_at=clock_timestamp()
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid;

-- name: FindingResponsibles :many
-- Who decides findings of the whole company: by a role held now, or by one
-- that somebody who holds it passed on (B-BR-EMP-729). The holders come first.
WITH held AS (
 SELECT r.org_id,r.id,r.membership_id FROM org_role_assignments r
 JOIN org_memberships m ON (m.org_id,m.id)=(r.org_id,r.membership_id) AND m.state='ACTIVE'
 JOIN accounts a ON a.id=m.account_id AND a.status='active'
 WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.role=ANY(sqlc.arg(roles)::text[]) AND r.scope_type='ORG' AND r.scope_target=r.org_id AND r.ended_at IS NULL
  AND r.valid_from<=statement_timestamp() AND (r.valid_to IS NULL OR r.valid_to>statement_timestamp())
),people(membership_id,received) AS (
 SELECT membership_id,false FROM held
 UNION ALL SELECT g.delegate_membership_id,true FROM held h
 JOIN org_delegations g ON (g.org_id,g.source_assignment_id,g.delegator_membership_id)=(h.org_id,h.id,h.membership_id) AND g.ended_at IS NULL
 WHERE g.role=ANY(sqlc.arg(roles)::text[]) AND g.scope_type='ORG' AND g.valid_from<=statement_timestamp() AND g.valid_to>statement_timestamp()
)
SELECT m.id::text AS membership_id,m.account_id::text AS account_id FROM org_memberships m
JOIN accounts a ON a.id=m.account_id AND a.status='active'
JOIN (SELECT membership_id,bool_and(received) AS received FROM people GROUP BY membership_id) p ON p.membership_id=m.id
WHERE m.org_id=sqlc.arg(org_id)::text::uuid AND m.state='ACTIVE'
ORDER BY p.received,m.id;

-- name: HasOverdueFinding :one
SELECT EXISTS(SELECT 1 FROM org_findings WHERE org_id=sqlc.arg(org_id)::text::uuid AND state='OPEN' AND assigned_membership_id IS NULL
 AND escalated_at IS NULL AND created_at<=sqlc.arg(raised_before))::boolean AS due;

-- name: LockFindingCompany :one
-- The company before its findings, the order of every other writer.
SELECT org_id::text FROM organizations WHERE org_id=sqlc.arg(org_id)::text::uuid FOR UPDATE;

-- name: MarkOverdueFindings :execrows
-- B-BR-EMP-851. The oldest first and a bounded number in one run; the mark
-- moves no revision. A second run finds them already marked.
UPDATE org_findings SET escalated_at=clock_timestamp()
WHERE org_findings.org_id=sqlc.arg(org_id)::text::uuid AND id IN (
 SELECT o.id FROM org_findings o WHERE o.org_id=sqlc.arg(org_id)::text::uuid AND o.state='OPEN' AND o.assigned_membership_id IS NULL
  AND o.escalated_at IS NULL AND o.created_at<=sqlc.arg(raised_before) ORDER BY o.created_at,o.id LIMIT sqlc.arg(row_limit))
 AND state='OPEN' AND assigned_membership_id IS NULL AND escalated_at IS NULL;

-- name: FindingEmployees :many
-- BR-FIND-007: the employees that the record under a finding concerns, by the
-- fuelings and the reading of its evidence.
SELECT DISTINCT u.responsible_employee_id::text AS employee_id
FROM org_findings f JOIN org_fuelings u ON u.org_id=f.org_id
 AND (u.id=ANY(ARRAY(SELECT jsonb_array_elements_text(f.evidence_json->'fueling_ids')::uuid)) OR u.reading_id=(f.evidence_json->>'reading_id')::uuid)
WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(finding_id)::text::uuid;

-- name: MemberIsOneOf :one
-- Whether a member is the author or one of the employees, compared by
-- membership, account and current employee record.
SELECT EXISTS(SELECT 1 FROM org_memberships r WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.id=sqlc.arg(member_id)::text::uuid AND (
 EXISTS(SELECT 1 FROM org_memberships a WHERE a.org_id=r.org_id AND a.id=NULLIF(sqlc.arg(author_id)::text,'')::uuid AND (a.id=r.id OR a.account_id=r.account_id
  OR org_sync_review_employee_canonical(a.org_id,a.employee_id)=org_sync_review_employee_canonical(r.org_id,r.employee_id)))
 OR EXISTS(SELECT 1 FROM unnest(sqlc.arg(employees)::text[]) AS e(id) WHERE org_sync_review_employee_canonical(r.org_id,e.id::uuid)=org_sync_review_employee_canonical(r.org_id,r.employee_id))
))::boolean AS party;

-- name: FindingRecords :one
-- The records that the evidence of a finding compares: the reading of an
-- incoherent one, and the fuelings.
SELECT ARRAY(
 SELECT 'reading:'||(f.evidence_json->>'reading_id') WHERE f.evidence_json ? 'reading_id'
 UNION ALL SELECT 'fueling:'||u.id FROM jsonb_array_elements_text(f.evidence_json->'fueling_ids') u(id)
)::text[] AS records FROM org_findings f WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(finding_id)::text::uuid;
