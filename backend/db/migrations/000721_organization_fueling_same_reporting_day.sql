-- BR-FUEL-019. Two fuelings with the same quantity and paid total are similar
-- when they share the reporting day, which is the day of the unit that had the
-- vehicle (BR-TIME-004) and is stored with the cost. The rule of 000351 read
-- the calendar of the organization. Same signature and same rights, so the
-- earlier server keeps working. A reporting day spans less than three days
-- between any two time zones, which bounds the other fuelings that are read.
CREATE OR REPLACE FUNCTION org_fueling_similar(selected_org UUID,selected_fueling UUID,selected_quantity BIGINT,selected_paid BIGINT)
RETURNS TABLE(other_id UUID,other_revision BIGINT,other_sequence BIGINT,other_state TEXT,other_quantity BIGINT,other_paid BIGINT)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT other.id,b.revision,b.sequence,b.state,b.quantity,b.paid
 FROM public.org_fuelings f
 JOIN public.organizations root ON root.org_id=f.org_id
 JOIN public.org_fuelings other ON (other.org_id,other.asset_id,other.product)=(f.org_id,f.asset_id,f.product) AND other.id<>f.id
  AND other.occurred_at BETWEEN f.occurred_at-interval '3 days' AND f.occurred_at+interval '3 days'
 JOIN LATERAL (
   SELECT r.revision,r.sequence,r.state,COALESCE(r.corrected_quantity,other.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,other.paid_centavos) AS paid
   FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(other.org_id,other.id)
   ORDER BY r.sequence DESC LIMIT 1
 ) b ON true
 LEFT JOIN public.org_finding_settings cfg ON cfg.org_id=f.org_id
 LEFT JOIN public.org_units unit ON (unit.org_id,unit.id)=(f.org_id,f.unit_id)
 LEFT JOIN public.org_units other_unit ON (other_unit.org_id,other_unit.id)=(other.org_id,other.unit_id)
 LEFT JOIN public.org_expenses cost ON (cost.org_id,cost.fueling_id)=(f.org_id,f.id)
 LEFT JOIN public.org_expenses other_cost ON (other_cost.org_id,other_cost.fueling_id)=(other.org_id,other.id)
 WHERE (f.org_id,f.id)=(selected_org,selected_fueling) AND b.state NOT IN ('REJECTED','CANCELLED','VOIDED')
  AND (((other.occurred_at BETWEEN f.occurred_at-make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30))
                               AND f.occurred_at+make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30)))
     AND (selected_quantity=b.quantity OR selected_paid=b.paid))
    OR (selected_quantity=b.quantity AND selected_paid=b.paid
        -- A fueling from before the costs has no stored day.
        AND COALESCE(other_cost.reporting_day,timezone(COALESCE(other_unit.time_zone,root.time_zone),other.occurred_at)::date)
           =COALESCE(cost.reporting_day,timezone(COALESCE(unit.time_zone,root.time_zone),f.occurred_at)::date)))
$$;
