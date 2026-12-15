package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// FieldDecision deliberately carries no reviewer, operation, amendment or
// employee identity. Acknowledged delivery and approval are independent.
type FieldDecision struct {
	TripID             string
	Sequence, Revision int64
	State              review.State
	Reason             string
	RecordedAt         time.Time
}

type OwnReviewRepository interface {
	OwnFieldEntries(context.Context, kernel.OrgScope, ReviewActor, string, string) ([]ReviewEntry, error)
}

type OwnReviewService struct {
	Enabled    bool
	Repository OwnReviewRepository
}

func (s OwnReviewService) Read(ctx context.Context, scope kernel.OrgScope, actor ReviewActor, decision access.Decision, tripID string) (FieldDecision, error) {
	if !s.Enabled {
		return FieldDecision{}, ErrReviewDisabled
	}
	if !canonicalID(tripID) {
		return FieldDecision{}, ErrNotFound
	}
	member := decision.Subject().MembershipID()
	policy := HandoverPolicy(OwnTripsAction)
	if err := authorizedReview(ctx, scope, actor, decision, member, policy); err != nil {
		return FieldDecision{}, err
	}
	if absentPort(s.Repository) {
		return FieldDecision{}, ErrUnavailable
	}
	entries, err := s.Repository.OwnFieldEntries(ctx, scope, actor, member, tripID)
	if guard := authorizedReview(ctx, scope, actor, decision, member, policy); guard != nil {
		return FieldDecision{}, guard
	}
	if err != nil {
		return FieldDecision{}, err
	}
	return fieldDecision(member, tripID, entries)
}

func fieldDecision(member, tripID string, entries []ReviewEntry) (FieldDecision, error) {
	if len(entries) == 0 || entries[0].ActorMembershipID != member {
		return FieldDecision{}, ErrNotFound
	}
	for _, e := range entries {
		if e.Kind == Amend || (e.Kind == review.Resubmit && e.ActorMembershipID != member) {
			return FieldDecision{}, ErrUnavailable
		}
	}
	if _, err := TripRevisions(entries); err != nil {
		return FieldDecision{}, ErrUnavailable
	}
	e := entries[len(entries)-1]
	out := FieldDecision{TripID: tripID, Sequence: e.Sequence, Revision: e.Revision, State: e.State, RecordedAt: e.RecordedAt}
	if e.State == review.Returned || e.State == review.Rejected {
		out.Reason = e.Reason
	}
	return out, nil
}
