-- BR-FLEET-013 (B-BR-EMP-684). Which periods of holding an asset already had
-- their expected end told. org_asset_tenures is a history that no command
-- updates, so the mark is a row beside it. Additive: the previous release
-- never reads or writes this table, and no existing row is written.
CREATE TABLE org_asset_tenure_alerts(
 org_id UUID NOT NULL,
 tenure_id UUID NOT NULL,
 told_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,tenure_id),
 FOREIGN KEY(org_id,tenure_id) REFERENCES org_asset_tenures(org_id,id)
);
ALTER TABLE org_asset_tenure_alerts ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_asset_tenure_alerts FORCE ROW LEVEL SECURITY;
CREATE POLICY org_asset_tenure_alerts_scope ON org_asset_tenure_alerts
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_asset_tenure_alerts FROM PUBLIC;
CREATE TRIGGER org_asset_tenure_alerts_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_asset_tenure_alerts FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
