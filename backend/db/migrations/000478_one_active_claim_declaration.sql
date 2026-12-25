-- 000478: a station claim has at most one active declaration. The service
-- already replaces the previous one in the same transaction; this index holds
-- the rule whatever writes. Older rows may hold more than one: the highest
-- version stays, with the same version the one that has a document, and the
-- others become superseded, as a reissue leaves them. No writer comes between
-- the two steps, so the index always finds the rows it accepts.
LOCK TABLE claim_declarations IN SHARE ROW EXCLUSIVE MODE;

UPDATE claim_declarations SET state = 'superseded'
WHERE id IN (
    SELECT id FROM (
        SELECT d.id, row_number() OVER (
            PARTITION BY d.claim_id
            ORDER BY d.version DESC,
                EXISTS (SELECT 1 FROM claim_proofs p WHERE p.declaration_id = d.id AND p.status NOT IN ('rejected', 'deleted')) DESC,
                d.created_at DESC, d.id DESC
        ) AS place
        FROM claim_declarations d WHERE d.state = 'active'
    ) active
    WHERE place > 1
);

CREATE UNIQUE INDEX claim_declarations_one_active
    ON claim_declarations (claim_id) WHERE state = 'active';
