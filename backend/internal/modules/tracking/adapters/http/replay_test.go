package http

import (
	"encoding/json"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
)

// EMP-GPS-009: the panel refuses a replay above 4 MiB. The largest points leave
// at least 1 MiB for the gaps, the logbook and the simplified geometry.
func TestReplayPointsAtTheLimitFitThePanel(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 59, 59, 123456000, time.UTC)
	speed, bearing := int32(app.MaxSpeed), int16(359)
	view := app.ReplayView{OmittedCount: 7}
	for range app.MaxReplayPoints {
		view.Points = append(view.Points, app.ReplayPoint{Sequence: app.MaxSequence, At: at, ReceivedAt: at, Lat: -900000000, Lon: -1800000000, Accuracy: app.MaxAccuracy, Speed: &speed, Bearing: &bearing})
	}
	answer := projectReplay(view)
	raw, err := json.Marshal(answer)
	if err != nil || len(raw) > 3<<20 {
		t.Fatal("bytes of the largest points", len(raw), err)
	}
	if answer["omitted_count"] != 7 {
		t.Fatal("the answer does not say how many points were left out", answer["omitted_count"])
	}
}

// The count of an update belongs to its own points. It neither changes the
// metadata fingerprint nor disappears with unchanged metadata.
func TestReplayUpdateKeepsTheOmittedCountOutsideTheMetadata(t *testing.T) {
	first := projectReplayUpdate(app.ReplayView{TripID: "trip", OmittedCount: 7, ReplayRevision: 3}, "")
	digest, _ := first["metadata_revision"].(string)
	if first["omitted_count"] != 7 || first["metadata_unchanged"] != false || len(digest) != 64 {
		t.Fatalf("full answer %v", first)
	}
	update := projectReplayUpdate(app.ReplayView{TripID: "trip", OmittedCount: 2, BaseRevision: 3, ReplayRevision: 4}, digest)
	if update["omitted_count"] != 2 || update["metadata_unchanged"] != true || update["metadata_revision"] != digest {
		t.Fatalf("update %v", update)
	}
}
