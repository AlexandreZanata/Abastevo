//go:build integration

package adapters

import (
	"context"
	"errors"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	"github.com/jackc/pgx/v5"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func TestPhotoCapturePostGISOwnershipReplayAndConcurrency(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	seedPreciseStation(t, ctx, pool, e2eStationA, e2eLonA, e2eLatA)
	now := time.Now().UTC().Truncate(time.Second)
	p := e2eSubmitPorts(s, pool, now)
	caller := e2eCaller("capture-owner")
	caller.KeyID = "key-one"
	in := app.PhotoCaptureIntent{ClientCaptureID: "capture-one", StationID: e2eStationA, Location: e2eLocationDTO("", e2eStationA, now, e2eLatA, e2eLonA).Location}
	receipt, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("synthetic capture"), in)
	if err != nil {
		t.Fatal(err)
	}
	p.Clock = func() time.Time { return now.Add(time.Minute) }
	retry, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("synthetic capture"), in)
	if err != nil || retry.ID != receipt.ID || !retry.ExpiresAt.Equal(receipt.ExpiresAt) {
		t.Fatalf("retry changed receipt: %v", err)
	}
	if _, err = s.PhotoCapture(ctx, receipt.ID, "another-owner"); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatalf("owner disclosure: %v", err)
	}
	if err = s.BindPhotoCapture(ctx, receipt.ID, caller.Token, "other-key", e2eStationB, now.Add(time.Second), now); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("wrong key accepted")
	}
	if err = s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, e2eStationB, now.Add(2*time.Minute), now); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("camera deadline accepted")
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for _, session := range []string{e2eStationA, e2eStationB} {
		wg.Add(1)
		go func(session string) {
			defer wg.Done()
			if err := s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, session, now.Add(time.Second), now); err == nil {
				winners.Add(1)
			} else if !errors.Is(err, app.ErrPhotoCaptureIneligible) {
				t.Error(err)
			}
		}(session)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("concurrent winners=%d", winners.Load())
	}
	bound, err := s.PhotoCapture(ctx, receipt.ID, caller.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, bound.EvidenceSessionID, now.Add(time.Second), now); err != nil {
		t.Fatalf("same binding retry: %v", err)
	}
	if err = s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, bound.EvidenceSessionID, now.Add(time.Second), receipt.ExpiresAt); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("expired receipt accepted")
	}
	p.Clock = func() time.Time { return receipt.CameraExpiresAt }
	if _, _, err = app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("synthetic capture"), in); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("retry renewed expired permission")
	}
	in.ClientCaptureID = "outside"
	in.Location = e2eLocationDTO("", e2eStationA, now, e2eLatB, e2eLonB).Location
	p.Clock = func() time.Time { return now }
	if got, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("synthetic outside"), in); err != nil || got.PolicyVersion != app.CommunityPhotoCapturePolicy {
		t.Fatal("community policy incorrectly blocked distant capture", err)
	}
	// The append-only migration is replay safe through the migration ledger.
	if _, err = migratetest.Apply(ctx, pool.Config().ConnConfig.ConnString(), migrations.Files); err != nil {
		t.Fatalf("migration recovery: %v", err)
	}
}

func TestPhotoCaptureSessionCannotBindTwoReceipts(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	seedPreciseStation(t, ctx, pool, e2eStationA, e2eLonA, e2eLatA)
	now := time.Now().UTC().Truncate(time.Second)
	ids := []string{e2eStationA, e2eStationB}
	for i, id := range ids {
		if _, err := s.InsertPhotoCapture(ctx, app.PhotoCapture{ID: id, ContributorRef: "owner", KeyID: "key", ClientCaptureID: []string{"one", "two"}[i], StationID: e2eStationA, IssuedAt: now, CameraExpiresAt: now.Add(2 * time.Minute), ExpiresAt: now.Add(24 * time.Hour), PolicyVersion: app.PhotoCapturePolicy}); err != nil {
			t.Fatal(err)
		}
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			err := s.BindPhotoCapture(ctx, id, "owner", "key", "bbbbbbbb-1111-4111-8111-000000000001", now.Add(time.Second), now.Add(time.Second))
			if err == nil {
				winners.Add(1)
			} else if !errors.Is(err, app.ErrPhotoCaptureIneligible) {
				t.Error(err)
			}
		}(id)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("one session bound %d receipts", winners.Load())
	}
}

