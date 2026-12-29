-- B-BR-FIS-044. A successful lookup is one charged ledger read.
-- Retain the independent write-ID, replay, uniqueness and RLS rules.
ALTER TABLE org_fiscal_requests
 DROP CONSTRAINT org_fiscal_requests_action_check,
 ADD CONSTRAINT org_fiscal_requests_action_check CHECK (action IN
   ('report/read','overview/read','entries/post','drafts/create','cash/read','cash/history','cash/record',
    'cash/terms','cash/agenda','cash/schedule','stock/history','cash/movements','stock/read'));
