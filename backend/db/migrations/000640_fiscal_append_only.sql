-- B-BR-FIS-191. Keep Fiscal history append-only from this transaction on.
-- The runtime role script gives the serving login SELECT, INSERT, UPDATE and
-- DELETE on every table created after it. Those grants stay until an operator
-- applies the script again, and the additive release grants never remove them.
-- Take them away here, from every login and from PUBLIC:
--  * the history keeps reading and appending;
--  * the private journals keep nothing. Only the restricted operator uses
--    them, and the administrator grants it after the migrations;
--  * org_fiscal_usage counts a term with UPDATE, but no query removes a term.
--
-- Excluded on purpose: org_fiscal_attempts prunes its expired rows, and
-- fiscal_journal_permits already belongs to the administrator alone.
DO $$
DECLARE
 history constant regclass[]:=ARRAY[
  'public.org_fiscal_entries','public.org_fiscal_drafts','public.org_fiscal_cash','public.org_fiscal_schedules',
  'public.org_fiscal_products','public.org_fiscal_clients','public.org_fiscal_client_revocations','public.org_fiscal_requests',
  'public.fiscal_checkouts','public.fiscal_checkout_resolutions','public.fiscal_stripe_events'
 ]::regclass[];
 journals constant regclass[]:=ARRAY[
  'public.org_fiscal_dps_series','public.org_fiscal_dps_jobs','public.org_fiscal_dps_steps',
  'public.org_fiscal_nfe_issuers','public.org_fiscal_nfe_series','public.org_fiscal_nfe_jobs','public.org_fiscal_nfe_steps'
 ]::regclass[];
 counters constant regclass:='public.org_fiscal_usage'::regclass;
 held record;
BEGIN
 FOR held IN
  SELECT DISTINCT c.oid::regclass AS target,CASE WHEN a.grantee=0 THEN 'PUBLIC' ELSE quote_ident(r.rolname) END AS holder,
   CASE WHEN c.oid=ANY(journals) THEN 'ALL' WHEN c.oid=counters THEN 'DELETE,TRUNCATE' ELSE 'UPDATE,DELETE,TRUNCATE' END AS taken
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL (
   SELECT grantee FROM pg_catalog.aclexplode(c.relacl)
   UNION SELECT e.grantee FROM pg_catalog.pg_attribute t CROSS JOIN LATERAL pg_catalog.aclexplode(t.attacl) e
    WHERE t.attrelid=c.oid AND NOT t.attisdropped
  ) a
  LEFT JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE (c.oid=ANY(history) OR c.oid=ANY(journals) OR c.oid=counters) AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE %s ON TABLE %s FROM %s',held.taken,held.target,held.holder);
 END LOOP;
 IF EXISTS (
  SELECT FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  WHERE a.grantee<>c.relowner AND (c.oid=ANY(journals)
   OR (c.oid=ANY(history) AND a.privilege_type IN ('UPDATE','DELETE','TRUNCATE'))
   OR (c.oid=counters AND a.privilege_type IN ('DELETE','TRUNCATE')))
 ) OR EXISTS (
  SELECT FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute t ON t.attrelid=c.oid
  CROSS JOIN LATERAL pg_catalog.aclexplode(t.attacl) a
  WHERE a.grantee<>c.relowner AND (c.oid=ANY(journals) OR (c.oid=ANY(history) AND a.privilege_type='UPDATE'))
 ) THEN
  RAISE EXCEPTION 'a login still holds more on a Fiscal relation than its rule allows';
 END IF;
END $$;

-- A policy for every command also let a mistaken grant change the rows of the
-- current company. Reading and appending are the only commands left. The
-- journals and the goods profiles already had this pair.
DROP POLICY org_fiscal_entries_scope ON org_fiscal_entries;
CREATE POLICY org_fiscal_entries_read ON org_fiscal_entries FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_entries_append ON org_fiscal_entries FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_drafts_scope ON org_fiscal_drafts;
CREATE POLICY org_fiscal_drafts_read ON org_fiscal_drafts FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_drafts_append ON org_fiscal_drafts FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_cash_scope ON org_fiscal_cash;
CREATE POLICY org_fiscal_cash_read ON org_fiscal_cash FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_cash_append ON org_fiscal_cash FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_schedules_scope ON org_fiscal_schedules;
CREATE POLICY org_fiscal_schedules_read ON org_fiscal_schedules FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_schedules_append ON org_fiscal_schedules FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_clients_scope ON org_fiscal_clients;
CREATE POLICY org_fiscal_clients_read ON org_fiscal_clients FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_clients_append ON org_fiscal_clients FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_client_revocations_scope ON org_fiscal_client_revocations;
CREATE POLICY org_fiscal_client_revocations_read ON org_fiscal_client_revocations FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_client_revocations_append ON org_fiscal_client_revocations FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY org_fiscal_requests_scope ON org_fiscal_requests;
CREATE POLICY org_fiscal_requests_read ON org_fiscal_requests FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_requests_append ON org_fiscal_requests FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

DROP POLICY fiscal_checkout_scope ON fiscal_checkouts;
CREATE POLICY fiscal_checkout_read ON fiscal_checkouts FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY fiscal_checkout_append ON fiscal_checkouts FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

-- The provider inbox names no company, so its rows have no scope to compare.
-- It accepts new events and reading, and nothing else.
ALTER TABLE fiscal_stripe_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_stripe_events FORCE ROW LEVEL SECURITY;
CREATE POLICY fiscal_stripe_events_read ON fiscal_stripe_events FOR SELECT USING (true);
CREATE POLICY fiscal_stripe_events_append ON fiscal_stripe_events FOR INSERT WITH CHECK (true);
