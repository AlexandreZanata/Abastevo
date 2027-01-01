//go:build integration

package adapters_test

import (
	"errors"
	"testing"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// The only decision ledger for this test lives in the disposable database.
func TestAgreementParticipationRequiresACommittedCurrentDecision(t *testing.T) {
	x := agreementHTTP(t)
	key, _, err := x.legalFixtureState.write(t, legalCommand(t, onboardingID(t), false, 0))
	if err != nil {
		t.Fatal(err)
	}
	scope := x.scope
	entity, err := x.legalFixtureState.store.ReadLegal(t.Context(), scope, x.actor, x.member, key.EntityID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	manager := d.VerificationActor{Account: x.actor.AccountID, Organization: scope.OrgID(), Manage: true, Fresh: true}
	proof := d.VerificationEvidence{Organization: scope.OrgID(), Entity: key.EntityID, EntityRevision: 1, Kind: "REGISTRATION", Reference: onboardingID(t), Matches: true}
	now := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	request, err := (d.Verification{}).Apply(scope, entity.Entity, manager, proof, d.VerificationCommand{Action: "REQUEST"}, now)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// A single mutable head and append-only decisions live only in this
	// disposable database, with no grants to the serving role.
	if _, err = x.f.Admin.Exec(ctx, "CREATE SCHEMA verification_lab; CREATE TABLE verification_lab.head (id uuid PRIMARY KEY, revision bigint NOT NULL); CREATE TABLE verification_lab.decisions(id uuid, revision bigint, staff uuid, PRIMARY KEY(id,revision))"); err != nil {
		t.Fatal(err)
	}
	if _, err = x.f.Admin.Exec(ctx, "INSERT INTO verification_lab.head VALUES ($1,$2)", key.EntityID, request.Revision); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		review d.Verification
		err    error
	}
	fail := errors.New("synthetic audit unavailable")
	verify := func(account string, abort bool) outcome {
		var result d.Verification
		err := pgx.BeginFunc(ctx, x.f.Admin, func(tx pgx.Tx) error {
			var revision int64
			if err := tx.QueryRow(ctx, "SELECT revision FROM verification_lab.head WHERE id=$1 FOR UPDATE", key.EntityID).Scan(&revision); err != nil {
				return err
			}
			if revision != request.Revision {
				return d.ErrConflict
			}
			current, err := request.Apply(scope, entity.Entity, d.VerificationActor{Account: account, Reviewer: true, Fresh: true}, proof, d.VerificationCommand{Action: "VERIFY", Revision: request.Revision, Source: "INDEPENDENT_REGISTRY", Checked: "Company registration"}, now)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "UPDATE verification_lab.head SET revision=$2 WHERE id=$1", key.EntityID, current.Revision); err != nil {
				return err
			}
			if abort {
				return fail
			}
			if _, err = tx.Exec(ctx, "INSERT INTO verification_lab.decisions VALUES ($1,$2,$3)", key.EntityID, current.Revision, current.Reviewer); err != nil {
				return err
			}
			result = current
			return nil
		})
		if err != nil {
			return outcome{err: err}
		}
		return outcome{review: result}
	}
	if attempt := verify(onboardingID(t), true); !errors.Is(attempt.err, fail) || attempt.review.Revision != 0 {
		t.Fatal("failed audit created a decision")
	}
	ready := make(chan struct{})
	outcomes := make(chan outcome, 2)
	for range 2 {
		reviewer := onboardingID(t)
		go func() { <-ready; outcomes <- verify(reviewer, false) }()
	}
	close(ready)
	first, second := <-outcomes, <-outcomes
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, d.ErrConflict) {
		t.Fatal("competing review", first.err, second.err)
	}
	var reviewer string
	if err := x.f.Admin.QueryRow(ctx, "SELECT staff::text FROM verification_lab.decisions WHERE id=$1 AND revision=2", key.EntityID).Scan(&reviewer); err != nil || reviewer != first.review.Reviewer {
		t.Fatal("wrong reviewer audited", err)
	}
	check := func(v d.Verification, synthetic, verified bool) {
		t.Helper()
		err := database.WithOrgTx(ctx, x.f.Runtime, scope, func(tx pgx.Tx) error {
			// The declaration is still a declaration. Its data is read via the
			// ordinary RLS-scoped query in the same transaction as the check.
			row, err := q.New(tx).GetLegalEntity(ctx, q.GetLegalEntityParams{OrgID: x.org, ID: key.EntityID})
			if err != nil || row.State != "DECLARED" {
				return errors.New("declaration mutated")
			}
			root, err := q.New(tx).ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams{OrgID: x.org, TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest})
			if err != nil {
				return err
			}
			terms := d.TermsAcceptance{Accepted: root.AcceptedSetup, Version: d.SyntheticTermsVersion, Digest: d.SyntheticTermsDigest}
			if root.Pilot {
				terms.Version, terms.Digest = d.PilotTermsVersion, d.PilotTermsDigest
			}
			got := d.QualifyAgreement(scope, entity.Entity, v, terms, time.Now().UTC())
			if got.Synthetic != synthetic || got.Verified != verified || got.Usable(true) != (synthetic || verified) || got.ExternalLabel("Synthetic").Verified != verified {
				return errors.New("incorrect trust projection")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(first.review, true, false)
	moveAgreementFixtureToPilot(t, x)
	check(request, false, false)
	check(first.review, false, true)
	other := first.review
	other.Organization = scopeFor(t, onboardingID(t)).OrgID()
	check(other, false, false)
	expired := first.review
	expired.Until = now.Add(time.Second)
	check(expired, false, false)
	revoked, err := first.review.Apply(scope, entity.Entity, manager, proof, d.VerificationCommand{Action: "REVOKE", Revision: first.review.Revision, Reason: "Withdrawn"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	check(revoked, false, false)
}
