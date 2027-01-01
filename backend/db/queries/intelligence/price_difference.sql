-- name: PriceDifference :one
-- Eligibility follows the approved revision, the historical unit and its
-- reporting day. A display limit must never bound the population of IND-016.
WITH settings AS (
 SELECT COALESCE((SELECT reference_source FROM org_finding_settings
   WHERE org_id=sqlc.arg(org_id)::text::uuid),'OFFICIAL')::text AS source
), eligible AS (
 SELECT f.org_id,f.id,h.revision
 FROM org_fuelings f
 JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
 JOIN LATERAL (
   SELECT r.revision,r.state FROM org_fueling_review_entries r
   WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) ORDER BY r.sequence DESC LIMIT 1
 ) h ON h.state='APPROVED'
 WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.occurred_at<=statement_timestamp()
 AND (sqlc.arg(asset_id)::text='' OR f.asset_id=NULLIF(sqlc.arg(asset_id)::text,'')::uuid)
 AND (sqlc.arg(unit_id)::text='' OR e.unit_id=NULLIF(sqlc.arg(unit_id)::text,'')::uuid)
 AND (sqlc.arg(first_day)::text='' OR e.reporting_day>=NULLIF(sqlc.arg(first_day)::text,'')::date)
 AND (sqlc.arg(last_day)::text='' OR e.reporting_day<=NULLIF(sqlc.arg(last_day)::text,'')::date)
), comparisons AS (
 SELECT c.id,c.fueling_id,c.reference_source,c.methodology_version,c.status,c.insufficiency_reason,
        c.place_rule,c.product,c.price_condition,c.coverage_stations,c.difference_cents,
        c.difference_per_unit_milli,c.computed_at,
        row_number() OVER (PARTITION BY f.id ORDER BY c.computed_at DESC,c.id DESC) AS position
 FROM eligible f CROSS JOIN settings s LEFT JOIN org_price_comparisons c
 ON (c.org_id,c.fueling_id,c.fueling_revision)=(f.org_id,f.id,f.revision)
 AND c.reference_source=s.source AND c.superseded_by_id IS NULL
 AND c.methodology_version='price-comparison-v1'
), amounts AS (
 SELECT CASE WHEN status='COMPUTED' THEN difference_cents END AS amount,
        COALESCE(NULLIF(insufficiency_reason,''),'NO_REFERENCE') AS reason
 FROM comparisons WHERE position=1
), samples AS (
 SELECT id,fueling_id,reference_source,methodology_version,status,insufficiency_reason,
        place_rule,product,price_condition,coverage_stations,difference_cents,difference_per_unit_milli,
        true AS current_comparison
 FROM comparisons WHERE position=1 AND id IS NOT NULL AND place_rule<>'UNKNOWN' AND sqlc.arg(show_examples)::boolean
 ORDER BY computed_at DESC,id DESC LIMIT 50
)
SELECT (SELECT source FROM settings)::text AS source,
       count(*)::bigint AS eligible_count,count(amount)::bigint AS compared_count,
       COALESCE(sum(amount),0)::bigint AS net,
       COALESCE(sum(amount) FILTER (WHERE amount>0),0)::bigint AS positive,
       COALESCE(sum(amount) FILTER (WHERE amount<0),0)::bigint AS negative,
       COALESCE((SELECT a.reason FROM amounts a WHERE a.amount IS NULL
                 GROUP BY a.reason ORDER BY count(*) DESC,a.reason LIMIT 1),'NO_REFERENCE')::text AS reason,
       COALESCE((SELECT jsonb_agg(s) FROM samples s),'[]'::jsonb)::jsonb AS examples
FROM amounts;
