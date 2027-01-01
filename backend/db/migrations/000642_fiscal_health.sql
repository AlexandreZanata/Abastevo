-- B-BR-FIS-195. Count what waits for a person in the Fiscal journals and in
-- the test billing. The answer holds fixed signal names, counts and ages: no
-- company, document, customer or provider identifier. One row per signal
-- always comes back, so a missing row means a broken check and never zero.
CREATE FUNCTION public.fiscal_health() RETURNS TABLE(signal text,cases bigint,oldest_seconds bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE
 now_at constant timestamptz:=statement_timestamp();
BEGIN
 -- Forced row security would hide every company from an ordinary owner and
 -- turn this check green. Refuse instead.
 IF row_security_active('public.org_fiscal_nfe_jobs') OR row_security_active('public.org_fiscal_nfe_steps')
    OR row_security_active('public.org_fiscal_dps_jobs') OR row_security_active('public.org_fiscal_dps_steps')
    OR row_security_active('public.fiscal_checkouts') OR row_security_active('public.fiscal_checkout_resolutions')
    OR row_security_active('public.fiscal_stripe_events') THEN
  RAISE EXCEPTION 'fiscal health cannot see every company' USING ERRCODE='insufficient_privilege';
 END IF;
 RETURN QUERY
 WITH names(signal,position) AS (VALUES
  ('nfe_review',1),('nfe_stuck',2),('dps_review',3),('dps_stuck',4),
  ('billing_unmatched',5),('billing_unsettled',6),('billing_overdue',7),('billing_rejected',8),('billing_abandoned',9)
 ), jobs AS (
  SELECT 'nfe'::text AS family,s.stage,s.recorded_at FROM public.org_fiscal_nfe_jobs j
   LEFT JOIN LATERAL (SELECT t.stage,t.recorded_at FROM public.org_fiscal_nfe_steps t
    WHERE t.org_id=j.org_id AND t.operation_id=j.operation_id ORDER BY t.revision DESC LIMIT 1) s ON true
  UNION ALL
  SELECT 'dps',s.stage,s.recorded_at FROM public.org_fiscal_dps_jobs j
   LEFT JOIN LATERAL (SELECT t.stage,t.recorded_at FROM public.org_fiscal_dps_steps t
    WHERE t.org_id=j.org_id AND t.operation_id=j.operation_id ORDER BY t.revision DESC LIMIT 1) s ON true
 ), completed AS (
  -- Which reservation each signed checkout completed. These are signals for
  -- a person; only the settlement domain decides access.
  SELECT e.subscription_digest,e.invoice_digest,min(e.received_at) AS received_at,c.org_id,c.operation_id
  FROM public.fiscal_stripe_events e JOIN public.fiscal_checkouts c
   ON (e.link_digest<>'' AND c.link_digest=e.link_digest)
   OR (e.link_digest='' AND c.link_digest='' AND e.reference_digest<>'' AND c.reference_digest=e.reference_digest)
  WHERE e.event_type='checkout.session.completed' GROUP BY e.subscription_digest,e.invoice_digest,c.org_id,c.operation_id
 ), ended AS (
  SELECT e.subscription_digest FROM public.fiscal_stripe_events e WHERE e.event_type LIKE 'customer.subscription.%'
   AND e.status IN ('canceled','incomplete_expired')
 ), paid AS (
  SELECT e.subscription_digest,min(e.received_at) AS received_at,max(e.end_unix) AS end_unix
  FROM public.fiscal_stripe_events e WHERE e.event_type='invoice.paid' AND e.valid AND e.subscription_digest<>''
  GROUP BY e.subscription_digest
 ), found(signal,since) AS (
  SELECT family||'_review',recorded_at FROM jobs WHERE stage='REVIEW'
  UNION ALL
  -- The longest planned wait between two steps is eight minutes. A job
  -- without a step, or in a stage that this release does not know, counts too.
  SELECT family||'_stuck',coalesce(recorded_at,to_timestamp(0)) FROM jobs
   WHERE (stage IS NULL OR stage NOT IN ('MATCHED','REJECTED','ABANDONED','REVIEW'))
    AND (recorded_at IS NULL OR recorded_at<now_at-interval '15 minutes')
  UNION ALL
  SELECT 'billing_unmatched',p.received_at FROM paid p
   WHERE p.received_at<now_at-interval '1 hour'
    AND NOT EXISTS (SELECT FROM completed c WHERE c.subscription_digest=p.subscription_digest)
  UNION ALL
  SELECT 'billing_unsettled',c.received_at FROM completed c
   WHERE c.received_at<now_at-interval '1 hour'
    AND NOT EXISTS (SELECT FROM ended d WHERE d.subscription_digest=c.subscription_digest)
    AND NOT (EXISTS (SELECT FROM paid p WHERE p.subscription_digest=c.subscription_digest)
     AND EXISTS (SELECT FROM public.fiscal_stripe_events e WHERE e.event_type='invoice_payment.paid' AND e.invoice_digest<>'' AND e.invoice_digest=c.invoice_digest)
     AND EXISTS (SELECT FROM public.fiscal_stripe_events e WHERE e.event_type LIKE 'customer.subscription.%' AND e.subscription_digest<>'' AND e.subscription_digest=c.subscription_digest))
  UNION ALL
  SELECT 'billing_overdue',to_timestamp(p.end_unix) FROM paid p JOIN completed c USING (subscription_digest)
   WHERE to_timestamp(p.end_unix)<now_at-interval '6 hours'
    AND NOT EXISTS (SELECT FROM ended d WHERE d.subscription_digest=p.subscription_digest)
  UNION ALL
  SELECT 'billing_rejected',e.received_at FROM public.fiscal_stripe_events e
   WHERE NOT e.valid AND e.received_at>now_at-interval '24 hours'
  UNION ALL
  SELECT 'billing_abandoned',c.created_at FROM public.fiscal_checkouts c
   WHERE c.created_at<now_at-interval '1 hour'
    AND NOT EXISTS (SELECT FROM completed d WHERE d.org_id=c.org_id AND d.operation_id=c.operation_id)
    -- A signed expiry or an operator resolution already freed the company.
    AND NOT EXISTS (SELECT FROM public.fiscal_checkout_resolutions r WHERE r.org_id=c.org_id AND r.checkout_id=c.operation_id)
    AND NOT EXISTS (SELECT FROM public.fiscal_stripe_events e WHERE e.event_type='checkout.session.expired'
     AND ((e.link_digest<>'' AND c.link_digest=e.link_digest)
      OR (e.link_digest='' AND c.link_digest='' AND e.reference_digest<>'' AND c.reference_digest=e.reference_digest)))
 )
 SELECT n.signal,count(f.signal),coalesce(floor(extract(epoch FROM now_at-min(f.since))),0)::bigint
 FROM names n LEFT JOIN found f ON f.signal=n.signal GROUP BY n.signal,n.position ORDER BY n.position;
END $$;
REVOKE ALL ON FUNCTION public.fiscal_health() FROM PUBLIC;
