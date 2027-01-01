-- BR-CHECK-010. A report that says that the vehicle cannot stay in use blocks it
-- until somebody else resolves or dismisses the report. Reports from before keep
-- their declaration and block nothing, so no vehicle stops with the release.
ALTER TABLE org_incident_reports ADD COLUMN blocks_asset BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE org_incident_reports ADD CONSTRAINT org_incident_reports_blocks_asset CHECK(NOT blocks_asset OR blocks_use) NOT VALID;
CREATE INDEX org_incident_reports_blocking ON org_incident_reports(org_id,asset_id,occurred_at) WHERE blocks_asset;

CREATE FUNCTION org_incident_report_block() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 NEW.blocks_asset=NEW.blocks_use;RETURN NEW;
END $$;
CREATE TRIGGER org_incident_report_block BEFORE INSERT ON org_incident_reports FOR EACH ROW EXECUTE FUNCTION org_incident_report_block();
