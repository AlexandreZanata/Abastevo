-- 000546: the hourly question about paid notices that were refused
-- (payments/notice-refused) reads only these rows. The table keeps every notice.
CREATE INDEX payment_inbox_conflict_idx ON payment_inbox(received_at) WHERE state = 'CONFLICT';
