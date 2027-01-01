-- Indexed payment conflict lookup and stable inventory pages.
CREATE INDEX fiscal_session_events ON fiscal_stripe_events(session_digest) WHERE session_digest<>'';
CREATE INDEX org_fiscal_item_sequence ON org_fiscal_entries(org_id,sku,sequence_no DESC)
 INCLUDE(recorded_at,unit,quantity_after,value_after) WHERE sku<>'';
CREATE INDEX org_fiscal_entry_day ON org_fiscal_entries(org_id,reporting_day);
CREATE INDEX org_fiscal_draft_day ON org_fiscal_drafts(org_id,reporting_day);
