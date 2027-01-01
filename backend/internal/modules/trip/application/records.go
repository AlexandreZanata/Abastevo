package application

import (
	"context"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
)

// EMP-TRIP-006 company reads of every stored trip (B-BR-EMP-703..706,
// EDR-419): a list with filters and one trip with its timeline, both under
// trip.trip.read.

// TimelineLimit bounds the facts of one trip read.
const TimelineLimit = 150

// ReadPolicy is trip.trip.read, the policy of both reads.
func ReadPolicy() access.Policy {
	return access.Policy{Permission: "trip.trip.read", Capability: "organizations", Effect: access.Read}
}

// EndKind says how a trip ended; empty while it is open.
type EndKind string

const (
	EndFinish       EndKind = "FINISH"
	EndClosure      EndKind = "CLOSURE"
	EndCancellation EndKind = "CANCELLATION"
)

// TripFilter narrows the trip list. Every field is optional but the limit.
type TripFilter struct {
	private
	AfterID     string
	Limit       int
	Operational trip.State
	Review      trip.ReviewState
	// FromDay and ToDay bound the reporting day, both included.
	FromDay, ToDay string
	// Search is a part of the vehicle's name, fleet number or plate, or of the
	// responsible person's name.
	Search string
}

func validDay(v string) bool {
	at, err := time.Parse(time.DateOnly, v)
	return err == nil && at.Year() >= 1
}

func (f TripFilter) Validate() error {
	if f.Limit < 1 || f.Limit > 100 || f.AfterID != "" && !canonicalID(f.AfterID) {
		return review.ErrInvalid
	}
	if f.Operational != "" {
		switch f.Operational {
		case trip.InProgress, trip.Paused, trip.Completed, trip.Cancelled:
		default:
			return review.ErrInvalid
		}
	}
	if f.Review != "" {
		if _, err := trip.ParseReviewState(string(f.Review)); err != nil {
			return review.ErrInvalid
		}
	}
	if f.FromDay != "" && !validDay(f.FromDay) || f.ToDay != "" && !validDay(f.ToDay) || f.FromDay != "" && f.ToDay != "" && f.FromDay > f.ToDay {
		return review.ErrInvalid
	}
	if !utf8.ValidString(f.Search) || utf8.RuneCountInString(f.Search) > fleetapp.SearchLimit || slices.ContainsFunc([]rune(f.Search), unicode.IsControl) {
		return review.ErrInvalid
	}
	return nil
}

// SearchTerms folds the typed search as the fleet list does (B-BR-EMP-702).
func (f TripFilter) SearchTerms() (text, key string) {
	return fleetapp.AssetFilter{Search: f.Search}.SearchTerms()
}

// TripItem is one trip of the list. HeldRecords counts the records of the trip
// that arrived and still wait for a decision (B-BR-EMP-705).
type TripItem struct {
	private
	TripID, AssetID, AssetLabel              string
	ResponsibleMembershipID, ResponsibleName string
	StartedAt                                time.Time
	EndedAt                                  *time.Time
	EndedBy                                  EndKind
	ReportingDay                             string
	Operational                              trip.State
	Review                                   trip.ReviewState
	HeldRecords                              int64
}

func (v TripItem) valid() bool {
	if !canonicalID(v.TripID) || !canonicalID(v.AssetID) || !canonicalID(v.ResponsibleMembershipID) || v.StartedAt.IsZero() || !validDay(v.ReportingDay) || v.HeldRecords < 0 ||
		v.AssetLabel == "" || !validAssigneeText(v.AssetLabel, 400) || !validAssigneeText(v.ResponsibleName, 200) || (v.EndedAt == nil) != (v.EndedBy == "") {
		return false
	}
	if _, err := trip.ParseReviewState(string(v.Review)); err != nil {
		return false
	}
	switch v.Operational {
	case trip.InProgress, trip.Paused:
		return v.EndedBy == ""
	case trip.Completed:
		return v.EndedBy == EndFinish || v.EndedBy == EndClosure
	case trip.Cancelled:
		return v.EndedBy == EndCancellation
	}
	return false
}

type TripPage struct {
	private
	Items  []TripItem
	NextID string
}

// TripReading is a reading in use: the stored one with every approved
// correction, or the reason it is missing.
type TripReading struct {
	private
	Kind          meter.Kind
	Value         *int64
	MissingReason string
	Corrected     bool
}

// TripFact is one timeline fact without the text the driver typed
// (B-BR-EMP-706). Reason is the recorded ground of a cancellation, a closure
// or a handover.
type TripFact struct {
	private
	Type       string
	At         time.Time
	ReceivedAt time.Time
	Reason     string
}