func TestPhotoSubsetStoresDistinctProductsAndRejectsDuplicateFacts(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	station := "d6c74c23-63db-4c24-a2e5-408cb23bad26"
	// freshStore seeds the canonical test station used by existing store fixtures.
	capture := "c0000000-0000-4000-8000-000000000051"
	evidence := "e0000000-0000-4000-8000-000000000051"
	captured := time.Now().UTC().Truncate(time.Millisecond)
	obs := testObs(station, "stable-row-one")
	obs.PhotoCaptureID = capture
	obs.EvidenceID = evidence
	obs.ClaimedCapturedAt = captured
	var jobs atomic.Int32
	enqueue := func(context.Context, pgx.Tx, string, []byte, string) error { jobs.Add(1); return nil }
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.Submit(ctx, obs, enqueue); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if jobs.Load() != 1 {
		t.Fatalf("duplicate jobs=%d", jobs.Load())
	}
	changed := obs
	changed.ClientSubmissionID = "new-random-id"
	changed.ID = "d0000000-0000-4000-8000-000000000052"
	if _, _, err := s.Submit(ctx, changed, enqueue); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("new id duplicated capture product: %v", err)
	}
	changed = obs
	changed.ClaimedCapturedAt = captured.Add(time.Second)
	if _, _, err := s.Submit(ctx, changed, enqueue); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("changed capture time replay: %v", err)
	}
	second := obs
	second.ID = "d0000000-0000-4000-8000-000000000053"
	second.ClientSubmissionID = "stable-row-two"
	second.Product = "ETHANOL"
	second.AmountMilli = 3990
	if _, _, err := s.Submit(ctx, second, enqueue); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Observation(ctx, second.ID)
	if err != nil || loaded.PhotoCaptureID != capture || !loaded.ClaimedCapturedAt.Equal(captured) {
		t.Fatalf("loaded=%+v %v", loaded, err)
	}
	// The new premium grade shares this evidence, never the common/additive key.
	premium := obs
	premium.ID = "d0000000-0000-4000-8000-000000000054"
	premium.ClientSubmissionID = "stable-premium-row"
	premium.Product, premium.AmountMilli, premium.RawText = "GASOLINE_PREMIUM_GRADE", 9190, "9,190"
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.Submit(ctx, premium, enqueue); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	loadedPremium, err := s.Observation(ctx, premium.ID)
	if err != nil || loadedPremium.Product != premium.Product || loadedPremium.AmountMilli != 9190 || loadedPremium.RawText != "9,190" {
		t.Fatalf("premium receipt: %+v %v", loadedPremium, err)
	}
	premium.AmountMilli = 9390
	if _, _, err := s.Submit(ctx, premium, enqueue); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("premium divergent retry: %v", err)
	}
	if jobs.Load() != 3 {
		t.Fatalf("expected one job per distinct product, got %d", jobs.Load())
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM community_observations WHERE photo_capture_id=$1", capture).Scan(&count); err != nil || count != 3 {
		t.Fatalf("subset count=%d err=%v", count, err)
	}
}

