-- An immutable failed-answer manifest precedes the private transfer. A declaration never means stored.
ALTER TABLE org_checklist_run_answers DROP CONSTRAINT org_checklist_run_answers_photo_check,
 ADD COLUMN photo_document_id uuid,
 ADD COLUMN photo_sha256 text,
 ADD COLUMN photo_bytes bigint,
 ADD CONSTRAINT checklist_photo_identity UNIQUE(org_id,photo_document_id),
 ADD CONSTRAINT checklist_photo_manifest CHECK (
   (NOT photo AND num_nonnulls(photo_document_id,photo_sha256,photo_bytes)=0)
   OR (photo AND answer='NOT_OK' AND num_nonnulls(photo_document_id,photo_sha256,photo_bytes)=3
     AND photo_document_id<>'00000000-0000-0000-0000-000000000000'::uuid
     AND photo_sha256 ~ '^[0-9a-f]{64}$' AND photo_bytes BETWEEN 1 AND 5242880));

ALTER TABLE org_document_links ADD COLUMN checklist_photo_id uuid,
 ADD CONSTRAINT checklist_photo_fk FOREIGN KEY(org_id,checklist_photo_id) REFERENCES org_checklist_run_answers(org_id,photo_document_id),
 DROP CONSTRAINT org_document_links_target_kind_check,
 ADD CONSTRAINT org_document_links_target_kind_check CHECK(target_kind IN('ASSET','EMPLOYEE','METER_READING','INCIDENT','FUELING','EXPENSE','CHECKLIST_ITEM')),
 DROP CONSTRAINT org_document_links_binding,
 ADD CONSTRAINT org_document_links_binding CHECK(CASE target_kind
  WHEN 'ASSET' THEN asset_id IS NOT NULL AND asset_id=target_id AND num_nonnulls(employee_id,reading_id,held_reading_id,incident_report_id,fueling_id,expense_id,checklist_photo_id)=0
  WHEN 'EMPLOYEE' THEN employee_id IS NOT NULL AND employee_id=target_id AND num_nonnulls(asset_id,reading_id,held_reading_id,incident_report_id,fueling_id,expense_id,checklist_photo_id)=0
  WHEN 'METER_READING' THEN num_nonnulls(asset_id,employee_id,incident_report_id,fueling_id,expense_id,checklist_photo_id)=0 AND num_nonnulls(reading_id,held_reading_id)=1
   AND COALESCE(reading_id,held_reading_id)=target_id
  WHEN 'INCIDENT' THEN incident_report_id IS NOT NULL AND incident_report_id=target_id AND num_nonnulls(asset_id,employee_id,reading_id,held_reading_id,fueling_id,expense_id,checklist_photo_id)=0
  WHEN 'FUELING' THEN fueling_id IS NOT NULL AND fueling_id=target_id AND num_nonnulls(asset_id,employee_id,reading_id,held_reading_id,incident_report_id,expense_id,checklist_photo_id)=0
  WHEN 'EXPENSE' THEN expense_id IS NOT NULL AND expense_id=target_id AND num_nonnulls(asset_id,employee_id,reading_id,held_reading_id,incident_report_id,fueling_id,checklist_photo_id)=0
  WHEN 'CHECKLIST_ITEM' THEN checklist_photo_id IS NOT NULL AND checklist_photo_id=target_id AND target_id=document_id
   AND num_nonnulls(asset_id,employee_id,reading_id,held_reading_id,incident_report_id,fueling_id,expense_id)=0
  ELSE false END);

CREATE FUNCTION org_checklist_photo_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM public.org_onboarding_commands WHERE org_id=NEW.org_id AND kind='CREATED' AND terms_kind='PILOT')
 THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='checklist photo unavailable';END IF;
 IF TG_TABLE_NAME='org_document_links' THEN
   IF NOT EXISTS (
    SELECT 1 FROM public.org_checklist_run_answers a
    JOIN public.org_checklist_runs r ON (r.org_id,r.id)=(a.org_id,a.run_id)
    JOIN public.org_documents d ON (d.org_id,d.id)=(a.org_id,a.photo_document_id)
    WHERE a.org_id=NEW.org_id AND a.photo_document_id=NEW.document_id
     AND d.created_by=r.author_membership_id AND d.created_by=NEW.created_by
     AND d.original_sha256=a.photo_sha256 AND d.original_bytes=a.photo_bytes AND d.original_type='image/jpeg')
   THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid inspection evidence';END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER checklist_photo_manifest_guard BEFORE INSERT ON org_checklist_run_answers
 FOR EACH ROW WHEN (NEW.photo) EXECUTE FUNCTION org_checklist_photo_source();
CREATE TRIGGER checklist_photo_link_guard BEFORE INSERT ON org_document_links
 FOR EACH ROW WHEN (NEW.target_kind='CHECKLIST_ITEM') EXECUTE FUNCTION org_checklist_photo_source();
