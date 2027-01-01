package application

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
)

var ErrTrackerFleetDenied = errors.New("orgconnector: vehicle read permission required")

type TrackerChange struct {
	OperationID, TrackerID              string
	Revision, ReplaceConnectionRevision int64
	Settings                            domain.TrackerSettings
	BindingToken                        string `json:",omitempty"`
}

func (c TrackerChange) Validate() error {
	if c.BindingToken != "" {
		if _, err := hex.DecodeString(c.BindingToken); err != nil || len(c.BindingToken) != 64 || c.TrackerID == "" || c.ReplaceConnectionRevision != 0 {
			return domain.ErrInvalid
		}
	}
	if !audit.ValidID(c.OperationID) || c.ReplaceConnectionRevision < 0 || (c.TrackerID == "" && (c.Revision != 0 || c.ReplaceConnectionRevision != 0)) ||
		(c.TrackerID != "" && (!audit.ValidID(c.TrackerID) || c.Revision < 1)) {
		return domain.ErrInvalid
	}
	return c.Settings.Validate()
}

func (c TrackerChange) Digest(scope kernel.OrgScope) string {
	data, _ := json.Marshal(struct {
		Organization string
		Change       TrackerChange
	}{scope.OrgID().String(), c})
	return Digest(data)
}

type TrackerResult struct {
	Tracker  domain.Tracker
	Replayed bool
}

type TrackerFilter struct {
	AssetID, After string
	Limit          int
}

type TrackerPage struct {
	Trackers []domain.Tracker
	After    string
}

type SignalFilter struct {
	AssetIDs []string  `json:"asset_ids"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

func (f SignalFilter) Valid() bool {
	if len(f.AssetIDs) < 1 || len(f.AssetIDs) > 10 || f.StartsAt.IsZero() || !f.StartsAt.Before(f.EndsAt) || f.EndsAt.Sub(f.StartsAt) > 7*24*time.Hour {
		return false
	}
	seen := map[string]bool{}
	for _, asset := range f.AssetIDs {
		if !audit.ValidID(asset) || seen[asset] {
			return false
		}
		seen[asset] = true
	}
	return true
}

type SignalRow struct {
	domain.Signal
	TrackerID string `json:"tracker_id"`
	AssetID   string `json:"asset_id"`
	Label     string `json:"asset_label"`
	Provider  string `json:"provider"`
	Samples   int64  `json:"samples"`
	Ratio     *int64 `json:"coverage_permille"`
	MeanDelay *int64 `json:"mean_delay_ms"`
	PeakDelay *int64 `json:"peak_delay_ms"`
}
type TrackerCommands interface {
	SignalQuality(context.Context, kernel.OrgScope, organization.CompanyActor, string, SignalFilter) ([]SignalRow, error)
	SaveTracker(context.Context, kernel.OrgScope, organization.CompanyActor, string, TrackerChange) (TrackerResult, error)
	ListTrackers(context.Context, kernel.OrgScope, organization.CompanyActor, string, TrackerFilter) (TrackerPage, error)
}