const (
	factClosure  = "CLOSURE"
	factHandover = "HANDOVER"
)

// TripHandover is one change of the responsible person, with both names.
type TripHandover struct {
	private
	HandedOverAt     time.Time
	FromName, ToName string
	Reason           string
}

// TripView is one trip as the company reads it.
type TripView struct {
	TripItem
	Revision, ReviewRevision, EffectiveRevision int64
	ReceivedAt                                  time.Time
	Start                                       TripReading
	Final                                       *TripReading
	// Usage is what the readings in use give. It is approved only when
	// EffectiveRevision is positive.
	Usage             RevisionUsage
	History           []ReviewEntry
	Closure           *ClosureRecord
	Handovers         []TripHandover
	Timeline          []TripFact
	TimelineTruncated bool
	// ImplementIDs are the implements attached when the trip started
	// (BR-FLEET-033), derived from the attachment periods.
	ImplementIDs []string
}

// readings returns the values in use at the effective revision, or the stored
// ones while no revision was submitted.
func readings(record Record, amendments []AmendmentRecord, r Revisions) (TripReading, *TripReading) {
	from, to := copyPointer(record.ReadingValue), (*int64)(nil)
	if record.Finish != nil {
		to = copyPointer(record.Finish.ReadingValue)
	}
	if effective := r.Effective(); effective > 0 {
		from, to = Values(record, amendments, r, effective)
	}
	reading := func(kind string, stored, used *int64, missing *string) TripReading {
		out := TripReading{Kind: meter.Kind(kind), Value: used, Corrected: used != nil && (stored == nil || *stored != *used)}
		if used == nil && missing != nil {
			out.MissingReason = *missing
		}
		return out
	}
	start := reading(record.ReadingKind, record.ReadingValue, from, record.MissingReason)
	if record.Finish == nil {
		return start, nil
	}
	final := reading(record.Finish.ReadingKind, record.Finish.ReadingValue, to, record.Finish.MissingReason)
	return start, &final
}

// TripFacts merges the stored timeline with the closure and the handovers, in
// order of instant, and drops every text the driver typed but the ground of a
// cancellation.
func TripFacts(entries []TimelineEntry, record Record) ([]TripFact, bool) {
	facts := make([]TripFact, 0, len(entries)+len(record.Handovers)+1)
	for _, e := range entries {
		fact := TripFact{Type: e.FactType, At: e.Item.At, ReceivedAt: e.ReceivedAt}
		if e.FactType == string(trip.CommandCancel) && e.Text != nil {
			fact.Reason = *e.Text
		}
		facts = append(facts, fact)
	}
	for _, h := range record.Handovers {
		facts = append(facts, TripFact{Type: factHandover, At: h.HandedOverAt, ReceivedAt: h.HandedOverAt, Reason: h.Reason})
	}
	if c := record.Closure; c != nil {
		facts = append(facts, TripFact{Type: factClosure, At: c.ClosedAt, ReceivedAt: c.ClosedAt, Reason: c.Reason})
	}
	slices.SortStableFunc(facts, func(a, b TripFact) int { return a.At.Compare(b.At) })
	if len(facts) > TimelineLimit {
		return facts[:TimelineLimit], true
	}
	return facts, false
}

// NewTripView builds the read from the stored trip and its review history.
func NewTripView(scope kernel.OrgScope, item TripItem, record Record, entries []ReviewEntry, amendments []AmendmentRecord, timeline []TimelineEntry, names map[string]string) (TripView, error) {
	revisions, err := TripRevisions(entries)
	if err != nil {
		return TripView{}, ErrUnavailable
	}
	item.TripID, item.AssetID, item.StartedAt = record.ID, record.AssetID, record.Declared.OccurredAt
	item.ReportingDay, item.Operational, item.Review = record.Reporting.Day, record.State, trip.ReviewState(revisions.State())
	item.ResponsibleMembershipID, _ = record.Responsible()
	item.ResponsibleName = names[item.ResponsibleMembershipID]
	switch {
	case record.Finish != nil:
		at := record.Finish.Declared.OccurredAt
		item.EndedAt, item.EndedBy = &at, EndFinish
	case record.Closure != nil:
		at := record.Closure.ClosedAt
		item.EndedAt, item.EndedBy = &at, EndClosure
	case record.State == trip.Cancelled && len(record.Transitions) > 0:
		at := record.Transitions[len(record.Transitions)-1].Declared.OccurredAt
		item.EndedAt, item.EndedBy = &at, EndCancellation
	}
	view := TripView{TripItem: item, Revision: record.Revision(), ReviewRevision: revisions.Latest(), EffectiveRevision: revisions.Effective(), ReceivedAt: record.ReceivedAt,
		History: slices.Clone(entries), Closure: copyPointer(record.Closure)}
	view.Start, view.Final = readings(record, amendments, revisions)
	var end *int64
	if view.Final != nil {
		end = view.Final.Value
	}
	revision := revisions.Effective()
	if revision == 0 {
		revision = revisions.Latest()
	}
	if view.Usage, err = UsageOf(scope, record, revision, view.Start.Value, end); err != nil {
		return TripView{}, err
	}
	for _, h := range record.Handovers {
		view.Handovers = append(view.Handovers, TripHandover{HandedOverAt: h.HandedOverAt, FromName: names[h.FromMembershipID], ToName: names[h.ToMembershipID], Reason: h.Reason})
	}
	view.Timeline, view.TimelineTruncated = TripFacts(timeline, record)
	return view, nil
}

