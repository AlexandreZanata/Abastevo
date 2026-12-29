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
