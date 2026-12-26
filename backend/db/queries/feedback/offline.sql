-- name: ClaimOfflineReceipt :execrows
-- A unique key serializes competing deliveries inside the write transaction.
INSERT INTO feedback_offline_receipts (key_digest, account_id, intent_digest, created_comment_id)
VALUES (@key_digest, @account_id, @intent_digest, @created_comment_id)
ON CONFLICT (key_digest) DO NOTHING;

-- name: OwnOfflineReceipt :one
SELECT created_comment_id FROM feedback_offline_receipts
WHERE key_digest = @key_digest AND account_id = @account_id AND intent_digest = @intent_digest;

-- name: EraseOfflineReceipts :execrows
DELETE FROM feedback_offline_receipts r
WHERE r.account_id = @account_id AND r.key_digest IN (
    SELECT e.key_digest FROM feedback_offline_receipts e
    WHERE e.account_id = @account_id ORDER BY e.key_digest LIMIT 32
);
