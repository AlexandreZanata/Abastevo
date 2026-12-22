-- 000332: what the platform must know about every company without opening one.
-- Forced row security hides each company from the others and from platform
-- work, so nothing could list the companies waiting for approval or walk them
-- to delete expired positions. This index holds only an opaque identifier, the
-- lifecycle state and the approval facts: no name, person or business data.
-- Triggers keep it; the runtime role only reads it.
CREATE TABLE org_platform_index(
 org_id UUID PRIMARY KEY REFERENCES organizations(org_id) DEFERRABLE INITIALLY DEFERRED,
 state TEXT NOT NULL DEFAULT 'UNINITIALIZED'
  CHECK(state IN ('UNINITIALIZED','PENDING_SETUP','ACTIVE','SUSPENDED','ARCHIVED','CLOSED')),
 pilot BOOLEAN NOT NULL DEFAULT FALSE,
 approved BOOLEAN NOT NULL DEFAULT FALSE,
 requested_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
REVOKE ALL ON org_platform_index FROM PUBLIC;
CREATE INDEX org_platform_waiting_idx ON org_platform_index(requested_at,org_id)
 WHERE pilot AND NOT approved AND state='PENDING_SETUP';

CREATE FUNCTION org_platform_index_root() RETURNS trigger
 LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_platform_index(org_id,state,requested_at)
 VALUES(NEW.org_id,COALESCE(NEW.state,'UNINITIALIZED'),NEW.created_at)
 ON CONFLICT(org_id) DO UPDATE SET state=EXCLUDED.state;
 RETURN NULL;
END $$;
CREATE FUNCTION org_platform_index_terms() RETURNS trigger
 LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_platform_index(org_id,pilot,requested_at) VALUES(NEW.org_id,NEW.terms_kind='PILOT',NEW.created_at)
 ON CONFLICT(org_id) DO UPDATE SET pilot=EXCLUDED.pilot,requested_at=EXCLUDED.requested_at;
 RETURN NULL;
END $$;
CREATE FUNCTION org_platform_index_approval() RETURNS trigger
 LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_platform_index(org_id,approved) VALUES(NEW.org_id,NEW.enabled)
 ON CONFLICT(org_id) DO UPDATE SET approved=EXCLUDED.approved;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION org_platform_index_root(),org_platform_index_terms(),org_platform_index_approval() FROM PUBLIC;

-- As in 000169, forced row security is lifted only inside this transaction.
DO $$
BEGIN
 ALTER TABLE public.organizations NO FORCE ROW LEVEL SECURITY;
 ALTER TABLE public.org_onboarding_commands NO FORCE ROW LEVEL SECURITY;
 ALTER TABLE public.org_capabilities NO FORCE ROW LEVEL SECURITY;
 INSERT INTO public.org_platform_index(org_id,state,pilot,approved,requested_at)
 SELECT o.org_id,COALESCE(o.state,'UNINITIALIZED'),COALESCE(c.terms_kind='PILOT',FALSE),COALESCE(p.enabled,FALSE),COALESCE(c.created_at,o.created_at)
 FROM public.organizations o
 LEFT JOIN public.org_onboarding_commands c ON c.org_id=o.org_id AND c.kind='CREATED'
 LEFT JOIN public.org_capabilities p ON p.org_id=o.org_id AND p.capability='organizations';
 ALTER TABLE public.organizations FORCE ROW LEVEL SECURITY;
 ALTER TABLE public.org_onboarding_commands FORCE ROW LEVEL SECURITY;
 ALTER TABLE public.org_capabilities FORCE ROW LEVEL SECURITY;
END $$;

CREATE TRIGGER org_platform_index_root AFTER INSERT OR UPDATE OF state ON organizations
 FOR EACH ROW EXECUTE FUNCTION org_platform_index_root();
CREATE TRIGGER org_platform_index_terms AFTER INSERT ON org_onboarding_commands
 FOR EACH ROW WHEN(NEW.kind='CREATED') EXECUTE FUNCTION org_platform_index_terms();
CREATE TRIGGER org_platform_index_approval AFTER INSERT OR UPDATE OF enabled ON org_capabilities
 FOR EACH ROW WHEN(NEW.capability='organizations') EXECUTE FUNCTION org_platform_index_approval();
