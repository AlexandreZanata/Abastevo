-- name: CapturePriceCandidates :many
-- One statement snapshot for every source. Resolve the declared station by
-- catalog id only. A typed place, supplier name or phone position is not proof.
WITH input AS (
 SELECT f.org_id,f.id,f.product,f.unit,f.occurred_at,e.reporting_day,e.reporting_zone,
        s.id AS station,s.municipality_code,sqlc.arg(condition)::text AS condition
 FROM org_fuelings f JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
 LEFT JOIN directory_stations s ON s.id=NULLIF(sqlc.arg(station_id)::text,'')::uuid AND s.status='active'
 WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(fueling_id)::text::uuid
), weeks AS (
 SELECT i.*,p.revision_id,p.survey_start,p.survey_end
 FROM input i JOIN official_current_revisions p ON p.survey_start<=i.reporting_day
 JOIN official_revisions r ON r.id=p.revision_id AND r.status='published' AND r.published_at<=statement_timestamp()
 WHERE i.station IS NOT NULL
), official AS (
 SELECT w.revision_id,w.survey_start,w.survey_end,1 AS coverage,p.amount_milli_brl AS price,
  'SAME_STATION'::text AS area,0 AS priority,p.collected_on,p.source_row
 FROM weeks w JOIN official_station_prices p ON (p.revision_id,p.station_id,p.fuel_product,p.unit)=(w.revision_id,w.station,w.product,w.unit)
 UNION ALL
 SELECT w.revision_id,w.survey_start,w.survey_end,p.station_count,round(p.sum_milli_brl::numeric/p.station_count)::bigint,
  'SAME_MUNICIPALITY'::text,1,w.survey_end,0
 FROM weeks w JOIN official_city_weeks p ON (p.revision_id,p.municipality_code,p.fuel_product,p.unit)=(w.revision_id,w.municipality_code,w.product,w.unit)
), candidates AS (
 (SELECT 'OFFICIAL'::text AS source,o.revision_id AS source_id,1::bigint AS revision,o.price,
  'STANDARD'::text AS terms,o.area,o.coverage,
  o.survey_start::timestamp AT TIME ZONE i.reporting_zone AS starts,
  (o.survey_end+1)::timestamp AT TIME ZONE i.reporting_zone AS ends,
  GREATEST(0,i.reporting_day-o.survey_end)::int AS age
  FROM official o CROSS JOIN input i
  ORDER BY o.survey_end DESC,o.priority,o.collected_on DESC,o.source_row DESC,o.revision_id LIMIT 1)
 UNION ALL
 (SELECT 'COMMUNITY',NULL::uuid,p.projection_version,p.amount_milli_brl,p.condition_kind,'SAME_STATION',1,
  p.anchor_received_at,p.expires_at,CASE WHEN i.occurred_at<p.expires_at THEN 0 ELSE 1 END
  FROM input i JOIN community_current_prices p ON (p.station_id,p.fuel_product,p.unit)=(i.station,i.product,i.unit)
  WHERE p.availability='AVAILABLE' AND p.amount_milli_brl>0 AND p.qualifier_key=p.condition_kind
   AND p.condition_kind IN ('STANDARD','CASH','DEBIT','CREDIT')
   AND p.anchor_received_at<=i.occurred_at AND p.expires_at>p.anchor_received_at
   AND (p.representative_observation_id IS NULL OR EXISTS (
    SELECT 1 FROM community_observations v WHERE v.id=p.representative_observation_id AND v.hidden_at IS NULL AND v.deleted_at IS NULL
    AND COALESCE((SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=v.id ORDER BY d.sequence DESC LIMIT 1),'')<>'REJECTED'))
  ORDER BY (p.condition_kind=i.condition) DESC,p.anchor_received_at DESC,p.condition_kind LIMIT 1)
 UNION ALL
 (SELECT 'ANNOUNCED',p.id,1,p.price_milli_brl,p.conditions,'SAME_STATION',1,
  p.valid_from,p.valid_until,CASE WHEN i.occurred_at<p.valid_until THEN 0 ELSE 1 END
  FROM input i JOIN station_announced_prices p ON (p.station_id,p.fuel_product,p.unit)=(i.station,i.product,i.unit)
  WHERE p.state='ACTIVE' AND p.valid_from<=i.occurred_at
  ORDER BY p.valid_from DESC,p.id LIMIT 1)
 UNION ALL
 (SELECT 'NEGOTIATED',a.id,a.revision,p.price_milli_brl,
  CASE WHEN a.conditions='' OR a.conditions=p.conditions THEN p.conditions ELSE '' END,'SAME_STATION',1,
  a.valid_from,a.valid_until,CASE WHEN i.occurred_at<a.valid_until THEN 0 ELSE 1 END
  FROM input i JOIN org_station_agreements a ON (a.org_id,a.station_id)=(i.org_id,i.station)
  JOIN org_agreement_price_terms p ON (p.org_id,p.agreement_id,p.fuel_product,p.unit)=(a.org_id,a.id,i.product,i.unit)
  WHERE a.state='ACTIVE' AND a.valid_from<=i.occurred_at AND a.decided_at<=i.occurred_at
  ORDER BY a.valid_from DESC,a.id LIMIT 1)
)
SELECT i.product,i.unit,i.condition AS price_condition,COALESCE(i.station::text,'')::text AS station_id,
 COALESCE(i.municipality_code,'')::text AS municipality,n.source::text AS source,
 COALESCE(c.source_id::text,'')::text AS source_id,COALESCE(c.revision,1)::bigint AS reference_revision,
 COALESCE(c.price,0)::bigint AS price,COALESCE(c.terms,'')::text AS terms,
 COALESCE(c.area,CASE WHEN i.station IS NULL THEN 'UNKNOWN' ELSE 'SAME_STATION' END)::text AS place_rule,
 COALESCE(c.coverage,0)::int AS coverage,c.starts::timestamptz AS starts,c.ends::timestamptz AS ends,
 COALESCE(c.age,0)::int AS age,''::text AS previous_id
