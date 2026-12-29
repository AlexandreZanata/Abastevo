package application

import (
	"context"
	"encoding/json"
	"errors"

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
}

func (c TrackerChange) Validate() error {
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

type TrackerCommands interface {
	SaveTracker(context.Context, kernel.OrgScope, organization.CompanyActor, string, TrackerChange) (TrackerResult, error)
	ListTrackers(context.Context, kernel.OrgScope, organization.CompanyActor, string, TrackerFilter) (TrackerPage, error)
}
