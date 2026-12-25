package application

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

// B-BR-COIN-03: an accepted location becomes only a band on the receipt, and
// neither the answer nor its stored replay shows that there is one.
func TestPhotoReceiptKeepsOnlyTheBand(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	soon := now.Add(time.Millisecond)
	verified := func() *LocationEvidence { return locationDTO(FixVerified, acc(10), &now, acc(-15.6), acc(-56.1)) }
	refused := &LocationEvidence{ClaimedVerdict: FixDenied}
	future := locationDTO(FixVerified, acc(10), &soon, acc(-15.6), acc(-56.1))
	for name, c := range map[string]struct {
		location *LocationEvidence
		answer   string
		preview  bool
		calls    int
		verified bool
		want     string
	}{
		"near":                      {verified(), "NEAR", false, 1, true, "NEAR"},
		"no band for this driver":   {verified(), "", false, 1, true, ""},
		"an unknown answer is none": {verified(), "VERY_NEAR", false, 1, true, ""},
		"no location asks nothing":  {nil, "NEAR", false, 0, false, ""},
		"refused permission":        {refused, "UNKNOWN", false, 1, false, "UNKNOWN"},
		"a fix from the future":     {future, "UNKNOWN", false, 1, false, "UNKNOWN"},
		"the development preview":   {nil, "NEAR", true, 0, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := testPorts()
			p.Clock = func() time.Time { return now }
			p.DevelopmentPhotoPreviewUntil = now.Add(time.Hour)
			p.CheckDevelopmentStation = func(context.Context, string) error { return nil }
			var body string
			p.Idempotent = func(ctx context.Context, _ IdempotencyKey, _ []byte, run func(context.Context) (Outcome, error)) (Outcome, error) {
				out, err := run(ctx)
				body = string(out.Body)
				return out, err
			}
			var asked []PresenceCheck
			p.Presence = func(ctx context.Context, check PresenceCheck) string {
				if _, bounded := ctx.Deadline(); !bounded {
					t.Error("the band has no time limit")
				}
				asked = append(asked, check)
				return c.answer
			}
			store := &previewCaptureStore{}
			in := PhotoCaptureIntent{ClientCaptureID: "capture", StationID: testDTO().StationID, Location: c.location, DevelopmentPreview: c.preview}
			got, _, err := AuthorizePhotoCapture(context.Background(), p, store, testCaller(), "capture", nil, in)
			if err != nil {
				t.Fatal(err)
			}
			if store.receipt.PresenceBand != c.want || len(asked) != c.calls {
				t.Fatalf("band %q after %d calls", store.receipt.PresenceBand, len(asked))
			}
			if got.PresenceBand != "" || strings.Contains(strings.ToLower(body), "presence") || strings.Contains(body, "NEAR") || strings.Contains(body, "UNKNOWN") {
				t.Fatalf("the answer shows the band: %s", body)
			}
			if c.calls == 1 {
				check := asked[0]
				if check.Verified != c.verified || check.ContributorID != testCaller().ContributorID || check.StationID != in.StationID {
					t.Fatalf("asked %+v", check)
				}
				if !c.verified && (check.Latitude != 0 || check.Longitude != 0 || check.AccuracyM != 0) {
					t.Fatal("an unverified position left the location rules")
				}
			}
		})
	}
}

// The rules that refuse a receipt stay as they were: a forged claim refuses
// before anyone asks for a band, and coordinates that are not numbers never
// reach the port as a verified place.
func TestPresenceNeverChangesAdmission(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	p := testPorts()
	p.Clock = func() time.Time { return now }
	p.Idempotent = func(ctx context.Context, _ IdempotencyKey, _ []byte, run func(context.Context) (Outcome, error)) (Outcome, error) {
		return run(ctx)
	}
	var asked []PresenceCheck
	p.Presence = func(_ context.Context, check PresenceCheck) string {
		asked = append(asked, check)
		return "UNKNOWN"
	}
	in := PhotoCaptureIntent{ClientCaptureID: "capture", StationID: testDTO().StationID}
	in.Location = locationDTO(FixVerified, acc(900), &now, acc(-15.6), acc(-56.1))
	if _, _, err := AuthorizePhotoCapture(context.Background(), p, noCaptureStore{}, testCaller(), "capture", nil, in); !errors.Is(err, ErrLocationForged) || len(asked) != 0 {
		t.Fatalf("forged claim: %v, asked %d", err, len(asked))
	}
	for _, latitude := range []*float64{nil, acc(math.NaN()), acc(91)} {
		in.Location = locationDTO(FixVerified, acc(10), &now, latitude, acc(-56.1))
		if _, _, err := AuthorizePhotoCapture(context.Background(), p, &previewCaptureStore{}, testCaller(), "capture", nil, in); err != nil {
			t.Fatal(err)
		}
		if last := asked[len(asked)-1]; last.Verified {
			t.Fatalf("no usable place, asked %+v", last)
		}
	}
}
