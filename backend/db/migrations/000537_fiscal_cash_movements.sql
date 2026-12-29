-- B-BR-FIS-043. Seek directly into a company reporting month and
-- preserve the existing covering index for aggregate-only cash reads.
CREATE INDEX org_fiscal_cash_movements
 ON org_fiscal_cash (org_id,reporting_day DESC,recorded_at DESC,operation_id DESC)
 WHERE kind<>'MATCH';

-- Only charged reads. The existing checks still prohibit a write ID
-- or an uncharged replay on any read, including this new action.
ALTER TABLE org_fiscal_requests
 DROP CONSTRAINT org_fiscal_requests_action_check,
 ADD CONSTRAINT org_fiscal_requests_action_check CHECK (action IN
   ('report/read','overview/read','entries/post','drafts/create','cash/read','cash/history','cash/record',
    'cash/terms','cash/agenda','cash/schedule','stock/history','cash/movements'));
