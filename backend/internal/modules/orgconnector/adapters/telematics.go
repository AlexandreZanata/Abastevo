package adapters

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgconnector"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	tracking "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type TelematicsCredentials interface {
	SecretFor(context.Context, kernel.OrgScope, domain.CredentialRef) ([]byte, error)
}

type trackingEvidence interface {
	LockTripTx(context.Context, syncapp.DBTX, kernel.OrgScope, string) error
	PolicyTx(context.Context, syncapp.DBTX, kernel.OrgScope) (tracking.PolicyVersion, error)
	SessionOfTripTx(context.Context, syncapp.DBTX, kernel.OrgScope, string) (tracking.SessionRecord, error)
}

// VehicleGPSKey is explicitly scoped to a separately reviewed purpose and
// approval revision. A quality-only integration must leave this port nil.
type VehicleGPSKey func(context.Context, kernel.OrgScope, domain.Approval) ([]byte, error)

type vehicleProjection interface {
	ProjectVehicleGPSTx(context.Context, syncapp.DBTX, kernel.OrgScope, string, string, string, []tracking.StoredFix) error
}

type Telematics struct {
	VehicleGPS  VehicleGPSKey
	Access      Access
	Credentials TelematicsCredentials
	Tracking    trackingEvidence
	Trips       tracking.Trips
}

type observation struct {
	Speed    *int32          `json:"speed_cm_s,omitempty"`
	Bearing  *int16          `json:"bearing_deg,omitempty"`
	Lat      *int32          `json:"lat_e7,omitempty"`
	Lon      *int32          `json:"lon_e7,omitempty"`
	Accuracy *int32          `json:"accuracy_m,omitempty"`
	At       time.Time       `json:"observed_at"`
	Quality  quality.Quality `json:"quality"`
}

type evidenceBatch struct {
	DeviceCode string        `json:"device_code,omitempty"`
	Version    int           `json:"schema_version"`
	ID         string        `json:"batch_id"`
	Trip       string        `json:"trip_id"`
	Asset      string        `json:"asset_id"`
	Samples    []observation `json:"observations"`
}

type TelematicsReceipt struct {
	Provider                           string
	Precise, Approximate, Insufficient int32
	ReceivedAt                         time.Time
	Replayed                           bool
}

// Accept is the vendor-neutral evidence port. A reviewed credential source
// supplies only the scoped signing key. The normal phone recording pipeline
// keeps its separate device proof and raw track ownership.
func (s Telematics) Accept(ctx context.Context, scope kernel.OrgScope, connectionID string, raw []byte, signature string) (TelematicsReceipt, error) {
	if s.Tracking == nil || s.Trips == nil {
		return TelematicsReceipt{}, app.ErrUnavailable
	}
	var batch evidenceBatch
	if len(raw) > orgapi.MaxBodyBytes || httpapi.DecodeJSON(raw, &batch) != nil || (batch.Version != 1 && batch.Version != 2) ||
		!audit.ValidID(batch.ID) || !audit.ValidID(batch.Trip) || !audit.ValidID(batch.Asset) ||
		len(batch.Samples) == 0 || len(batch.Samples) > tracking.MaxFixes || len(signature) != 64 {
		return TelematicsReceipt{}, domain.ErrInvalid
	}
	if batch.Version == 2 && s.VehicleGPS == nil {
		return TelematicsReceipt{}, domain.ErrDenied
	}
	if batch.Version == 1 && batch.DeviceCode != "" {
		return TelematicsReceipt{}, domain.ErrInvalid
	}
	if batch.Version == 1 && s.Credentials == nil {
		return TelematicsReceipt{}, app.ErrUnavailable
	}
	tag, err := hex.DecodeString(signature)
	if err != nil {
		return TelematicsReceipt{}, domain.ErrDenied
	}
	digest := sha256.Sum256(raw)
	var receipt TelematicsReceipt
	err = s.Access.WithActive(ctx, scope, domain.Telematics, connectionID, batch.Asset, func(ctx context.Context, tx pgx.Tx, approved domain.Approval) error {
		if int64(len(raw)) > approved.MaxBytes || len(batch.Samples) > int(approved.MaxItems) {
			return domain.ErrInvalid
		}
		var secret []byte
		var err error
		prefix := "abastevo.telematics.v1"
		if batch.Version == 2 {
			prefix = "abastevo.telematics.v2"
			secret, err = s.VehicleGPS(ctx, scope, approved)
		} else {
			secret, err = s.Credentials.SecretFor(ctx, scope, approved.Credential)
		}
		if err != nil {
			return app.ErrUnavailable
		}
		if len(secret) < 32 {
			return domain.ErrDenied
		}
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(prefix + "\n" + scope.OrgID().String() + "\n" + connectionID + "\n"))
		mac.Write(raw)
		if !hmac.Equal(tag, mac.Sum(nil)) {
			return domain.ErrDenied
		}
		q := db.New(tx)
		at, err := q.ReadConnectionClock(ctx)
		if err != nil || !at.Valid {
			return app.ErrUnavailable
		}
		var trackerID string
		if batch.Version == 2 {
			trackerID, err = checkTracker(ctx, q, scope.OrgID().String(), connectionID, approved.Provider, batch)
			if err != nil {
				return err
			}
		}
		session, evidence, err := s.tripEvidence(ctx, tx, scope, batch, at.Time)
		if err != nil {
			return err
		}
		fixes, err := batch.positions(at.Time)
		if err != nil {
			return err
		}
		receipt, err = persistEvidence(ctx, q, scope.OrgID().String(), connectionID, approved.Provider,
			batch, session, trackerID, hex.EncodeToString(digest[:]), evidence, at)
		if err != nil || receipt.Replayed || batch.Version == 1 {
			return err
		}
		projection, ok := s.Tracking.(vehicleProjection)
		if !ok {
			return app.ErrUnavailable
		}
		return projection.ProjectVehicleGPSTx(ctx, tx, scope, batch.Trip, session, batch.ID, fixes)
	})
	if err != nil {
		return TelematicsReceipt{}, err
	}
	return receipt, nil
}

