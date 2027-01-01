//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	syncweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/adapters/http"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/jackc/pgx/v5"
)

// moveMembership changes the state of the member of the fixture as the store
// does at the database (account → root → membership).
func moveMembership(t *testing.T, fx syncFixtureState, set string) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), fx.f.Runtime, func(tx pgx.Tx) error {
		org := fx.scope.OrgID().String()
		for _, step := range []struct {
			sql  string
			args []any
		}{
			{`SELECT set_config('anpfuel.org_id',$1,true)`, []any{org}},
			{`SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, []any{fx.source.Actor.AccountID}},
			{`SELECT 1 FROM organizations WHERE org_id=$1 FOR UPDATE`, []any{org}},
			{`UPDATE org_memberships SET ` + set + `,revision=revision+1 WHERE org_id=$1 AND id=$2`, []any{org, fx.source.MembershipID}},
		} {
			if _, err := tx.Exec(context.WithoutCancel(t.Context()), step.sql, step.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

const (
	suspendSet = `state='SUSPENDED',suspension_origin='MANAGER'`
	returnSet  = `state='ACTIVE',suspension_origin=''`
	endSet     = `state='ENDED',suspension_origin='',end_reason='OFFBOARDED',ended_at=clock_timestamp()`
)

func suspendedAt(t *testing.T, fx syncFixtureState) (at *time.Time) {
	t.Helper()
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT suspended_at FROM org_memberships WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), fx.source.MembershipID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func suspendMember(t *testing.T, fx syncFixtureState) time.Time {
	t.Helper()
	moveMembership(t, fx, suspendSet)
	at := suspendedAt(t, fx)
	if at == nil {
		t.Fatal("a suspension without its instant")
	}
	return at.UTC()
}

// BR-OFFL-011: what a member declared before a suspension is held for review
// and what was declared at or after it is refused, exactly as at an end. A
// return makes the device current again, and an end that follows the
// suspension keeps the instant at which the access stopped.
func TestLateIntakeHoldsTheWorkOfASuspendedMember(t *testing.T) {
	x := lateIntakeFixture(t)
	suspended := suspendMember(t, x.syncFixtureState)
	pre := x.op(t, suspended.Add(-30*time.Minute))
	if ack, err := x.intake.Process(t.Context(), x.source, pre, protocol.DefaultLimits(), x.handler); err == nil || len(ack.CanonicalBytes()) != 0 {
		t.Fatal("the normal path admitted a suspended member", err)
	}
	x.untouched(t, pre)
	held, err := x.late(t, pre)
	x.held(t, pre, held, err, suspended, string(syncapp.LateHoldDeclared))
	x.replays(t, pre, held)
	edge := x.op(t, suspended.Add(-time.Nanosecond))
	ack, err := x.late(t, edge)
	x.held(t, edge, ack, err, suspended, string(syncapp.LateHoldDeclared))
	for _, at := range []time.Time{suspended, suspended.Add(time.Hour)} {
		op := x.op(t, at)
		ack, err := x.late(t, op)
		x.refused(t, op, ack, err, syncapp.LateMembershipEndedCode, string(syncapp.LateEnded))
		x.replays(t, op, ack)
	}
	if row, _ := x.row(t, pre); row.end != string(syncapp.LateEndMembership) || row.window != syncapp.LateDefaultWindowDays {
		t.Fatal("the decision does not name the membership and the window", row)
	}

	// A reviewer decides the held work while the member is suspended.
	decision, err := fa.NewMeterReviewDecision(fa.MeterReviewDecisionInput{OperationID: onboardingID(t), ReviewItemID: ack.Snapshot().ReviewItemID, ExpectedRevision: 1, Decision: fa.MeterReviewAccept})
	if err != nil {
		t.Fatal(err)
	}
	if resolution, replay, err := x.meters.Reviews.ResolveMeterReview(t.Context(), x.scope, fleetActor(x.legalFixtureState), x.member, decision); err != nil || replay || resolution.Snapshot().Outcome != protocol.ReviewAccepted {
		t.Fatal("the held work of a suspended member was not decided", err)
	}

	// Back at work, the device is current: no late source, the answer that the
	// phone did not get is the same one, and new work applies.
	moveMembership(t, x.syncFixtureState, returnSet)
	if at := suspendedAt(t, x.syncFixtureState); at != nil {
		t.Fatal("a return kept the suspension", at)
	}
	waiting := x.op(t, suspended.Add(time.Minute))
	_, err = x.late(t, waiting)
	lateSourceDenied(t, err, app.ErrEmployeeNotFound)
	if again, err := x.intake.Process(t.Context(), x.source, pre, protocol.DefaultLimits(), x.handler); err != nil || !bytes.Equal(again.CanonicalBytes(), held.CanonicalBytes()) {
		t.Fatal("the held answer changed after the return", err, again.Code())
	}
	if ack, err := x.intake.Process(t.Context(), x.source, x.op(t, lifecycleDBNow(t, x.legalFixtureState)), protocol.DefaultLimits(), x.handler); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("a member who is back could not work", err, ack.Code())
	}

	// Suspended again and then dismissed: the access stopped at the suspension.
	suspended = suspendMember(t, x.syncFixtureState)
	moveMembership(t, x.syncFixtureState, endSet)
	before, between := x.op(t, suspended.Add(-time.Nanosecond)), x.op(t, suspended.Add(time.Nanosecond))
	ack, err = x.late(t, before)
	x.held(t, before, ack, err, suspended, string(syncapp.LateHoldDeclared))
	ack, err = x.late(t, between)
	x.refused(t, between, ack, err, syncapp.LateMembershipEndedCode, string(syncapp.LateEnded))
}

// A phone reported lost, and the phone of somebody else, have no late source
// in a suspension either (BR-OFFL-012).
func TestLateIntakeOfASuspendedMemberStaysClosedToOthers(t *testing.T) {
	x := lateIntakeFixture(t)
	record, err := x.devices.CheckDevice(t.Context(), x.scope, x.source.Actor)
	if err != nil {
		t.Fatal(err)
	}
	suspended := suspendMember(t, x.syncFixtureState)
	foreign := x.source.Actor
	foreign.AccountID = employeeActor(x.legalFixtureState).AccountID
	if _, err := x.devices.CheckLateIntakeDevice(t.Context(), x.scope, foreign, x.source.MembershipID, x.source.EnrollmentID); err == nil {
		t.Fatal("somebody else used the phone of a suspended member")
	}
	if _, err := x.devices.RevokeDevice(t.Context(), x.scope, employeeActor(x.legalFixtureState), x.member, x.person.member, false, deviceRevokeCommand(t, x.scope, record, d.LostOrCompromised)); err != nil {
		t.Fatal(err)
	}
	op := x.op(t, suspended.Add(-time.Hour))
	_, err = x.late(t, op)
	lateSourceDenied(t, err, app.ErrDeviceRevoked)
	x.untouched(t, op)
}

// The same through the signed route of the app: the body of a suspended member
// was "not found" as a whole and the work stayed on the phone.
func TestLateIntakeSignedRouteTakesTheWorkOfASuspendedMember(t *testing.T) {
	fx := meterIntakeHTTP(t)
	fx.f.GrantLateIntake(t)
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_sync_review_items,org_meter_held_readings,org_sync_review_resolutions TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	suspended := suspendMember(t, fx.syncFixtureState)
	if _, _, code := lateHTTPBatch(t, fx, 404); code != "NOT_FOUND" {
		t.Fatal("a suspended member was admitted without work", code)
	}
	pre, after := fx.lateReading(t, suspended.Add(-30*time.Second)), fx.lateReading(t, suspended.Add(time.Second))
	acks, body, _ := lateHTTPBatch(t, fx, 200, pre, after)
	if acks[0].Result() != protocol.AcceptedForReview || acks[0].Code() != syncapp.LateHeldCode || acks[1].Result() != protocol.Rejected || acks[1].Code() != syncapp.LateMembershipEndedCode {
		t.Fatal("answers", acks[0].Code(), acks[1].Code())
	}
	if _, again, _ := lateHTTPBatch(t, fx, 200, pre, after); !bytes.Equal(body, again) {
		t.Fatal("the resend changed the answers")
	}
	// Delivering gives no reading right.
	request, err := protocol.NewReviewResultsRequest(protocol.ReviewResultsRequestSnapshot{RequestID: onboardingID(t), MembershipID: fx.source.MembershipID, EnrollmentID: fx.source.EnrollmentID, Proof: protocol.DeliveryProof{FamilyID: fx.person.auth.Session.FamilyID, AccessToken: fx.person.auth.Session.AccessToken}, Selectors: []protocol.ReviewSelector{{OperationID: pre.ID(), PayloadDigest: pre.PayloadDigest()}}})
	if err != nil {
		t.Fatal(err)
	}
	if status, raw, _ := lateHTTPPost(t, fx, strings.Replace(syncweb.ReviewResultsPath, "{org_id}", fx.scope.OrgID().String(), 1), json.RawMessage(request.CanonicalBytes())); status < 400 {
		t.Fatal("a suspended member read a result", status, string(raw))
	}
}

// The instant of a suspension is the one of the database, whoever writes.
func TestSuspensionInstantIsNotWritable(t *testing.T) {
	x := lateIntakeFixture(t)
	moveMembership(t, x.syncFixtureState, suspendSet+`,suspended_at='2020-01-01'`)
	if at := suspendedAt(t, x.syncFixtureState); at == nil || time.Since(*at) > time.Minute {
		t.Fatal("a suspension took a written instant", at)
	}
	moveMembership(t, x.syncFixtureState, endSet+`,suspended_at='2020-01-01'`)
	if at := suspendedAt(t, x.syncFixtureState); at == nil || time.Since(*at) > time.Minute {
		t.Fatal("an end changed the instant of the suspension", at)
	}
}
