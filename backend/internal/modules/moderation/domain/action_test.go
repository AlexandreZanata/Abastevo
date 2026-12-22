package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validActionParams() ActionParams {
	return ActionParams{
		ID:      "a0000000-0000-4000-8000-000000000001",
		CaseID:  "c0000000-0000-4000-8000-000000000001",
		ActorID: "op-7", Action: ActionReview,
		Reason: "triage: conflicting reports", OccurredAt: time.Now(),
	}
}

func TestNewActionValid(t *testing.T) {
	a, evt, err := NewAction(validActionParams())
	if err != nil {
		t.Fatalf("valid action rejected: %v", err)
	}
	if a.ActorID != "op-7" || a.PolicyVersion != PolicyV1 {
		t.Errorf("action = %+v", a)
	}
	if evt.ActionID != a.ID || evt.Name() != "ModerationActionRecorded" {
		t.Errorf("event = %+v", evt)
	}
}

func TestNewActionRequiresOperatorAndReason(t *testing.T) {
	p := validActionParams()
	p.ActorID = "  "
	if _, _, err := NewAction(p); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("anonymous operator = %v", err)
	}
	p = validActionParams()
	p.Reason = ""
	if _, _, err := NewAction(p); !errors.Is(err, ErrBadReason) {
		t.Errorf("empty reason = %v", err)
	}
	p = validActionParams()
	p.Reason = strings.Repeat("r", MaxReasonChars+1)
	if _, _, err := NewAction(p); !errors.Is(err, ErrBadReason) {
		t.Errorf("long reason = %v", err)
	}
	p = validActionParams()
	p.Action = "BAN"
	if _, _, err := NewAction(p); !errors.Is(err, ErrUnknownAction) {
		t.Errorf("unknown action = %v", err)
	}
}

func TestAllowedForTarget(t *testing.T) {
	if !AllowedForTarget(ActionInvalidate, TargetObservation) {
		t.Error("invalidate observation refused")
	}
	if AllowedForTarget(ActionInvalidate, TargetContributor) {
		t.Error("invalidate contributor allowed")
	}
	if !AllowedForTarget(ActionBlock, TargetContributor) {
		t.Error("block contributor refused")
	}
	if AllowedForTarget(ActionBlock, TargetObservation) {
		t.Error("block observation allowed")
	}
	for _, a := range []string{ActionReview, ActionResolve, ActionDismiss} {
		for _, target := range []string{TargetObservation, TargetDispute, TargetContributor, TargetEvidence, TargetComment, TargetStationClaim, TargetForumPost, TargetForumComment} {
			if !AllowedForTarget(a, target) {
				t.Errorf("%s on %s refused", a, target)
			}
		}
	}
	if AllowedForTarget(ActionInvalidate, TargetStationClaim) {
		t.Error("invalidate station claim allowed (reports never auto-decide)")
	}
	if AllowedForTarget(ActionBlock, TargetStationClaim) {
		t.Error("block station claim allowed")
	}
	if !AllowedForTarget(ActionInvalidate, TargetComment) {
		t.Error("invalidate comment refused")
	}
	if !AllowedForTarget(ActionInvalidate, TargetForumPost) {
		t.Error("invalidate forum post refused")
	}
	if !AllowedForTarget(ActionInvalidate, TargetForumComment) {
		t.Error("invalidate forum comment refused")
	}
	if AllowedForTarget(ActionBlock, TargetComment) {
		t.Error("block comment allowed")
	}
	if AllowedForTarget(ActionBlock, TargetForumPost) {
		t.Error("block forum post allowed")
	}
	if AllowedForTarget(ActionBlock, TargetForumComment) {
		t.Error("block forum comment allowed")
	}
	if AllowedForTarget("BAN", TargetObservation) {
		t.Error("unknown action allowed")
	}
}

func TestNextStatus(t *testing.T) {
	cases := []struct {
		action, from, want string
	}{
		{ActionReview, StatusOpen, StatusInReview},
		{ActionInvalidate, StatusOpen, StatusResolved},
		{ActionInvalidate, StatusInReview, StatusResolved},
		{ActionBlock, StatusInReview, StatusResolved},
		{ActionResolve, StatusOpen, StatusResolved},
		{ActionDismiss, StatusOpen, StatusRejected},
		{ActionDismiss, StatusInReview, StatusRejected},
	}
	for _, tc := range cases {
		got, err := NextStatus(tc.action, tc.from)
		if err != nil || got != tc.want {
			t.Errorf("%s from %s = %q, %v; want %q", tc.action, tc.from, got, err, tc.want)
		}
	}
	if _, err := NextStatus(ActionReview, StatusInReview); !errors.Is(err, ErrBadTransition) {
		t.Errorf("re-review = %v", err)
	}
	if _, err := NextStatus(ActionResolve, StatusResolved); !errors.Is(err, ErrTerminalCase) {
		t.Errorf("resolved reopen = %v", err)
	}
	if _, err := NextStatus(ActionDismiss, StatusRejected); !errors.Is(err, ErrTerminalCase) {
		t.Errorf("rejected reopen = %v", err)
	}
}

func TestContributionActionEligibility(t *testing.T) {
	for _, action := range []string{ActionReview, ActionInvalidate, ActionResolve, ActionDismiss} {
		if !AllowedForTarget(action, TargetContribution) {
			t.Errorf("%s refused for CONTRIBUTION", action)
		}
	}
	if AllowedForTarget(ActionBlock, TargetContribution) {
		t.Error("BLOCK accepted for CONTRIBUTION; blocking applies to contributors")
	}
}

// B-BR-SAFE-04: user reports are triaged and closed, never auto-decided;
// operators act on the referenced content through its own case.
func TestCommunityAccountTargetActions(t *testing.T) {
	for _, a := range []string{ActionReview, ActionResolve, ActionDismiss} {
		if !AllowedForTarget(a, TargetCommunityAccount) {
			t.Errorf("%s on community account refused", a)
		}
	}
	for _, a := range []string{ActionInvalidate, ActionBlock} {
		if AllowedForTarget(a, TargetCommunityAccount) {
			t.Errorf("%s on community account allowed", a)
		}
	}
}

// B-BR-DRIVER-PHOTO-03, B-BR-EV-13: operators remove the content or keep it;
// nothing on these cases can block the account behind it.
func TestContentOnlyTargetActions(t *testing.T) {
	for _, target := range []string{TargetDriverPhoto, TargetChargingObservation} {
		for _, a := range []string{ActionReview, ActionInvalidate, ActionResolve, ActionDismiss} {
			if !AllowedForTarget(a, target) {
				t.Errorf("%s on %s refused", a, target)
			}
		}
		if AllowedForTarget(ActionBlock, target) {
			t.Errorf("BLOCK on %s allowed", target)
		}
	}
}