// The signed envelope identifies the equipment once the organization has
// bound it. A legacy connection accepts only its existing device-less format.
// WithActive holds the organization lock against simultaneous registration.
func checkTracker(ctx context.Context, q *db.Queries, org, connectionID, provider string, batch evidenceBatch) (string, error) {
	row, err := q.ReadVehicleTrackerIdentity(ctx, db.ReadVehicleTrackerIdentityParams{
		OrgID: org, AssetID: batch.Asset,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if batch.DeviceCode == "" {
			return "", nil
		}
		return "", domain.ErrDenied
	}
	if err != nil {
		return "", app.ErrUnavailable
	}
	if row.ConnectionID != connectionID || row.ProviderCode != provider || row.DeviceCode != batch.DeviceCode || row.State != "ACTIVE" {
		return "", domain.ErrDenied
	}
	return row.ID, nil
}

func (s Telematics) tripEvidence(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, batch evidenceBatch, received time.Time) (string, TelematicsReceipt, error) {
	if err := s.Tracking.LockTripTx(ctx, tx, scope, batch.Trip); err != nil {
		if errors.Is(err, tracking.ErrNotFound) {
			return "", TelematicsReceipt{}, domain.ErrDenied
		}
		return "", TelematicsReceipt{}, err
	}
	current, err := s.Trips.ReadTripTx(ctx, tx, scope, batch.Trip)
	if err != nil {
		return "", TelematicsReceipt{}, err
	}
	if current.State != trip.InProgress || current.AssetID != batch.Asset {
		return "", TelematicsReceipt{}, domain.ErrDenied
	}
	session, err := s.Tracking.SessionOfTripTx(ctx, tx, scope, batch.Trip)
	if errors.Is(err, tracking.ErrNotFound) {
		return "", TelematicsReceipt{}, domain.ErrDenied
	}
	if err != nil {
		return "", TelematicsReceipt{}, err
	}
	policy, err := s.Tracking.PolicyTx(ctx, tx, scope)
	if err != nil {
		return "", TelematicsReceipt{}, err
	}
	if policy.Policy == quality.PolicyOff || policy.Revision != session.PolicyRevision ||
		current.AuthorMembershipID != session.OwnerMembershipID || len(session.Transitions) == 0 {
		return "", TelematicsReceipt{}, domain.ErrDenied
	}
	if batch.Version == 2 {
		_, err := db.New(tx).LockVehicleGPSDriver(ctx, db.LockVehicleGPSDriverParams{OrgID: scope.OrgID().String(), MembershipID: session.OwnerMembershipID})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", TelematicsReceipt{}, domain.ErrDenied
		}
		if err != nil {
			return "", TelematicsReceipt{}, app.ErrUnavailable
		}
	}
	latest := session.Transitions[len(session.Transitions)-1]
	if latest.State != quality.Recording {
		return "", TelematicsReceipt{}, domain.ErrDenied
	}
	var counts TelematicsReceipt
	var previous time.Time
	for _, sample := range batch.Samples {
		if sample.At.IsZero() || sample.At.Before(latest.At) || sample.At.After(received) ||
			!previous.IsZero() && !sample.At.After(previous) {
			return "", TelematicsReceipt{}, domain.ErrInvalid
		}
		previous = sample.At
		switch sample.Quality {
		case quality.QualityPrecise:
			if latest.Permission != quality.PermissionPrecise {
				return "", TelematicsReceipt{}, domain.ErrDenied
			}
			counts.Precise++
		case quality.QualityApproximate:
			counts.Approximate++
		case quality.QualityInsufficient:
			counts.Insufficient++
		default:
			return "", TelematicsReceipt{}, domain.ErrInvalid
		}
	}
	return session.ID, counts, nil
}

