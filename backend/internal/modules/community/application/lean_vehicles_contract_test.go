package application

import (
	"context"
	"testing"
	"time"
)

// A position goes to the band only when the server itself accepts it. A coarse, simulated, stale, typed or unsourced
// one comes with an honest verdict and with coordinates: the photo is kept and the coordinates go nowhere.
func TestLeanVehiclesOnlyAVerifiedPlaceIsCompared(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	old := now.Add(-time.Duration(MaxFixAgeSeconds+1) * time.Second)
	place := func(verdict string, accuracy float64, at time.Time, change func(*LocationEvidence)) *LocationEvidence {
		loc := locationDTO(verdict, acc(accuracy), &at, acc(-15.6), acc(-56.1))
		if change != nil {
			change(loc)
		}
		return loc
	}
	for name, c := range map[string]struct {
		location *LocationEvidence
		verified bool
	}{
		"exact":          {place(FixVerified, 10, now, nil), true},
		"coarse":         {place(FixDegraded, MaxClaimAccuracyM+1, now, nil), false},
		"stale":          {place(FixUnknown, 10, old, nil), false},
		"simulated":      {place(FixSimulated, 10, now, func(l *LocationEvidence) { l.Simulated = true }), false},
		"typed":          {place(FixManual, 10, now, func(l *LocationEvidence) { l.Manual = true }), false},
		"no permission":  {place(FixDenied, 10, now, func(l *LocationEvidence) { l.PermissionGranted = false }), false},
		"unknown source": {place(FixUnknown, 10, now, func(l *LocationEvidence) { l.SourceInfoPresent = false }), false},
	} {
		t.Run(name, func(t *testing.T) {
			p := testPorts()
			p.Clock = func() time.Time { return now }
			var asked []PresenceCheck
			p.Presence = func(_ context.Context, check PresenceCheck) string {
				asked = append(asked, check)
				return "UNKNOWN"
			}
			ctx, store := context.Background(), &previewCaptureStore{}
			in := PhotoCaptureIntent{ClientCaptureID: "capture", StationID: testDTO().StationID, Location: c.location}
			if _, _, err := AuthorizePhotoCapture(ctx, p, store, testCaller(), "capture", nil, in); err != nil {
				t.Fatal(err)
			}
			if len(asked) != 1 || asked[0].Verified != c.verified {
				t.Fatalf("asked %+v", asked)
			}
			if sent := asked[0].Latitude != 0 || asked[0].Longitude != 0 || asked[0].AccuracyM != 0; sent != c.verified {
				t.Fatalf("the coordinates were sent: %v", sent)
			}
		})
	}
}
