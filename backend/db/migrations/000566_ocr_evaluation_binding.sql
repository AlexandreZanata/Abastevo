-- Existing bindings get a constant baseline so the migration does not rewrite
-- the table. Each contributor has at most one binding and the grant also
-- matches that contributor. Every new binding instance gets a fresh UUID.
ALTER TABLE account_contributor_bindings ADD COLUMN binding_instance_id uuid NOT NULL
    DEFAULT '00000000-0000-0000-0000-000000000000'::uuid;
ALTER TABLE account_contributor_bindings ALTER COLUMN binding_instance_id SET DEFAULT gen_random_uuid();

-- Signed read/write startup proves the same binding again. Keep its original
-- timestamp and instance across replays, including requests from older API
-- binaries during rollout. An actual owner or key change gets a new instance.
CREATE FUNCTION preserve_contributor_binding_instance() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF (NEW.account_id, NEW.contributor_id, NEW.key_fingerprint)
       IS DISTINCT FROM (OLD.account_id, OLD.contributor_id, OLD.key_fingerprint) THEN
        NEW.binding_instance_id := gen_random_uuid();
    ELSE
        NEW.binding_instance_id := OLD.binding_instance_id;
        NEW.bound_at := OLD.bound_at;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER account_contributor_binding_instance
BEFORE UPDATE OF account_id, contributor_id, key_fingerprint ON account_contributor_bindings
FOR EACH ROW EXECUTE FUNCTION preserve_contributor_binding_instance();

-- Earlier grants do not prove an instance. They can be revoked or replaced
-- by a fresh explicit grant after a verified binding.
ALTER TABLE privacy_training_consents ADD COLUMN ocr_evaluation_binding_id uuid;

ALTER TABLE privacy_training_consents DROP CONSTRAINT privacy_training_consents_purpose_check;
ALTER TABLE privacy_training_consents ADD CONSTRAINT privacy_training_consents_purpose_check
    CHECK (purpose IN ('TRAINING', 'OCR_EVALUATION'));
UPDATE privacy_training_consents SET purpose = 'OCR_EVALUATION' WHERE terms_version = 'training-terms-v2';
