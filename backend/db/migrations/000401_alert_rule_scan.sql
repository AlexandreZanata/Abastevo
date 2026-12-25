-- 000401: the keyset walk of the alert fan-out over enabled rules (B-BR-PR37).
CREATE INDEX alert_rules_enabled_idx ON alert_rules (account_id, rule_id) WHERE enabled AND NOT deleted;
