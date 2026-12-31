package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/jackc/pgx/v5"
)

func alertFingerprint(org, unit string, ids []string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{"tracking.alerts.v1", org, unit, strings.Join(ids, ",")}, "|")))
	return hex.EncodeToString(sum[:])
}

func alertWindow(ctx context.Context, tx pgx.Tx, org, unit string, request app.AlertRequest, size int32) (app.AlertWindow, error) {
	var window app.AlertWindow
	if request.Skip {
		return window, nil
	}
	known := request.Known
	if known == nil {
		known = []string{}
	}
	rows, err := trackingq.New(tx).AlertWindow(ctx, trackingq.AlertWindowParams{OrgID: org, Unit: unit, Known: known, WindowSize: size})
	if err != nil {
		return window, err
	}
	window.AlertIDs = make([]string, 0, len(rows))
	versions := make([]string, 0, len(rows))
	window.Cases = make(map[string]string)
	for _, r := range rows {
		versions = append(versions, r.EventID+":"+strconv.FormatInt(r.CaseRevision, 10))
		if r.CaseRevision > 1 {
			window.Cases[r.EventID] = r.CaseStatus
		}
		window.AlertIDs = append(window.AlertIDs, r.EventID)
		if r.Kind == "" {
			continue
		}
		window.Alerts = append(window.Alerts, app.AlertView{ID: r.EventID, Kind: r.Kind, TripID: r.Trip, SessionID: r.Session, UnitID: r.Unit,
			GeofenceID: r.Fence, EventKind: r.EventKind, AnchorAt: r.AnchorAt.Time.UTC(), ObservedAt: r.ObservedAt.Time.UTC(),
			DurationSeconds: r.Duration, ThresholdSeconds: r.Threshold, RadiusMetres: r.Radius})
	}
	window.AlertRevision = alertFingerprint(org, unit, versions)
	if window.AlertRevision == request.Revision && slices.Equal(known, window.AlertIDs) {
		window.AlertsUnchanged = true
		window.Cases = nil
		window.AlertIDs = []string{}
		window.Alerts = nil
	}
	return window, nil
}
