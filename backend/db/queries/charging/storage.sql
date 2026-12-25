-- Private staging ports for EV charging/reference batches, not public
-- reads. Callers stage verified batches atomically; per-batch census is
-- checked before any read. No Directory writes; station links stay null
-- until a reviewed linking unit populates them.

-- name: RecordChargingBatch :one
INSERT INTO charging_batches(id,format,profile_id,source_revision,manifest_sha256,input_count,accepted_count)
VALUES(@id::uuid,@format,@profile_id,@source_revision,@manifest_sha256,@input_count::int,@accepted_count::int)
ON CONFLICT DO NOTHING RETURNING id;

-- name: StageChargingPlace :one
INSERT INTO charging_places(id,batch_id,entity_key,external_id,name,country,latitude,longitude,public_access,reported_points)
VALUES(@id::uuid,@batch_id::uuid,@entity_key,@external_id,@name,@country,@latitude,@longitude,@public_access,@reported_points::int)
ON CONFLICT DO NOTHING RETURNING id;

-- name: StageChargingConnectionGroup :one
INSERT INTO charging_connection_groups(id,batch_id,place_id,entity_key,external_id,connector_code,raw_connector_code,current,power_w,reported_quantity)
VALUES(@id::uuid,@batch_id::uuid,@place_id::uuid,@entity_key,@external_id,@connector_code,@raw_connector_code,@current,sqlc.narg(power_w)::int,sqlc.narg(reported_quantity)::int)
ON CONFLICT DO NOTHING RETURNING id;

-- name: StageChargingVehicleReference :one
INSERT INTO charging_vehicle_references(id,batch_id,entity_key,model_code)
VALUES(@id::uuid,@batch_id::uuid,@entity_key,@model_code)
ON CONFLICT DO NOTHING RETURNING id;

-- name: ChargingBatchCounts :one
SELECT count(*) FILTER (WHERE kind = 'place') AS places,
 count(*) FILTER (WHERE kind = 'group') AS groups,
 count(*) FILTER (WHERE kind = 'vehicle') AS vehicles
FROM (
 SELECT 'place' AS kind FROM charging_places WHERE batch_id = @batch_id::uuid
 UNION ALL SELECT 'group' FROM charging_connection_groups WHERE batch_id = @batch_id::uuid
 UNION ALL SELECT 'vehicle' FROM charging_vehicle_references WHERE batch_id = @batch_id::uuid
) AS census;

-- name: FindChargingBatchByManifest :one
SELECT id FROM charging_batches WHERE manifest_sha256 = @manifest_sha256 LIMIT 1;

-- name: ChargingPlacePage :many
SELECT p.id,p.entity_key,p.external_id,p.name,p.country,p.latitude,p.longitude,p.public_access,p.reported_points
FROM charging_places p
JOIN charging_batches b ON b.id = p.batch_id
WHERE b.profile_id = @profile::text
 AND (@revision::text = '' OR b.source_revision = @revision::text)
 AND (p.id::text > @after_id::text OR @after_id::text = '')
ORDER BY p.id::text LIMIT @limit_plus_one::int;

-- name: ChargingPlaceDetail :one
SELECT p.id,p.entity_key,p.external_id,p.name,p.country,p.latitude,p.longitude,p.public_access,p.reported_points,
 b.profile_id,b.source_revision
FROM charging_places p
JOIN charging_batches b ON b.id = p.batch_id
WHERE p.id = @id::uuid;

-- name: ChargingGroupsForPlace :many
SELECT id,entity_key,external_id,connector_code,raw_connector_code,current,power_w,reported_quantity
FROM charging_connection_groups WHERE place_id = @place_id::uuid ORDER BY entity_key;

-- name: ChargingBatchCoverage :one
SELECT b.profile_id,b.source_revision,b.input_count,b.accepted_count,
 (SELECT count(*) FROM charging_places WHERE batch_id = b.id) AS places,
 (SELECT count(*) FROM charging_connection_groups WHERE batch_id = b.id) AS groups,
 (SELECT count(*) FROM charging_vehicle_references WHERE batch_id = b.id) AS vehicles
FROM charging_batches b WHERE b.id = @batch_id::uuid;

-- name: LatestChargingBatch :one
SELECT id,profile_id,source_revision FROM charging_batches
WHERE profile_id = @profile::text ORDER BY stored_at DESC LIMIT 1;

-- name: FindChargingBatch :one
SELECT id FROM charging_batches WHERE profile_id = @profile::text AND (@revision::text = '' OR source_revision = @revision::text) ORDER BY stored_at DESC LIMIT 1;

-- name: CreateChargingObservation :one
INSERT INTO charging_observations(id,account_id,place_id,connector_code,price_milli_brl_per_kwh,condition,observed_day,note,operational_event,operational_scope,operational_group_id,operational_observed_at)
VALUES(@id::uuid,@account_id::uuid,sqlc.narg(place_id)::uuid,@connector_code,sqlc.narg(price)::int,@condition,@observed_day::date,@note,sqlc.narg(operational_event)::text,sqlc.narg(operational_scope)::text,sqlc.narg(operational_group_id)::uuid,sqlc.narg(operational_observed_at)::timestamptz)
ON CONFLICT DO NOTHING RETURNING id, revision;