// Version 2 accepts only precise, in-range samples under a precise recording.
func (batch evidenceBatch) positions(received time.Time) ([]tracking.StoredFix, error) {
	var fixes []tracking.StoredFix
	for _, sample := range batch.Samples {
		if batch.Version == 1 {
			if sample.Lat != nil || sample.Lon != nil || sample.Accuracy != nil || sample.Speed != nil || sample.Bearing != nil {
				return nil, domain.ErrInvalid
			}
			continue
		}
		if sample.Quality != quality.QualityPrecise || sample.Lat == nil || sample.Lon == nil || sample.Accuracy == nil || *sample.Accuracy > quality.MaxPreciseAccuracyMetres {
			return nil, domain.ErrInvalid
		}
		fix := quality.LiveFix{CollectedAt: sample.At, ReceivedAt: received, Lat: *sample.Lat, Lon: *sample.Lon, Accuracy: *sample.Accuracy, Speed: sample.Speed, Bearing: sample.Bearing, Source: "VEHICLE_GPS", OperationID: batch.ID}
		if fix.Validate() != nil {
			return nil, domain.ErrInvalid
		}
		fixes = append(fixes, tracking.StoredFix{At: fix.CollectedAt, Lat: fix.Lat, Lon: fix.Lon, Accuracy: fix.Accuracy, Speed: fix.Speed, Bearing: fix.Bearing})
	}
	return fixes, nil
}

func persistEvidence(ctx context.Context, q *db.Queries, org, connection, provider string, batch evidenceBatch, session, trackerID, digest string,
	counts TelematicsReceipt, at pgtype.Timestamptz,
) (TelematicsReceipt, error) {
	var observed []pgtype.Timestamptz
	if trackerID != "" {
		for _, sample := range batch.Samples {
			observed = append(observed, pgtype.Timestamptz{Time: sample.At.UTC(), Valid: true})
		}
	}
	inserted, err := q.AddTelematicsEvidence(ctx, db.AddTelematicsEvidenceParams{OrgID: org, ConnectionID: connection,
		BatchID: batch.ID, TripID: batch.Trip, SessionID: session, ObservedAt: observed, TrackerID: trackerID, ProviderCode: provider, PayloadHash: digest,
		Precise: counts.Precise, Approximate: counts.Approximate, Insufficient: counts.Insufficient, ReceivedAt: at})
	if err != nil {
		return TelematicsReceipt{}, err
	}
	row, err := q.ReadTelematicsEvidence(ctx, db.ReadTelematicsEvidenceParams{OrgID: org, ConnectionID: connection, BatchID: batch.ID})
	if err != nil {
		return TelematicsReceipt{}, err
	}
	if row.PayloadHash != digest {
		return TelematicsReceipt{}, domain.ErrConflict
	}
	return TelematicsReceipt{Provider: row.ProviderCode, Precise: row.Precise, Approximate: row.Approximate,
		Insufficient: row.Insufficient, ReceivedAt: row.ReceivedAt.Time.UTC(), Replayed: inserted == 0}, nil
}
