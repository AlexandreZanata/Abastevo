-- 000747: a cancelled correction of a station leaves its decision row, as every
-- other move does (COR-06). The person who sent it cancels it, by hand or by
-- deleting the account, so the row names nobody. Earlier rows are all valid. One
-- transaction applies this file, so both checks read the table once, now.
ALTER TABLE station_correction_decisions
 DROP CONSTRAINT station_correction_decisions_decision_check,
 DROP CONSTRAINT station_correction_decisions_decider_check,
 ADD CONSTRAINT station_correction_decisions_decision_check CHECK(decision IN('auto_verified','accepted','rejected','expired','superseded','frozen','cancelled')),
 ADD CONSTRAINT station_correction_decisions_decider_check CHECK(decider_kind IN('system','staff') OR decider_kind='owner' AND decision='cancelled' AND decider_id='');
