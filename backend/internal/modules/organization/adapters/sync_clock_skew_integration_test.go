//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/jackc/pgx/v5"
)

func skewBatch(t *testing.T, fx syncHTTPFixtureState, version int, sentAt string, ops ...protocol.Operation) []json.RawMessage {
	t.Helper()
	items := make([]json.RawMessage, len(ops))
	for i, op := range ops {
		items[i] = op.CanonicalBytes()
	}
	body := map[string]any{"schema_version": version, "family_id": fx.person.auth.Session.FamilyID,
		"access_token": fx.person.auth.Session.AccessToken, "operations": items}
	if version == 2 {
		body["device_sent_at"] = sentAt
	}
	r := deviceSignedRequest(t, fx.registrar, fx.person.signer, fx.path, body, time.Time{})
	w := httptest.NewRecorder()
	fx.router.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
		t.Fatalf("v%d skew intake status=%d body=%s", version, w.Code, w.Body.String())
	}
	var response struct {
		Version          int               `json:"schema_version"`
		Acknowledgements []json.RawMessage `json:"acknowledgements"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Version != 1 || len(response.Acknowledgements) != len(ops) {
		t.Fatalf("v%d skew intake envelope: %+v %v", version, response, err)
	}
	return response.Acknowledgements
}

// BR-TIME-006 / VAL-23: v2 carries the untrusted device instant, flags skew
// strictly above the organization limit, keeps the stored receipt immutable on
// replay and never changes the declared operation instant. v1 stays unmarked.
func TestVAL23ClockSkewFlaggedWithoutChangingDeclaredTimeOrReplay(t *testing.T) {
	fx := syncHTTPFixture(t)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT ON org_settings_heads,org_settings_versions TO "+role); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	firstOp := syncOperation(t, fx.syncFixtureState, onboardingID(t), "Synthetic skewed device", nil, nil, nil)
	firstAcks := skewBatch(t, fx, 2, now.Add(12*time.Minute).Format(time.RFC3339), firstOp)
	first, err := protocol.ParseAcknowledgement(firstAcks[0], firstOp)
	if err != nil || first.Result() != protocol.Accepted || len(first.Warnings()) != 1 || first.Warnings()[0] != "CLOCK_SKEW" {
		t.Fatalf("skewed v2 first receipt: %v %+v", err, first.Snapshot())
	}
	// Replay with a clean clock sample returns the exact stored receipt bytes
	// and keeps the warning recorded at first receipt.
	replayAcks := skewBatch(t, fx, 2, now.Format(time.RFC3339), firstOp)
	if !bytes.Equal(firstAcks[0], replayAcks[0]) {
		t.Fatal("replay rewrote the stored receipt with a new clock sample")
	}
	replayed, err := protocol.ParseAcknowledgement(replayAcks[0], firstOp)
	if err != nil || len(replayed.Warnings()) != 1 || replayed.Warnings()[0] != "CLOCK_SKEW" {
		t.Fatal("replay lost stored clock warning", err, replayed.Warnings())
	}
	// A v1 envelope has no sample and stays without warnings.
	v1Op := syncOperation(t, fx.syncFixtureState, onboardingID(t), "Synthetic v1 device", nil, nil, nil)
	v1Acks := skewBatch(t, fx, 1, "", v1Op)
	v1, err := protocol.ParseAcknowledgement(v1Acks[0], v1Op)
	if err != nil || v1.Result() != protocol.Accepted || len(v1.Warnings()) != 0 {
		t.Fatal("v1 receipt gained a clock warning", err, v1.Warnings())
	}
	// Four minutes is inside the default five-minute limit.
	smallOp := syncOperation(t, fx.syncFixtureState, onboardingID(t), "Synthetic small skew", nil, nil, nil)
	smallAcks := skewBatch(t, fx, 2, now.Add(4*time.Minute).Format(time.RFC3339), smallOp)
	small, err := protocol.ParseAcknowledgement(smallAcks[0], smallOp)
	if err != nil || small.Result() != protocol.Accepted || len(small.Warnings()) != 0 {
		t.Fatal("small skew flagged", err, small.Warnings())
	}
	// The organization setting replaces the default limit.
	plantRow(t, fx.f, `UPDATE org_settings_versions SET settings_values=jsonb_set(settings_values,'{policies,clock_skew_limit_seconds}','"900"') WHERE org_id=$1`, fx.scope.OrgID().String())
	wideOp := syncOperation(t, fx.syncFixtureState, onboardingID(t), "Synthetic configured skew limit", nil, nil, nil)
	wideAcks := skewBatch(t, fx, 2, now.Add(10*time.Minute).Format(time.RFC3339), wideOp)
	wide, err := protocol.ParseAcknowledgement(wideAcks[0], wideOp)
	if err != nil || wide.Result() != protocol.Accepted || len(wide.Warnings()) != 0 {
		t.Fatal("organization skew limit ignored", err, wide.Warnings())
	}
}
