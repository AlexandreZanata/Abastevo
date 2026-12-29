-- B-BR-FIS-196. Private psql input only, on a restored and still closed copy.
-- A backup brings back every integration grant that a company revoked after
-- it. The copy cannot know which ones, so this ends all of them that are still
-- valid, by the same append-only record as the product. Each company then
-- grants new keys in the panel. Run it again safely: it finds nothing.
--   psql -X -v operator_id=<your uuid> -v fiscal_closed=confirmed -f infra/db/fiscal-revoke-clients.sql
\set ON_ERROR_STOP on
\if :{?fiscal_closed}
\else
\warn 'stop: set ANPFUEL_FISCAL_ENABLED=false first, then pass -v fiscal_closed=confirmed'
SELECT 1/0;
\endif
BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
SET LOCAL lock_timeout = '5s';
SELECT set_config('abastevo.fiscal_operator', :'operator_id', true),
       set_config('abastevo.fiscal_closed', :'fiscal_closed', true) \gset fiscal_
DO $revoke$
DECLARE
 operator_id constant uuid:=current_setting('abastevo.fiscal_operator')::uuid;
 ended bigint;
BEGIN
 IF current_setting('abastevo.fiscal_closed')<>'confirmed' OR row_security_active('public.org_fiscal_clients')
    OR row_security_active('public.org_fiscal_client_revocations') OR row_security_active('public.org_audit_events') THEN
  RAISE EXCEPTION 'the owner of the schema must confirm that Fiscal is closed';
 END IF;
 LOCK TABLE public.org_fiscal_clients, public.org_fiscal_client_revocations IN SHARE ROW EXCLUSIVE MODE;
 CREATE TEMP TABLE fiscal_revoking ON COMMIT DROP AS
  SELECT c.org_id,c.client_id,gen_random_uuid() AS operation_id FROM public.org_fiscal_clients c
  WHERE c.expires_at>clock_timestamp() AND NOT EXISTS (SELECT FROM public.org_fiscal_client_revocations r
   WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id));
 INSERT INTO public.org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,reason_code,request_hash)
  SELECT org_id,operation_id,operator_id,'fiscal.client.revoked','fiscal.client',client_id,'restore.revoked',
   encode(sha256(convert_to('fiscal.restore.revoke.v1|'||org_id||'|'||client_id,'UTF8')),'hex') FROM pg_temp.fiscal_revoking;
 INSERT INTO public.org_fiscal_client_revocations(org_id,client_id,operation_id)
  SELECT org_id,client_id,operation_id FROM pg_temp.fiscal_revoking;
 GET DIAGNOSTICS ended=ROW_COUNT;
 RAISE NOTICE 'fiscal clients revoked: %',ended;
END
$revoke$;
COMMIT;
