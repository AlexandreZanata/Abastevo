-- 000741: work that a member declared before a suspension reaches the review,
-- as work declared before the end of a membership already does (BR-OFFL-011).
--
-- The membership keeps the instant of its suspension. A return clears it, and
-- an end that follows a suspension keeps it, because the access stopped there.
-- A suspension older than this migration has no instant and stays as it was:
-- the phone keeps the work until the return or the end.
ALTER TABLE org_memberships ADD COLUMN suspended_at TIMESTAMPTZ
 CHECK(suspended_at IS NULL OR(isfinite(suspended_at) AND state IN('SUSPENDED','ENDED')));

CREATE FUNCTION org_membership_suspension_instant() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 NEW.suspended_at=CASE
  WHEN NEW.state='SUSPENDED' AND OLD.state<>'SUSPENDED' THEN clock_timestamp()
  WHEN NEW.state IN('SUSPENDED','ENDED') THEN OLD.suspended_at END;
 RETURN NEW;
END $$;
CREATE TRIGGER org_membership_suspension_instant BEFORE UPDATE ON org_memberships
FOR EACH ROW EXECUTE FUNCTION org_membership_suspension_instant();

-- The 000218 late source, plus the enrolled device of a suspended member. The
-- instant is the first one that stopped the access.
CREATE OR REPLACE FUNCTION org_sync_late_end(org UUID,member UUID,enrollment UUID,owner UUID)
 RETURNS TABLE(end_source TEXT,ended_at TIMESTAMPTZ) LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT CASE WHEN e.source_type='COMMAND' AND(m.suspended_at IS NULL OR m.suspended_at>=e.revoked_at) THEN 'DEVICE' ELSE 'MEMBERSHIP' END,
  CASE e.source_type WHEN 'COMMAND' THEN least(m.suspended_at,e.revoked_at) ELSE COALESCE(m.suspended_at,m.ended_at) END
 FROM public.org_device_enrollments e JOIN public.org_memberships m ON(m.org_id,m.id)=(e.org_id,e.membership_id)
 WHERE e.org_id=org AND e.id=enrollment AND e.membership_id=member AND m.account_id=owner AND m.access_model='EXISTING_ACCOUNT'
  AND((e.state='ENROLLED' AND m.state='SUSPENDED' AND m.suspended_at IS NOT NULL)
   OR(e.state='REVOKED' AND e.revocation_class='ACCESS_ENDED'
    AND(e.source_type='COMMAND' OR(e.source_type='MEMBERSHIP' AND m.state='ENDED' AND m.ended_at IS NOT NULL AND m.ended_at<=e.revoked_at))))
  AND NOT EXISTS(SELECT 1 FROM public.org_device_enrollments x WHERE x.org_id=e.org_id AND x.key_id=e.key_id AND x.state='REVOKED' AND x.revocation_class='LOST_OR_COMPROMISED')
$$;
