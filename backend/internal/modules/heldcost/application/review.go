package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// ErrUnacceptable is the CONFLICT of accepting an item that can only be
// refused; it wraps review.ErrConflict.
var ErrUnacceptable = fmt.Errorf("%w: held cost cannot be accepted", review.ErrConflict)

// Actor is the company session of the request.
type Actor struct {
	private
	AccountID, SessionID string
}

func (a Actor) Validate() error {
	if !canonicalID(a.AccountID) || !canonicalID(a.SessionID) {
		return ErrUnauthorized
	}
	return nil
}

// Filter pages one queue after one item.
type Filter struct {
	private
	AfterID, State string
	Limit          int
}

func (f Filter) Validate() error {
	if f.Limit < 1 || f.Limit > 100 || f.AfterID != "" && !canonicalID(f.AfterID) || !slices.Contains([]string{"", Open, Expired, Accepted, Refused}, f.State) {
		return review.ErrInvalid
	}
	return nil
}

type Page struct {
	private
	Items  []View
	NextID string
}

// DecisionKind is the reviewer's decision.
type DecisionKind string

const (
	Accept DecisionKind = "ACCEPT"
	Refuse DecisionKind = "REFUSE"
)

// DecisionInput is one resolution command.
type DecisionInput struct {
	private
	OperationID, ReviewItemID string
	ExpectedRevision          int64
	Decision                  DecisionKind
	Reason                    string
}

// Decision is a validated resolution command.
type Decision struct {
	private
	value DecisionInput
	valid bool
}

// NewDecision validates identifiers, a positive revision, the decision and
// the shared review reason profile; a refusal states a reason.
func NewDecision(in DecisionInput) (Decision, error) {
	if !canonicalID(in.OperationID) || !canonicalID(in.ReviewItemID) || in.ExpectedRevision < 1 || in.ExpectedRevision == math.MaxInt64 ||
		in.Decision != Accept && in.Decision != Refuse || !utf8.ValidString(in.Reason) || utf8.RuneCountInString(in.Reason) > review.MaxReasonScalars ||
		strings.ContainsFunc(in.Reason, unicode.IsControl) {
		return Decision{}, review.ErrInvalid
	}
	blank := strings.TrimSpace(in.Reason) == ""
	if in.Decision == Refuse && blank {
		return Decision{}, review.ErrReasonRequired
	}
	if in.Reason != "" && blank {
		return Decision{}, review.ErrInvalid
	}
	return Decision{value: in, valid: true}, nil
}

func (d Decision) Snapshot() (DecisionInput, error) {
	if !d.valid {
		return DecisionInput{}, ErrUnavailable
	}
	return d.value, nil
}

