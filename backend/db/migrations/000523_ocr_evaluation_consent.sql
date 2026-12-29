-- An owner may select a future camera capture for private OCR evaluation.
-- No historical reservation is selected. No photo lifetime or key changes.
ALTER TABLE evidence_sessions ADD COLUMN ocr_evaluation_consent_revision bigint
    CHECK (ocr_evaluation_consent_revision IS NULL OR (
        photo_capture_id IS NOT NULL AND ocr_evaluation_consent_revision BETWEEN 1 AND 9007199254740990
    ));