-- An approval follows its text: it moves with a correction that keeps the
-- note and ends with one that changes it (B-BR-EV-13).
-- name: CorrectChargingObservation :one
UPDATE charging_observations SET connector_code = @connector_code,price_milli_brl_per_kwh = sqlc.narg(price)::int,
 note_approved_revision = CASE WHEN note = @note AND note_approved_revision = revision THEN revision + 1 END,
 condition = @condition,observed_day = @observed_day::date,note = @note,operational_event=sqlc.narg(operational_event)::text, operational_scope=sqlc.narg(operational_scope)::text, operational_group_id=sqlc.narg(operational_group_id)::uuid, operational_observed_at=sqlc.narg(operational_observed_at)::timestamptz,revision=revision+1,updated_at=clock_timestamp()
WHERE account_id = @account_id::uuid AND id = @id::uuid AND NOT deleted AND revision = @expected::bigint
RETURNING revision;

-- name: WithdrawChargingObservation :one
UPDATE charging_observations SET deleted=true,revision=revision+1,updated_at=clock_timestamp()
WHERE account_id = @account_id::uuid AND id = @id::uuid AND NOT deleted AND revision = @expected::bigint
RETURNING revision;

-- name: CountAccountObservations :one
SELECT count(*) FROM charging_observations WHERE account_id = @account_id::uuid AND NOT deleted;

-- name: VoteHelpfulness :one
INSERT INTO charging_helpfulness_votes(id,account_id,observation_id,choice,client_submission_id)
VALUES(@id::uuid,@account_id::uuid,@observation_id::uuid,@choice,@submission_id)
ON CONFLICT (account_id, client_submission_id) DO NOTHING RETURNING id;

-- name: HelpfulnessTally :one
SELECT
 (SELECT count(*) FROM charging_helpfulness_votes WHERE observation_id = @observation_id::uuid AND choice = 'HELPFUL' AND deleted_at IS NULL) AS helpful,
 (SELECT count(*) FROM charging_helpfulness_votes WHERE observation_id = @observation_id::uuid AND choice = 'NOT_HELPFUL' AND deleted_at IS NULL) AS not_helpful;

-- name: ReportObservation :one
INSERT INTO charging_observation_reports(id,account_id,observation_id,reason,detail)
VALUES(@id::uuid,@account_id::uuid,@observation_id::uuid,@reason,@detail)
ON CONFLICT (account_id, observation_id) DO NOTHING RETURNING id;

-- name: ChargingObservationReported :one
SELECT EXISTS (SELECT 1 FROM charging_observation_reports WHERE observation_id = @observation_id::uuid);

-- name: HideObservation :execrows
UPDATE charging_observations SET hidden_at = COALESCE(hidden_at, clock_timestamp()) WHERE id = @id::uuid AND NOT deleted;

-- name: ReviewObservationNote :exec
UPDATE charging_observations SET note_approved_revision = CASE WHEN @publish::bool THEN revision END
WHERE id = @id::uuid AND NOT deleted;

-- The text leaves the database only after its approval (B-BR-EV-13).

-- name: ObservationProjection :many
SELECT o.id,o.connector_code,o.price_milli_brl_per_kwh,o.condition,o.observed_day,
 (CASE WHEN o.note_approved_revision = o.revision THEN o.note ELSE '' END)::text AS note,o.operational_event,o.operational_scope,o.operational_group_id,o.operational_observed_at,
 (SELECT count(*) FROM charging_helpfulness_votes WHERE observation_id = o.id AND choice = 'HELPFUL' AND deleted_at IS NULL) AS helpful,
 (SELECT count(*) FROM charging_helpfulness_votes WHERE observation_id = o.id AND choice = 'NOT_HELPFUL' AND deleted_at IS NULL) AS not_helpful
FROM charging_observations o
WHERE o.place_id = @place_id::uuid AND NOT o.deleted AND o.hidden_at IS NULL
 AND o.observed_day >= @since::date
ORDER BY o.observed_day DESC, o.id::text LIMIT @limit_plus_one::int;

-- name: ObservationsForAccount :many
SELECT id,place_id,connector_code,price_milli_brl_per_kwh,condition,observed_day,note,revision,operational_event,operational_scope,operational_group_id,operational_observed_at
FROM charging_observations
WHERE account_id = @account_id::uuid AND NOT deleted
 AND (sqlc.narg(place_filter)::uuid IS NULL OR place_id = sqlc.narg(place_filter)::uuid)
ORDER BY observed_day DESC, id::text LIMIT @limit_plus_one::int;

-- name: ObservationOwner :one
SELECT account_id, hidden_at FROM charging_observations WHERE id = @id::uuid AND NOT deleted;

-- name: HelpfulnessSubmissionExists :one
SELECT id FROM charging_helpfulness_votes WHERE account_id = @account_id::uuid AND client_submission_id = @submission_id;

-- name: ChargingObservationByID :one
SELECT * FROM charging_observations WHERE id = @id::uuid FOR UPDATE;

-- name: OperationalChargingGroup :one
SELECT id,place_id,connector_code,reported_quantity FROM charging_connection_groups WHERE id = @id::uuid FOR SHARE;

-- name: ChargingCommandReceipt :one
SELECT kind,target_id,request_sha256,result_revision FROM charging_observation_commands
WHERE account_id = @account_id::uuid AND operation_id = @operation_id::uuid;

-- name: RecordChargingCommand :exec
INSERT INTO charging_observation_commands(account_id,operation_id,target_id,kind,request_sha256,result_revision)
VALUES(@account_id::uuid,@operation_id::uuid,@target_id::uuid,@kind,@request_sha256,@result_revision::bigint);

-- name: CurrentCatalogActivation :one
-- The day on which the catalogue that people see was published (B-BR-HEALTH-04).
SELECT a.activated_at FROM charging_catalog_current AS c
JOIN charging_catalog_activations AS a ON a.batch_id = c.batch_id
WHERE c.singleton
ORDER BY a.id DESC
LIMIT 1;