FROM input i CROSS JOIN (VALUES ('OFFICIAL'),('COMMUNITY'),('ANNOUNCED'),('NEGOTIATED')) n(source)
LEFT JOIN candidates c ON c.source=n.source;

-- name: FrozenPriceCandidates :many
-- Never re-query a mutable feed for a quantity or total correction.
SELECT product,unit,price_condition,COALESCE(station_id::text,'')::text AS station_id,COALESCE(municipality_code,'')::text AS municipality,
 reference_source AS source,COALESCE(source_revision_id::text,'')::text AS source_id,reference_revision,
 COALESCE(reference_unit_price_milli,0)::bigint AS price,reference_condition AS terms,place_rule,
 coverage_stations AS coverage,period_start AS starts,period_end AS ends,
 COALESCE(age_days,0)::int AS age,id::text AS previous_id
FROM org_price_comparisons WHERE org_id=sqlc.arg(org_id)::text::uuid AND fueling_id=sqlc.arg(fueling_id)::text::uuid
 AND fueling_revision=sqlc.arg(prior_revision)::bigint AND capture_version=1 AND methodology_version='price-comparison-v1';

-- name: InsertPriceCapture :execrows
INSERT INTO org_price_comparisons(org_id,id,fueling_id,fueling_revision,capture_version,
 reference_source,reference_revision,source_revision_id,methodology_version,station_id,municipality_code,
 period_start,period_end,age_days,maximum_age_days,minimum_coverage,rounding_rule,
 status,insufficiency_reason,place_rule,product,unit,price_condition,reference_condition,coverage_stations,
 quantity_milli,paid_cents,effective_unit_price_milli,reference_unit_price_milli,reference_cents,difference_cents,difference_per_unit_milli,
 previous_comparison_id,computed_at)
SELECT sqlc.arg(org_id)::text::uuid,gen_random_uuid(),sqlc.arg(fueling_id)::text::uuid,sqlc.arg(revision)::bigint,1,
 r.source,r.reference_revision,NULLIF(r.source_id,'')::uuid,r.methodology,NULLIF(r.station_id,'')::uuid,NULLIF(r.municipality,''),
 r.starts,r.ends,r.age,r.max_age,r.min_coverage,'HALF_UP',r.status,r.reason,r.place_rule,r.product,r.unit,r.price_condition,
 r.terms,r.coverage,sqlc.arg(quantity)::bigint,sqlc.arg(paid)::bigint,r.effective,NULLIF(r.price,0),
 CASE WHEN r.status='COMPUTED' THEN r.reference_cents END,CASE WHEN r.status='COMPUTED' THEN r.difference END,
 CASE WHEN r.status='COMPUTED' THEN r.unit_difference END,NULLIF(r.previous_id,'')::uuid,statement_timestamp()
FROM jsonb_to_recordset(sqlc.arg(captures)::jsonb) AS r(source text,reference_revision bigint,source_id text,methodology text,
 station_id text,municipality text,starts timestamptz,ends timestamptz,age int,max_age int,min_coverage int,
 status text,reason text,place_rule text,product text,unit text,price_condition text,terms text,coverage int,
 effective bigint,price bigint,reference_cents bigint,difference bigint,unit_difference bigint,previous_id text);

-- name: HasPriceInputs :one
-- An open finding still needs a recheck after a correction or source change.
SELECT (EXISTS(SELECT 1 FROM org_price_comparisons WHERE org_id=sqlc.arg(org_id)::text::uuid AND capture_version=1 AND status='COMPUTED')
 OR EXISTS(SELECT 1 FROM org_findings WHERE org_id=sqlc.arg(org_id)::text::uuid AND finding_type='FT-006' AND state IN('OPEN','IN_REVIEW')))::boolean AS available;

-- name: PriceFindingCandidates :many
-- FT-006. Match only the selected source for the revision in force. Compare
-- exact scaled integers before the cap so normal prices never crowd out a signal.
SELECT f.id::text AS id,f.asset_id::text AS asset_id,f.author_membership_id::text AS author_id,
 COALESCE(f.unit_id::text,'')::text AS unit_id,COALESCE(f.cost_centre_id::text,'')::text AS cost_centre_id,
 f.occurred_at,c.product,c.unit,c.id::text AS comparison_id,c.fueling_revision,
 c.reference_source,c.effective_unit_price_milli,
 COALESCE(c.reference_unit_price_milli,0)::bigint AS reference_price,
 COALESCE(c.difference_cents,0)::bigint AS difference
FROM org_price_comparisons c JOIN org_fuelings f ON (f.org_id,f.id)=(c.org_id,c.fueling_id)
 JOIN LATERAL (SELECT revision,state FROM org_fueling_review_entries r
  WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) ORDER BY r.sequence DESC LIMIT 1) h
 ON h.revision=c.fueling_revision AND h.state NOT IN('REJECTED','CANCELLED','VOIDED')
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND f.occurred_at>=sqlc.arg(starts_at)::timestamptz AND f.occurred_at<sqlc.arg(ends_at)::timestamptz
 AND c.capture_version=1 AND c.reference_source=sqlc.arg(source)::text AND c.methodology_version='price-comparison-v1'
 AND c.status='COMPUTED' AND c.difference_cents>=sqlc.arg(minimum_difference)::bigint
 AND c.effective_unit_price_milli::numeric*100>c.reference_unit_price_milli::numeric*(100+sqlc.arg(threshold)::int)
ORDER BY f.occurred_at DESC,f.id LIMIT sqlc.arg(row_limit);
