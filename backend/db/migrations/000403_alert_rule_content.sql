-- 000403: an alert is new when the rule content was saved again, not when it
-- was switched off and on (B-BR-PR33). The default keeps the previous binary
-- writing.
ALTER TABLE alert_rules ADD COLUMN content_revision BIGINT NOT NULL DEFAULT 1;
