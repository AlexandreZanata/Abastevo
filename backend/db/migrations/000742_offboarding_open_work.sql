-- 000742: the hand-over of a person who leaves also lists the assets assigned to
-- them, their delegations and their records that were returned for correction
-- (BR-IDN-028). Nothing is closed or moved: a flag only names the work. The
-- server before this migration lists less, and its list is still accepted.

-- The returned records of one company, which are few. The latest entry of a
-- record decides, so the query also looks for a later one.
CREATE INDEX org_fueling_review_entries_returned ON org_fueling_review_entries(org_id,fueling_id,sequence) WHERE kind='RETURN';
CREATE INDEX org_expense_review_entries_returned ON org_expense_review_entries(org_id,expense_id,sequence) WHERE kind='RETURN';
CREATE INDEX org_trip_review_entries_returned ON org_trip_review_entries(org_id,trip_id,sequence) WHERE kind='RETURN';

-- The 000243 guard with the five new kinds.
CREATE OR REPLACE FUNCTION org_offboarding_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE item JSONB;k TEXT;parts TEXT[];
BEGIN
 IF NEW.result-ARRAY['membership_id','employee_id','access_model','state','revision','suspension_origin','end_reason','employee_state','employee_revision','handover_digest','items']<>'{}'::jsonb
 OR NOT(NEW.result ?& ARRAY['membership_id','employee_id','access_model','state','revision','suspension_origin','end_reason','employee_state','employee_revision','handover_digest','items'])
 OR jsonb_typeof(NEW.result->'items')<>'array' OR jsonb_array_length(NEW.result->'items')>500
 OR NOT EXISTS(SELECT 1 FROM public.org_memberships m JOIN public.org_employee_identities e ON(e.org_id,e.id)=(m.org_id,m.employee_id)
 WHERE m.org_id=NEW.org_id AND m.id=NEW.membership_id AND m.access_model='EXISTING_ACCOUNT' AND m.state='ENDED'
 AND NEW.result->>'membership_id'=m.id::text AND NEW.result->>'employee_id'=m.employee_id::text AND NEW.result->>'access_model'=m.access_model AND NEW.result->>'state'=m.state
 AND NEW.result->>'revision'=m.revision::text AND NEW.result->>'suspension_origin'=m.suspension_origin AND NEW.result->>'end_reason'=m.end_reason
 AND m.end_reason=CASE NEW.kind WHEN 'LEAVE' THEN 'LEFT' ELSE 'OFFBOARDED' END
 AND(NEW.kind<>'LEAVE' OR m.account_id=NEW.actor_account_id)
 AND NEW.result->>'employee_state'=e.state AND NEW.result->>'employee_revision'=e.revision::text)
 OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE a.org_id=NEW.org_id AND a.operation_id=NEW.operation_id AND a.actor_id=NEW.actor_account_id AND a.target_type='membership' AND a.target_id=NEW.membership_id AND a.request_hash=NEW.request_hash AND a.action='idn.membership.ended' AND a.reason_code=CASE NEW.kind WHEN 'LEAVE' THEN 'left' ELSE 'offboarded' END)
 THEN RAISE EXCEPTION USING ERRCODE='P9002',MESSAGE='offboarding source unavailable';END IF;
 -- Flags reference actual retained source facts after their reductions, not
 -- client-created work or a claim about modules that are not installed.
 FOR item IN SELECT value FROM jsonb_array_elements(NEW.result->'items') LOOP
  k=item->>'key';parts=string_to_array(k,':');
  IF item-ARRAY['key','source_revision']<>'{}'::jsonb OR NOT(item ?& ARRAY['key','source_revision']) OR NOT(
   (parts[1]='TEAM_LINK' AND array_length(parts,1)=2 AND item->>'source_revision'='1' AND EXISTS(SELECT 1 FROM public.org_team_links l JOIN public.org_memberships m ON(m.org_id,m.employee_id)=(l.org_id,l.employee_id) WHERE m.org_id=NEW.org_id AND m.id=NEW.membership_id AND l.id::text=parts[2] AND l.end_reason='MEMBERSHIP_ENDED' AND l.source_membership_id=NEW.membership_id AND l.source_membership_revision::text=NEW.result->>'revision'))
   OR(parts[1]='SETTING' AND array_length(parts,1)=3 AND EXISTS(SELECT 1 FROM public.org_settings_designations d WHERE d.org_id=NEW.org_id AND d.member_id=NEW.membership_id AND d.settings_revision::text=item->>'source_revision' AND d.responsibility=parts[2] AND d.slot=parts[3] AND EXISTS(SELECT 1 FROM public.org_settings_versions v WHERE v.org_id=d.org_id AND v.revision=d.settings_revision+1 AND v.source='MEMBERSHIP_REDUCTION' AND v.source_membership_id=NEW.membership_id AND v.source_membership_revision::text=NEW.result->>'revision')))
   -- EMP-TRIP-018: a trip in progress that the ending membership started;
   -- EMP-TRIP-012: the trip it is currently responsible for.
   OR(parts[1]='TRIP' AND array_length(parts,1)=2 AND item->>'source_revision'='1' AND EXISTS(SELECT 1 FROM public.org_trips t WHERE t.org_id=NEW.org_id AND t.id::text=parts[2] AND public.org_trip_responsible_member(t.org_id,t.id)=NEW.membership_id AND t.state IN('IN_PROGRESS','PAUSED')))
   -- BR-IDN-028: an assigned asset, a delegation and a returned record. Each
   -- one names a fact of this member; the list itself is the server's.
   OR(array_length(parts,1)=2 AND item->>'source_revision'='1' AND CASE parts[1]
    WHEN 'ASSET' THEN EXISTS(SELECT 1 FROM public.org_asset_assignments a WHERE a.org_id=NEW.org_id AND a.asset_id::text=parts[2] AND a.employee_id::text=NEW.result->>'employee_id')
    WHEN 'DELEGATION' THEN EXISTS(SELECT 1 FROM public.org_delegations g WHERE g.org_id=NEW.org_id AND g.id::text=parts[2] AND NEW.membership_id IN(g.delegator_membership_id,g.delegate_membership_id))
    WHEN 'FUELING_RETURNED' THEN EXISTS(SELECT 1 FROM public.org_fuelings f WHERE f.org_id=NEW.org_id AND f.id::text=parts[2] AND f.author_membership_id=NEW.membership_id)
    WHEN 'EXPENSE_RETURNED' THEN EXISTS(SELECT 1 FROM public.org_expenses x WHERE x.org_id=NEW.org_id AND x.id::text=parts[2] AND x.author_membership_id=NEW.membership_id)
    WHEN 'TRIP_RETURNED' THEN EXISTS(SELECT 1 FROM public.org_trips t WHERE t.org_id=NEW.org_id AND t.id::text=parts[2] AND t.author_membership_id=NEW.membership_id)
    ELSE false END))
  THEN RAISE EXCEPTION USING ERRCODE='P9002',MESSAGE='handover source unavailable';END IF;
 END LOOP;
 -- EMP-TRIP-018 (B-BR-EMP-404): no trip in progress of the ending membership
 -- is left without its flag; offboarding never closes or deletes it.
 IF EXISTS(SELECT 1 FROM public.org_trips t WHERE t.org_id=NEW.org_id AND t.state IN('IN_PROGRESS','PAUSED') AND public.org_trip_responsible_member(t.org_id,t.id)=NEW.membership_id
  AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(NEW.result->'items') x WHERE x.value->>'key'='TRIP:'||t.id::text))
 THEN RAISE EXCEPTION USING ERRCODE='P9002',MESSAGE='handover source unavailable';END IF;
 NEW.occurred_at=clock_timestamp();RETURN NEW;
END $$;