// Digest binds the command to the organization and the queue.
func (d Decision) Digest(scope kernel.OrgScope, kind Kind) string {
	in, err := d.Snapshot()
	if err != nil || scope.Validate() != nil {
		return ""
	}
	raw, err := json.Marshal([]any{1, "heldcost.resolve", kind, scope.OrgID().String(), in.OperationID, in.ReviewItemID, in.ExpectedRevision, in.Decision, in.Reason})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Decide applies B-BR-EMP-637 in a fixed order: an unresolved item at the
// named revision, never by its author or responsible employee, then a refusal
// (always admitted) or an acceptance of an item that can still be stored.
func Decide(v View, in DecisionInput) error {
	if v.Revision != 1 || v.Resolution != nil || in.ExpectedRevision != v.Revision || in.ReviewItemID != v.ReviewItemID {
		return review.ErrConflict
	}
	if v.Own {
		return review.ErrSelfApproval
	}
	if in.Decision == Accept && v.Blocked != "" {
		return ErrUnacceptable
	}
	return nil
}

// Repository owns the transaction, the in-transaction company authority and
// the audit event.
type Repository interface {
	ListHeldCosts(context.Context, kernel.OrgScope, Kind, Actor, string, Filter) (Page, error)
	ReadHeldCost(context.Context, kernel.OrgScope, Kind, Actor, string, string) (View, error)
	ResolveHeldCost(context.Context, kernel.OrgScope, Kind, Actor, string, Decision) (protocol.ReviewResolution, bool, error)
}

// Service serves both queues. The request decision is proved before and after
// the store, and the stored answer is proved again.
type Service struct {
	Enabled    bool
	Repository Repository
}

func (s Service) authorized(ctx context.Context, scope kernel.OrgScope, kind Kind, actor Actor, decision access.Decision, target string, write bool) error {
	if !s.Enabled {
		return ErrNotFound
	}
	if ctx == nil || scope.Validate() != nil || actor.Validate() != nil {
		return ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	policy := kind.Policy(write)
	if len(kind.OperationTypes()) == 0 || decision.Subject().Channel() != "web" || decision.Policy() != policy || decision.Check(ctx, scope, actor.AccountID, policy.Permission, target) != nil {
		return ErrUnauthorized
	}
	if v := reflect.ValueOf(s.Repository); !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
		return ErrUnavailable
	}
	return nil
}

// List returns one organization queue: only an organization grant covers it.
func (s Service) List(ctx context.Context, scope kernel.OrgScope, kind Kind, actor Actor, decision access.Decision, filter Filter) (Page, error) {
	if err := filter.Validate(); err != nil {
		return Page{}, err
	}
	target := scope.OrgID().String()
	if err := s.authorized(ctx, scope, kind, actor, decision, target, false); err != nil {
		return Page{}, err
	}
	page, err := s.Repository.ListHeldCosts(ctx, scope, kind, actor, decision.Subject().MembershipID(), filter)
	if guard := s.authorized(ctx, scope, kind, actor, decision, target, false); guard != nil {
		return Page{}, guard
	}
	if err != nil {
		return Page{}, err
	}
	if len(page.Items) > filter.Limit || page.NextID != "" && (len(page.Items) != filter.Limit || page.Items[len(page.Items)-1].ReviewItemID != page.NextID) {
		return Page{}, ErrUnavailable
	}
	prior := filter.AfterID
	for _, v := range page.Items {
		if v.Validate(kind) != nil || v.ReviewItemID <= prior || filter.State != "" && v.State != filter.State {
			return Page{}, ErrUnavailable
		}
		prior = v.ReviewItemID
	}
	return page, nil
}

// Read returns one item whose structure the reviewer covers.
func (s Service) Read(ctx context.Context, scope kernel.OrgScope, kind Kind, actor Actor, decision access.Decision, id string) (View, error) {
	if !canonicalID(id) {
		return View{}, ErrNotFound
	}
	if err := s.authorized(ctx, scope, kind, actor, decision, id, false); err != nil {
		return View{}, err
	}
	view, err := s.Repository.ReadHeldCost(ctx, scope, kind, actor, decision.Subject().MembershipID(), id)
	if guard := s.authorized(ctx, scope, kind, actor, decision, id, false); guard != nil {
		return View{}, guard
	}
	if err != nil {
		return View{}, err
	}
	if view.Validate(kind) != nil || view.ReviewItemID != id {
		return View{}, ErrUnavailable
	}
	return view, nil
}

// Resolve applies one decision and proves the stored resolution.
func (s Service) Resolve(ctx context.Context, scope kernel.OrgScope, kind Kind, actor Actor, decision access.Decision, command Decision) (protocol.ReviewResolution, bool, error) {
	in, err := command.Snapshot()
	if err != nil {
		return protocol.ReviewResolution{}, false, err
	}
	if err := s.authorized(ctx, scope, kind, actor, decision, in.ReviewItemID, true); err != nil {
		return protocol.ReviewResolution{}, false, err
	}
	result, replay, err := s.Repository.ResolveHeldCost(ctx, scope, kind, actor, decision.Subject().MembershipID(), command)
	if guard := s.authorized(ctx, scope, kind, actor, decision, in.ReviewItemID, true); guard != nil {
		return protocol.ReviewResolution{}, false, guard
	}
	if err != nil {
		return protocol.ReviewResolution{}, false, err
	}
	v := result.Snapshot()
	want := map[DecisionKind]string{Accept: protocol.ReviewAccepted, Refuse: protocol.ReviewRefused}[in.Decision]
	if _, err := protocol.NewReviewResolution(v); err != nil || v.ReviewItemID != in.ReviewItemID || v.ResolutionID != in.OperationID || v.Outcome != want || v.Reason != in.Reason {
		return protocol.ReviewResolution{}, false, ErrUnavailable
	}
	return result, replay, nil
}
