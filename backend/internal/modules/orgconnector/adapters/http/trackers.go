package http

import (
	"context"
	"time"

	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	QualityPath      = "/v1/orgs/{org_id}/integrations/trackers/quality"
	ListTrackersPath = "/v1/orgs/{org_id}/integrations/trackers/list"
	SaveTrackerPath  = "/v1/orgs/{org_id}/integrations/trackers/save"
)

type signalRequest struct{ app.SignalFilter }

func (signalRequest) Credentials() orgapi.Session { return orgapi.Session{} }

type trackerListRequest struct {
	orgapi.Page
	AssetID string `json:"asset_id,omitempty"`
}

func (trackerListRequest) Credentials() orgapi.Session { return orgapi.Session{} }

type trackerSaveRequest struct {
	orgapi.Command
	BindingToken              string `json:"binding_token,omitempty"`
	TrackerID                 string `json:"tracker_id,omitempty"`
	ReplaceConnectionRevision *int64 `json:"replace_connection_revision,omitempty"`
	AssetID                   string `json:"asset_id"`
	Label                     string `json:"label"`
	DeviceCode                string `json:"device_code"`
	Provider                  string `json:"provider"`
	ExpectedSeconds           int32  `json:"expected_seconds"`
}

type trackerView struct {
	BindingToken    string          `json:"binding_token,omitempty"`
	ID              string          `json:"id"`
	Revision        int64           `json:"revision"`
	AssetID         string          `json:"asset_id"`
	AssetLabel      string          `json:"asset_label"`
	Label           string          `json:"label"`
	DeviceCode      string          `json:"device_code"`
	Provider        string          `json:"provider"`
	ExpectedSeconds int32           `json:"expected_seconds"`
	ChangedAt       time.Time       `json:"changed_at"`
	LastReceivedAt  *time.Time      `json:"last_received_at"`
	Connection      *connectionView `json:"connection"`
}

func tracker(t domain.Tracker) trackerView {
	v := trackerView{BindingToken: t.BindingToken, ID: t.ID, Revision: t.Revision, AssetID: t.AssetID, AssetLabel: t.AssetLabel, Label: t.Label,
		DeviceCode: t.DeviceCode, Provider: t.Provider, ExpectedSeconds: t.ExpectedSeconds, ChangedAt: t.ChangedAt,
		LastReceivedAt: t.LastReceivedAt}
	if t.Connection != nil {
		item := view(*t.Connection)
		v.Connection = &item
	}
	return v
}

type trackerPage struct {
	Trackers   []trackerView `json:"trackers"`
	NextCursor string        `json:"next_cursor"`
}

type trackerResponse struct {
	Tracker  trackerView `json:"tracker"`
	Replayed bool        `json:"replayed"`
}

func registerTrackers(router chi.Router, service app.TrackerCommands, gateway orgapi.Gateway, authorization access.Authorization) error {
	if err := register(router, QualityPath, gateway, authorization, app.ListTrackers, func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in signalRequest) (any, error) {
		if !in.Valid() {
			return nil, orgapi.Malformed
		}
		rows, err := service.SignalQuality(ctx, p.Scope, actor, p.MembershipID, in.SignalFilter)
		if err != nil {
			return nil, connectorError(err)
		}
		return struct {
			Items []app.SignalRow `json:"items"`
		}{rows}, nil
	}); err != nil {
		return err
	}
	if err := register(router, ListTrackersPath, gateway, authorization, app.ListTrackers, func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in trackerListRequest) (any, error) {
		page, err := in.Page.Normalize()
		if err != nil || in.AssetID != "" && !audit.ValidID(in.AssetID) {
			return nil, orgapi.Malformed
		}
		after, err := gateway.OpenCursor(p, ListTrackersPath, in.AssetID, page.Cursor)
		if err != nil {
			return nil, err
		}
		result, err := service.ListTrackers(ctx, p.Scope, actor, p.MembershipID, app.TrackerFilter{After: after, AssetID: in.AssetID, Limit: page.Limit})
		if err != nil {
			return nil, connectorError(err)
		}
		response := trackerPage{Trackers: make([]trackerView, 0, len(result.Trackers))}
		for _, t := range result.Trackers {
			response.Trackers = append(response.Trackers, tracker(t))
		}
		if result.After != "" {
			response.NextCursor, err = gateway.SealCursor(p, ListTrackersPath, in.AssetID, result.After)
		}
		return response, err
	}); err != nil {
		return err
	}
	return register(router, SaveTrackerPath, gateway, authorization, app.SaveTracker, func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in trackerSaveRequest) (any, error) {
		if (in.TrackerID == "") != (in.Revision == nil) {
			return nil, orgapi.Malformed
		}
		change := app.TrackerChange{BindingToken: in.BindingToken, OperationID: in.OperationID, TrackerID: in.TrackerID, Settings: domain.TrackerSettings{
			AssetID: in.AssetID, Label: in.Label, Provider: in.Provider, DeviceCode: in.DeviceCode, ExpectedSeconds: in.ExpectedSeconds,
		}}
		if in.Revision != nil {
			change.Revision = *in.Revision
		}
		if in.ReplaceConnectionRevision != nil {
			if *in.ReplaceConnectionRevision < 1 || in.Revision == nil {
				return nil, orgapi.Malformed
			}
			change.ReplaceConnectionRevision = *in.ReplaceConnectionRevision
		}
		result, err := service.SaveTracker(ctx, p.Scope, actor, p.MembershipID, change)
		if err != nil {
			return nil, connectorError(err)
		}
		return trackerResponse{Tracker: tracker(result.Tracker), Replayed: result.Replayed}, nil
	})
}
