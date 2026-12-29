-- B-BR-FIS-033. Each successful stock card page is a charged read.
-- Preserve the separate write/operation and uncharged-replay checks.
ALTER TABLE org_fiscal_requests
 DROP CONSTRAINT org_fiscal_requests_action_check,
 ADD CONSTRAINT org_fiscal_requests_action_check CHECK (action IN
   ('report/read','overview/read','entries/post','drafts/create','cash/read','cash/history','cash/record',
    'cash/terms','cash/agenda','cash/schedule','stock/history'));
