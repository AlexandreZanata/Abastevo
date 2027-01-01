//go:build integration

package adapters_test

import (
	"errors"
	"testing"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
)

// Reproduce a non-demonstration registration in the disposable database.
// The declaration is immutable for application users.
func moveAgreementFixtureToPilot(t *testing.T, x agreementFixture) {
	t.Helper()
	ctx := t.Context()
	tx, err := x.f.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role='replica'"); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, "UPDATE org_onboarding_commands SET terms_kind='PILOT',terms_version=$1,terms_digest=$2 WHERE kind='CREATED' AND terms_kind='SYNTHETIC' AND org_id=$3", d.PilotTermsVersion, d.PilotTermsDigest, x.org)
	if err != nil || tag.RowsAffected() != 1 || tx.Commit(ctx) != nil {
		t.Fatal("pilot fixture", err)
	}
}

// The proposed decision rule is evaluated separately from F7. Existing
// routes exercise demonstration setup and settlement history only. This
// fixture does not claim the serving router enforces the new condition.
func TestIsolatedAgreementNeedsVerifiedEntityOutsideSyntheticTerms(t *testing.T) {
	x := agreementHTTP(t)
	declared, _, err := x.legalFixtureState.write(t, legalCommand(t, onboardingID(t), false, 0))
	if err != nil || declared.State != "DECLARED" {
		t.Fatal("declaration", err)
	}
	v, err := x.legalFixtureState.store.ReadLegal(t.Context(), x.scope, x.actor, x.member, declared.EntityID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	qualification := func() d.AgreementQualification {
		t.Helper()
		var result d.AgreementQualification
		err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			root, err := q.New(tx).ShareLegalOrganization(t.Context(), q.ShareLegalOrganizationParams{OrgID: x.org, TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest})
			if err != nil {
				return err
			}
			terms := d.TermsAcceptance{Accepted: root.AcceptedSetup}
			if root.Pilot {
				terms.Version, terms.Digest = d.PilotTermsVersion, d.PilotTermsDigest
			} else {
				terms.Version, terms.Digest = d.SyntheticTermsVersion, d.SyntheticTermsDigest
			}
			result = d.QualifyAgreement(x.scope, v.Entity, d.Verification{}, terms, time.Now().UTC())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if q := qualification(); !q.Synthetic || q.Verified || q.Require("PROPOSE") != nil {
		t.Fatal("demonstration cannot verify a company")
	}
	root := "/v1/orgs/" + x.org
	from := time.Now().UTC().Truncate(time.Second)
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "station_id": x.stationID, "org_label": "Synthetic name",
		"valid_from": from.Format(time.RFC3339Nano), "valid_until": from.Add(30 * 24 * time.Hour).Format(time.RFC3339Nano),
		"terms": []map[string]any{{"fuel_product": "DIESEL_S10", "unit": "L", "price_milli_brl": 5999}}}
	proposal := func(want int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, x.deviceFixtureState, x.router, x.owner, root+"/station-agreements/propose", body, want, code, "", nil)
	}
	other := x
	other.stationID = agreementStation(t, x.f.Admin, x.station.account, "agreement.manage,redemption.confirm")
	body["station_id"] = other.stationID
	pending := proposal(200, "")["agreement"].(map[string]any)["id"].(string)
	active := x.proposed(t)
	if x.decide(t, active, "accept") != 200 {
		t.Fatal("synthetic fixture blocked")
	}
	_, spent := x.issued(t, active)
	op := onboardingID(t)
	if code, _ := x.confirm(t, op, spent); code != 200 {
		t.Fatal("fixture redemption", code)
	}
	voucher, _ := x.issued(t, active)
	stationView := func() {
		t.Helper()
		code, v := f7StationCall(t, x.router, x.station, "/v1/stations/"+x.stationID+"/agreements/list", nil)
		if code != 200 {
			t.Fatal("historical read", code)
		}
		rows := v["agreements"].([]any)
		if len(rows) != 1 {
			t.Fatal("station agreement count", len(rows))
		}
		for _, raw := range rows {
			row := raw.(map[string]any)
			name, _ := row["org_label"].(string)
			external := qualification().ExternalLabel(name)
			if external.Name != name || external.Verified {
				t.Error("missing or invented organization verification")
			}
			for _, key := range []string{"org_id", "legal_entity_id", "evidence", "reviewer", "identifier", "cnpj", "cpf"} {
				if _, found := row[key]; found {
					t.Fatal("station received private detail", key)
				}
			}
		}
	}
	stationView()
	moveAgreementFixtureToPilot(t, x)
	if proposal(200, "")["replayed"] != true {
		t.Fatal("receipt lost after eligibility change")
	}
	gate := qualification()
	if gate.Synthetic || gate.Verified {
		t.Fatal("pilot terms are neither synthetic nor verified")
	}
	for _, action := range []string{"PROPOSE", "ACCEPT", "ISSUE", "REDEEM"} {
		if err := gate.Require(action); !errors.Is(err, d.ErrLegalEntityNotVerified) {
			t.Fatal("missing refusal", action, err)
		}
	}
	for _, action := range []string{"READ", "DECLINE", "CANCEL", "END", "SUSPEND", "RECEIPT"} {
		if err := gate.Require(action); err != nil {
			t.Fatal("existing right unexpectedly gated", action, err)
		}
	}
	if other.decide(t, pending, "decline") != 200 {
		t.Fatal("decline unavailable")
	}
	if code, _ := x.confirm(t, op, spent); code != 200 {
		t.Fatal("settled receipt lost", code)
	}
	detail := matrixCall(t, x.deviceFixtureState, x.router, x.owner, root+"/station-agreements/"+active+"/read", map[string]any{}, 200, "", "", nil)
	if gate.Usable(detail["agreement"].(map[string]any)["usable"] == true) {
		t.Fatal("unverified agreement still advertised as usable")
	}
	stationView()
	var attempts, settlements int
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT failed_attempts,(SELECT count(*) FROM org_fuel_redemptions) FROM org_fuel_authorizations WHERE id=$1", voucher).Scan(&attempts, &settlements); err != nil || attempts != 0 || settlements != 1 {
		t.Fatal("failed eligibility wrote a redemption or spent an attempt", err)
	}
	x.command(t, "/fueling-authorizations/"+voucher+"/cancel", map[string]any{"reason": "Synthetic change"})
	x.command(t, "/station-agreements/"+active+"/end", map[string]any{"revision": 2, "reason": "Synthetic change"})
}