func TestPhotoCaptureMetadataExpiryIsBoundedAndErasureRemovesOwnedReceipts(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	seedPreciseStation(t, ctx, pool, e2eStationA, e2eLonA, e2eLatA)
	now := time.Now().UTC().Truncate(time.Second)
	for i, id := range []string{e2eStationA, e2eStationB} {
		if _, err := s.InsertPhotoCapture(ctx, app.PhotoCapture{ID: id, ContributorRef: "owner", KeyID: "key", ClientCaptureID: []string{"one", "two"}[i], StationID: e2eStationA, IssuedAt: now, CameraExpiresAt: now.Add(2 * time.Minute), ExpiresAt: now.Add(24 * time.Hour), PolicyVersion: app.PhotoCapturePolicy}); err != nil {
			t.Fatal(err)
		}
	}
	if count, err := s.PurgeExpiredPhotoCaptures(ctx, now.Add(24*time.Hour), 1); err != nil || count != 1 {
		t.Fatalf("bounded expiry=%d %v", count, err)
	}
	if _, _, _, err := s.EraseContributor(ctx, "owner", "anonymous", nil); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM community_photo_captures WHERE contributor_ref='owner'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("owned metadata=%d %v", count, err)
	}
}

func TestCommunityFirstCaptureAddressOnlyAndPolicyPersistence(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations(id,display_name,address) VALUES($1,'Synthetic address-only station','{"street":"Synthetic Street"}')`, e2eStationA); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	p := e2eSubmitPorts(s, pool, now)
	p.Locate = func(context.Context, string, float64, float64) (float64, app.StationSite, error) {
		t.Fatal("coordinate lookup for address-only station")
		return 0, app.SiteUnknown, nil
	}
	caller := e2eCaller("address-owner")
	caller.KeyID = "address-key"
	in := app.PhotoCaptureIntent{ClientCaptureID: "address-capture", StationID: e2eStationA}
	receipt, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("address-only"), in)
	if err != nil || receipt.PolicyVersion != app.CommunityPhotoCapturePolicy {
		t.Fatalf("address-only %+v %v", receipt, err)
	}
	use := app.PhotoCaptureUse{CaptureID: receipt.ID, StationID: receipt.StationID, CapturedAt: now.Add(time.Second)}
	if _, err := app.ValidatePhotoCaptureUse(ctx, s, caller, use, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	legacy := receipt
	legacy.ContributorRef = caller.Token
	legacy.KeyID = caller.KeyID
	legacy.ID = e2eStationB
	legacy.ClientCaptureID = "legacy"
	legacy.PolicyVersion = app.PhotoCapturePolicy
	if _, err := s.InsertPhotoCapture(ctx, legacy); err != nil {
		t.Fatal("legacy migration compatibility", err)
	}
	use.CaptureID = legacy.ID
	if _, err := app.ValidatePhotoCaptureUse(ctx, s, caller, use, now.Add(time.Second)); err != nil {
		t.Fatal("legacy receipt invalidated", err)
	}
	unknown := legacy
	unknown.ID = "aaaaaaaa-1111-4111-8111-000000000003"
	unknown.ClientCaptureID = "unknown"
	unknown.PolicyVersion = "unknown-policy"
	if _, err := s.InsertPhotoCapture(ctx, unknown); err == nil {
		t.Fatal("schema accepted unknown policy")
	}
	if _, err := pool.Exec(ctx, `UPDATE directory_stations SET status='closed' WHERE id=$1`, e2eStationA); err != nil {
		t.Fatal(err)
	}
	in.ClientCaptureID = "closed"
	if _, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, in.ClientCaptureID, []byte("closed"), in); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("closed station admitted", err)
	}
}

func TestSystemCameraPostGISFiveMinuteReplayAndBinding(t *testing.T) {
	s, pool, station := freshStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	ports := e2eSubmitPorts(s, pool, now)
	caller := e2eCaller("camera-owner")
	caller.KeyID = "camera-key"
	in := app.PhotoCaptureIntent{ClientCaptureID: "system-camera", StationID: station, SystemCamera: true}
	authorize := func() (app.PhotoCapture, error) {
		res, _, err := app.AuthorizePhotoCapture(ctx, ports, s, caller, in.ClientCaptureID, []byte("synthetic system camera"), in)
		return res, err
	}
	receipt, err := authorize()
	if err != nil {
		t.Fatal(err)
	}
	captured := now.Add(5 * time.Minute)
	ports.Clock = func() time.Time { return captured }
	again, err := authorize()
	if err != nil || again.ID != receipt.ID || !again.CameraExpiresAt.Equal(now.Add(10*time.Minute)) || !again.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("replayed receipt changed: %+v, %v", again, err)
	}
	use := app.PhotoCaptureUse{CaptureID: receipt.ID, StationID: station, CapturedAt: captured}
	if _, err := app.ValidatePhotoCaptureUse(ctx, s, caller, use, captured); err != nil {
		t.Fatal(err)
	}
	otherOwner := caller
	otherOwner.Token = "unrelated"
	if _, err := app.ValidatePhotoCaptureUse(ctx, s, otherOwner, use, captured); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("changed owner", err)
	}
	if err := s.BindPhotoCapture(ctx, receipt.ID, caller.Token, "different", e2eStationA, captured, captured); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("changed key", err)
	}
	if err := s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, e2eStationA, receipt.CameraExpiresAt, receipt.CameraExpiresAt); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("camera deadline", err)
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for _, session := range []string{e2eStationA, e2eStationB} {
		wg.Go(func() {
			err := s.BindPhotoCapture(ctx, receipt.ID, caller.Token, caller.KeyID, session, captured, captured)
			if err == nil {
				winners.Add(1)
			} else if !errors.Is(err, app.ErrPhotoCaptureIneligible) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("concurrent bindings won: %d", winners.Load())
	}
	if _, err := app.ValidatePhotoCaptureUse(ctx, s, caller, use, receipt.ExpiresAt); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("submission deadline", err)
	}
	ports.Clock = func() time.Time { return receipt.CameraExpiresAt }
	if _, err := authorize(); !errors.Is(err, app.ErrPhotoCaptureIneligible) {
		t.Fatal("expired retry granted a fresh window", err)
	}
}

// B-BR-COIN-03: the row keeps the band of the first request. A retry with
// another answer changes neither the row nor the replayed bytes.
func TestPhotoCaptureKeepsItsFirstPresenceBand(t *testing.T) {
	s, pool, _ := freshStore(t)
	ctx := context.Background()
	seedPreciseStation(t, ctx, pool, e2eStationA, e2eLonA, e2eLatA)
	now := time.Now().UTC().Truncate(time.Second)
	p := e2eSubmitPorts(s, pool, now)
	caller := e2eCaller("presence-owner")
	caller.KeyID = "key-one"
	stored := func(id string) (band *string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT presence_band FROM community_photo_captures WHERE id=$1`, id).Scan(&band); err != nil {
			t.Fatal(err)
		}
		return band
	}
	send := func(key, answer string) app.PhotoCapture {
		t.Helper()
		p.Presence = func(context.Context, app.PresenceCheck) string { return answer }
		in := app.PhotoCaptureIntent{ClientCaptureID: key, StationID: e2eStationA, Location: e2eLocationDTO("", e2eStationA, now, e2eLatA, e2eLonA).Location}
		receipt, _, err := app.AuthorizePhotoCapture(ctx, p, s, caller, key, []byte(key), in)
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	first := send("near", "NEAR")
	if again := send("near", "FAR"); again != first {
		t.Fatalf("the replay changed: %+v %+v", first, again)
	}
	if band := stored(first.ID); band == nil || *band != "NEAR" {
		t.Fatalf("band: %v", band)
	}
	if band := stored(send("none", "").ID); band != nil {
		t.Fatalf("a band without a decision: %s", *band)
	}
	if band := stored(send("odd", "somewhere").ID); band != nil {
		t.Fatalf("an unknown band refused or changed the receipt: %s", *band)
	}
}
