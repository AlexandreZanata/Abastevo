-- B-BR-FIS-193. A signed status read leaves a free receipt, which counts in
-- the rolling limit of its client. The receipt never keeps the identifier
-- that was asked about, because nothing proves that such an operation exists.
-- Extend the current vocabulary instead of repeating it, so that an earlier
-- migration that adds another action is preserved.
DO $$
DECLARE
 prior text;
BEGIN
 SELECT pg_get_expr(conbin,conrelid) INTO STRICT prior FROM pg_constraint
 WHERE conrelid='public.org_fiscal_requests'::regclass AND conname='org_fiscal_requests_action_check';
 EXECUTE format('ALTER TABLE public.org_fiscal_requests DROP CONSTRAINT org_fiscal_requests_action_check,
  ADD CONSTRAINT org_fiscal_requests_action_check CHECK ((%s) OR action=%L)',prior,'operations/read');
END $$;
ALTER TABLE org_fiscal_requests
 DROP CONSTRAINT org_fiscal_requests_check1,
 ADD CONSTRAINT org_fiscal_requests_free_check CHECK (
  CASE WHEN action='operations/read' THEN NOT charged AND operation_id IS NULL ELSE charged OR operation_id IS NOT NULL END);