// RecordsRepository owns the transaction and the in-transaction authority.
type RecordsRepository interface {
	ListTrips(context.Context, kernel.OrgScope, ReviewActor, string, TripFilter) (TripPage, error)
	ReadTrip(context.Context, kernel.OrgScope, ReviewActor, string, string) (TripView, error)
}

// RecordsService serves the two reads.
type RecordsService struct {
	Enabled    bool
	Repository RecordsRepository
}

// List returns one page of the trips the member's grants reach.
func (s RecordsService) List(ctx context.Context, scope kernel.OrgScope, actor ReviewActor, decision access.Decision, filter TripFilter) (TripPage, error) {
	if !s.Enabled {
		return TripPage{}, ErrReviewDisabled
	}
	if err := filter.Validate(); err != nil {
		return TripPage{}, err
	}
	if err := authorizedReview(ctx, scope, actor, decision, scope.OrgID().String(), ReadPolicy()); err != nil {
		return TripPage{}, err
	}
	if absentPort(s.Repository) {
		return TripPage{}, ErrUnavailable
	}
	page, err := s.Repository.ListTrips(ctx, scope, actor, decision.Subject().MembershipID(), filter)
	if guard := authorizedReview(ctx, scope, actor, decision, scope.OrgID().String(), ReadPolicy()); guard != nil {
		return TripPage{}, guard
	}
	if err != nil {
		return TripPage{}, err
	}
	if len(page.Items) > filter.Limit || page.NextID != "" && (len(page.Items) != filter.Limit || page.Items[len(page.Items)-1].TripID != page.NextID) {
		return TripPage{}, ErrUnavailable
	}
	seen := map[string]bool{}
	for i, v := range page.Items {
		if !v.valid() || seen[v.TripID] || i > 0 && v.StartedAt.After(page.Items[i-1].StartedAt) || filter.Operational != "" && v.Operational != filter.Operational ||
			filter.Review != "" && v.Review != filter.Review || filter.FromDay != "" && v.ReportingDay < filter.FromDay || filter.ToDay != "" && v.ReportingDay > filter.ToDay {
			return TripPage{}, ErrUnavailable
		}
		seen[v.TripID] = true
	}
	return TripPage{Items: slices.Clone(page.Items), NextID: page.NextID}, nil
}

// Read returns one trip under the same proof.
func (s RecordsService) Read(ctx context.Context, scope kernel.OrgScope, actor ReviewActor, decision access.Decision, tripID string) (TripView, error) {
	if !s.Enabled {
		return TripView{}, ErrReviewDisabled
	}
	if !canonicalID(tripID) {
		return TripView{}, ErrNotFound
	}
	if err := authorizedReview(ctx, scope, actor, decision, tripID, ReadPolicy()); err != nil {
		return TripView{}, err
	}
	if absentPort(s.Repository) {
		return TripView{}, ErrUnavailable
	}
	view, err := s.Repository.ReadTrip(ctx, scope, actor, decision.Subject().MembershipID(), tripID)
	if guard := authorizedReview(ctx, scope, actor, decision, tripID, ReadPolicy()); guard != nil {
		return TripView{}, guard
	}
	if err != nil {
		return TripView{}, err
	}
	if view.TripID != tripID || !view.valid() || len(view.Timeline) == 0 || len(view.Timeline) > TimelineLimit || view.Revision < OpenRevision || view.ReceivedAt.IsZero() {
		return TripView{}, ErrUnavailable
	}
	return view, nil
}
