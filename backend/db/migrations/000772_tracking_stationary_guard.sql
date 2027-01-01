-- BR-GPS-016. Per policy version, independent of the supervisor's LONG_STOP
-- alert threshold. Earlier versions and prior clients keep the four-hour default.
ALTER TABLE org_tracking_policies
 ADD COLUMN stationary_hours SMALLINT NOT NULL DEFAULT 4
 CHECK(stationary_hours BETWEEN 0 AND 12);
