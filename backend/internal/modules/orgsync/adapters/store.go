// Package adapters owns the organization intake ledger and its scoped transaction.
package adapters

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgsync"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	events "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/application"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errPendingRollback = errors.New("orgsync: guarded dependency pending")

func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

type Config struct {
	Pool          *pgxpool.Pool
	ConfirmSource func(context.Context, pgx.Tx, app.Source) (time.Time, error)
	// ConfirmLate proves the exact ended period of a late source and returns
	// its server end evidence and the database clock (EMP-OFFL-009). Nil
	// leaves late intake unavailable.
	ConfirmLate func(context.Context, pgx.Tx, app.Source) (app.LateAccess, time.Time, error)
	// AssessState decides organization state and plan before the owner for a
	// new operation from its declared instant (EMP-OFFL-012). The zero
	// decision lets the owner decide. Nil keeps the previous behaviour.
	AssessState  func(context.Context, pgx.Tx, app.Source, protocol.Operation, app.Descriptor, time.Time) (app.StateDecision, error)
	Audit        auditing.TransactionRunner
	AuditCatalog audit.Catalog
	EventCatalog event.Catalog
	EventWriter  events.Writer
	// Exact source-owned consumer plans indexed by handler type, then final result.
	Plans map[string]map[string][]string
	// Exact source-owned atomic outcomes; never inferred from an absent catalog.
	NoAsyncPlans map[app.OperationKey]map[string]app.FollowupMode
}
type Store struct {
	config         Config
	invalidNoAsync bool
}

func NewStore(config Config) *Store {
	plans := make(map[string]map[string][]string, len(config.Plans))
	for kind, results := range config.Plans {
		plans[kind] = make(map[string][]string, len(results))
		for result, consumers := range results {
			plans[kind][result] = append([]string(nil), consumers...)
		}
	}
	config.Plans = plans
	noAsync := make(map[app.OperationKey]map[string]app.FollowupMode, len(config.NoAsyncPlans))
	invalid := false
	for key, results := range config.NoAsyncPlans {
		if !protocol.ValidOperationType(key.Type) || key.Schema != 1 {
			invalid = true
		}
		noAsync[key] = make(map[string]app.FollowupMode, len(results))
		for result, mode := range results {
			if !(mode == app.NoAsyncFollowup && (result == protocol.Accepted || result == protocol.Rejected)) && !(mode == app.AtomicReview && result == protocol.AcceptedForReview) {
				invalid = true
			}
			noAsync[key][result] = mode
		}
	}
	config.NoAsyncPlans = noAsync
	return &Store{config: config, invalidNoAsync: invalid}
}
func AuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: "offl.operation.accepted", TargetType: "offl.operation", Reasons: []string{"intake"}, RequireReason: true},
		{Action: "offl.operation.review", TargetType: "offl.operation", Reasons: []string{"intake"}, RequireReason: true},
		{Action: "offl.operation.refused", TargetType: "offl.operation", Reasons: []string{"intake"}, RequireReason: true},
	}
}
func EventDefinitions(consumers []string) []event.Definition {
	return []event.Definition{
		{Name: "offl.operation.accepted", TargetType: "offl.operation", Consumers: append([]string(nil), consumers...)},
		{Name: "offl.operation.review", TargetType: "offl.operation", Consumers: append([]string(nil), consumers...)},
		{Name: "offl.operation.refused", TargetType: "offl.operation", Consumers: append([]string(nil), consumers...)},
	}
}
func action(result string) string {
	switch result {
	case protocol.Accepted:
		return "offl.operation.accepted"
	case protocol.AcceptedForReview:
		return "offl.operation.review"
	case protocol.Rejected:
		return "offl.operation.refused"
	}
	return ""
}
func (s *Store) plan(source app.Source, op protocol.Operation, descriptor app.Descriptor, result string, proof app.ReviewProof) (event.Plan, audit.Event, error) {
	if s == nil || s.invalidNoAsync || descriptor.Validate() != nil || descriptor.Type != op.Snapshot().Type || !slices.Contains(descriptor.Results(), result) {
		return event.Plan{}, audit.Event{}, app.ErrUnavailable
	}
	if result == protocol.AcceptedForReview && nilPort(proof) {
		return event.Plan{}, audit.Event{}, app.ErrUnavailable
	}
	name := action(result)
	a := audit.Event{OperationID: op.ID(), ActorID: source.Actor.AccountID, Action: name, TargetType: "offl.operation", TargetID: op.ID(), ReasonCode: "intake", RequestHash: strings.TrimPrefix(op.PayloadDigest(), "sha256:")}
	if s.config.AuditCatalog.Validate(a) != nil {
		return event.Plan{}, audit.Event{}, app.ErrUnavailable
	}
	mode, declared := s.config.NoAsyncPlans[app.OperationKey{Type: descriptor.Type, Schema: descriptor.Schema}][result]
	if declared {
		validMode := mode == app.NoAsyncFollowup && (result == protocol.Accepted || result == protocol.Rejected) || mode == app.AtomicReview && result == protocol.AcceptedForReview && !nilPort(proof)
		if !validMode || len(descriptor.TerminalResults) == 0 || len(s.config.Plans[descriptor.Type][result]) != 0 {
			return event.Plan{}, audit.Event{}, app.ErrUnavailable
		}
		return event.Plan{}, a, nil
	}
	if nilPort(s.config.EventWriter) {
		return event.Plan{}, audit.Event{}, app.ErrUnavailable
	}
	plan, bound, e := s.config.EventCatalog.Prepare(source.Scope, a, event.Event{ID: op.ID(), Name: name, TargetType: "offl.operation", TargetID: op.ID(), Revision: 1}, s.config.Plans[op.Snapshot().Type][result])
	if e != nil {
		return event.Plan{}, audit.Event{}, app.ErrUnavailable
	}
	return plan, bound, nil
}
func ackFor(op protocol.Operation, o app.Outcome, at time.Time, limits protocol.Limits) (protocol.Acknowledgement, error) {
	received := ""
	if o.Result != protocol.Retry {
		received = orgtime.FormatInstant(at)
	}
	return protocol.NewAcknowledgement(op, protocol.AcknowledgementSnapshot{Result: o.Result, Code: o.Code, EntityRevision: o.EntityRevision, ReceivedAt: received, ReviewItemID: o.ReviewItemID, Warnings: o.Warnings}, limits)
}

// assessSkewTx compares the optional v2 device clock sample against the server
// receipt instant using the organization's clock_skew_limit_seconds setting
// (default 300s). v1 requests (sample == nil) never query settings or flag skew.
func assessSkewTx(ctx context.Context, tx pgx.Tx, org string, sample *time.Time, receiptAt time.Time) ([]string, error) {
	if sample == nil {
		return nil, nil
	}
	var limit int64
	var limitPtr *int64
	err := tx.QueryRow(ctx, `SELECT (v.settings_values->'policies'->>'clock_skew_limit_seconds')::bigint
 FROM org_settings_heads h
 JOIN org_settings_versions v ON (v.org_id,v.revision)=(h.org_id,h.revision)
 WHERE h.org_id=$1`, org).Scan(&limit)
	if err == nil {
		limitPtr = &limit
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	skew, err := orgtime.AssessClockSkew(*sample, receiptAt, limitPtr)
	if err != nil {
		return nil, err
	}
	if skew.Flag == "CLOCK_SKEW" {
		return []string{"CLOCK_SKEW"}, nil
	}
	return nil, nil
}

func withSkewWarning(outcome app.Outcome, warnings []string) app.Outcome {
	if len(warnings) == 0 {
		return outcome
	}
	next := outcome.Copy()
	if !slices.Contains(next.Warnings, "CLOCK_SKEW") {
		next.Warnings = append(next.Warnings, "CLOCK_SKEW")
		slices.Sort(next.Warnings)
	}
	return next
}

// storedAcknowledgement revalidates a stored final receipt against its
// canonical bytes, typed mirrors and bound audit before any replay exposure.
func storedAcknowledgement(stored q.ReadAcknowledgementRow, source app.Source, op protocol.Operation, limits protocol.Limits, descriptor app.Descriptor) (protocol.Acknowledgement, app.Outcome, error) {
	raw := stored.CanonicalAck
	ack, e := protocol.ParseAcknowledgement(raw, op, limits)
	if e != nil || !ack.IsFinal() || !bytes.Equal(raw, ack.CanonicalBytes()) {
		return protocol.Acknowledgement{}, app.Outcome{}, app.ErrUnavailable
	}
	a := ack.Snapshot()
	if !slices.Contains(descriptor.Results(), a.Result) {
		return protocol.Acknowledgement{}, app.Outcome{}, app.ErrUnavailable
	}
	received, e := orgtime.ParseInstant(a.ReceivedAt)
	if e != nil || !stored.ReceivedAt.Valid || !stored.ReceivedAt.Time.Equal(received) || stored.Result != a.Result || stored.Code != a.Code || stored.ReviewItemID != a.ReviewItemID || !slices.Equal(stored.Warnings, a.Warnings) || stored.EntityRevision.Valid != (a.EntityRevision != nil) || (a.EntityRevision != nil && stored.EntityRevision.Int64 != *a.EntityRevision) || stored.AuditActorID != source.Actor.AccountID || stored.AuditAction != action(a.Result) || stored.AuditTargetType != "offl.operation" || stored.AuditTargetID != op.ID() || stored.SourceAuditHash != stored.AuditHash {
		return protocol.Acknowledgement{}, app.Outcome{}, app.ErrUnavailable
	}
	return ack, app.Outcome{Result: a.Result, Code: a.Code, EntityRevision: a.EntityRevision, ReviewItemID: a.ReviewItemID, Warnings: a.Warnings}, nil
}

func (s *Store) Process(ctx context.Context, source app.Source, op protocol.Operation, limits protocol.Limits, handler app.Handler) (protocol.Acknowledgement, error) {
	var result protocol.Acknowledgement
	if s == nil || s.config.Pool == nil || s.config.ConfirmSource == nil || nilPort(s.config.Audit) || nilPort(handler) || source.Validate() != nil {
		return result, app.ErrUnavailable
	}
	descriptor := handler.Descriptor().Copy()
	v := op.Snapshot()
	if descriptor.Validate() != nil || descriptor.Type != v.Type {
		return result, app.ErrUnavailable
	}
	var proof app.ReviewProof
	if slices.Contains(descriptor.Results(), protocol.AcceptedForReview) {
		provider, ok := handler.(app.ReviewProofProvider)
		if !ok || nilPort(provider) {
			return result, app.ErrUnavailable
		}
		proof = provider.ReviewProof()
		if nilPort(proof) {
			return result, app.ErrUnavailable
		}
	}
	binding, e := protocol.NewBinding(source.Actor.AccountID, source.Origin, source.Scope.OrgID().String())
	if e != nil {
		return result, app.SourceDenied(orgapi.NotFound)
	}
	if _, e = protocol.ParseOperation(op.CanonicalBytes(), binding, limits); e != nil || v.MembershipID != source.MembershipID || v.EnrollmentID != source.EnrollmentID {
		return result, app.SourceDenied(orgapi.NotFound)
	}
	for _, outcome := range descriptor.Results() {
		if _, _, e := s.plan(source, op, descriptor, outcome, proof); e != nil {
			return result, app.ErrUnavailable
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	e = database.WithOrgTx(ctx, s.config.Pool, source.Scope, func(tx pgx.Tx) error {
		fresh := func() (time.Time, error) {
			at, e := s.config.ConfirmSource(ctx, tx, source)
			if e != nil {
				if errors.Is(e, app.ErrSourceDenied) {
					return time.Time{}, e
				}
				return time.Time{}, app.SourceDenied(e)
			}
			if at.IsZero() {
				return time.Time{}, app.SourceDenied(app.ErrUnavailable)
			}
			return at, nil
		}
		admittedAt, e := fresh()
		if e != nil {
			return e
		}
		pending := func() error {
			outcome := app.Outcome{Result: protocol.Retry, Code: "DEPENDENCY_PENDING"}
			if e := handler.Confirm(ctx, app.Borrow(tx), source, op, app.Write, outcome); e != nil {
				if errors.Is(e, app.ErrSourceDenied) || !errors.Is(e, app.ErrDependencyPending) {
					return e
				}
			}
			if _, e := fresh(); e != nil {
				return e
			}
			return errPendingRollback
		}
		guardError := func(e error) error {
			if errors.Is(e, app.ErrSourceDenied) {
				return e
			}
			if errors.Is(e, app.ErrDependencyPending) {
				return pending()
			}
			return e
		}
		queries := q.New(tx)
		db := app.Borrow(tx)
		proofError := func(err error) error {
			if errors.Is(err, app.ErrSourceDenied) {
				return err
			}
			return app.SourceDenied(err)
		}
		original, e := queries.ReadOperation(ctx, q.ReadOperationParams{OrgID: v.OrgID, OperationID: op.ID()})
		exists := e == nil
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if exists && (original.OwnerAccountID != v.OwnerAccountID || original.ApiOrigin != v.APIOrigin || original.MembershipID != v.MembershipID || original.EnrollmentID != v.EnrollmentID) {
			return app.SourceDenied(orgapi.NotFound)
		}
		if exists && original.PayloadDigest != op.PayloadDigest() {
			// EMP-OFFL-012: a state decision's identifier is refused without
			// owner authority, which a suspension denies.
			if recorded, e := s.stateRecorded(ctx, queries, v.OrgID, op.ID()); e != nil {
				return e
			} else if recorded {
				at, e := fresh()
				if e != nil {
					return e
				}
				result, e = ackFor(op, app.Outcome{Result: protocol.Rejected, Code: "OPERATION_ID_REUSED"}, at, limits)
				return e
			}
			if e := handler.Admit(ctx, db, source, op, app.Write); e != nil {
				return guardError(e)
			}
			outcome := app.Outcome{Result: protocol.Rejected, Code: "OPERATION_ID_REUSED"}
			if e := handler.Confirm(ctx, db, source, op, app.Write, outcome); e != nil {
				return guardError(e)
			}
			at, e := fresh()
			if e != nil {
				return e
			}
			result, e = ackFor(op, outcome, at, limits)
			return e
		}
		if exists {
			if original.OperationType != v.Type || original.OperationSchema != v.OperationSchema || original.EntityType != v.Entity.Type || original.EntityID != v.Entity.ID {
				return app.ErrUnavailable
			}
			stored, e := queries.ReadAcknowledgement(ctx, q.ReadAcknowledgementParams{OrgID: v.OrgID, OperationID: op.ID()})
			if e == nil {
				if replayed, done, e := s.replayState(ctx, tx, source, op, limits, descriptor, proof, stored, fresh); done || e != nil {
					result = replayed
					return e
				}
				ownReview := false
				if proof != nil {
					ownReview, e = proof.CheckOwnReceiptTx(ctx, app.Borrow(db), source, op)
					if e != nil {
						return proofError(e)
					}
				}
				if !ownReview {
					if e := handler.Admit(ctx, db, source, op, app.ReadReceipt); e != nil {
						if errors.Is(e, app.ErrDependencyPending) && !errors.Is(e, app.ErrSourceDenied) {
							return app.ErrUnavailable
						}
						return e
					}
				}
				ack, outcome, e := storedAcknowledgement(stored, source, op, limits, descriptor)
				if e != nil {
					return e
				}
				if outcome.Result == protocol.AcceptedForReview {
					if nilPort(proof) {
						return proofError(app.ErrUnavailable)
					}
					if e := proof.CheckHeldTx(ctx, app.Borrow(db), source, op, outcome.Copy()); e != nil {
						return proofError(e)
					}
				} else if ownReview {
					return proofError(app.ErrUnavailable)
				}
				if !ownReview {
					if e := handler.Confirm(ctx, db, source, op, app.ReadReceipt, outcome); e != nil {
						if errors.Is(e, app.ErrDependencyPending) && !errors.Is(e, app.ErrSourceDenied) {
							return app.ErrUnavailable
						}
						return e
					}
				}
				if _, e := fresh(); e != nil {
					return e
				}
				result = ack
				return nil
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
		}
		// EMP-OFFL-012: organization state and plan decide before the owner.
		if s.config.AssessState != nil {
			declared, e := orgtime.ParseInstant(v.OccurredAt)
			if e != nil {
				return app.ErrUnavailable
			}
			decision, e := s.config.AssessState(ctx, tx, source, op, descriptor, declared)
			if e != nil {
				return proofError(e)
			}
			if decision.Validate() != nil {
				return app.ErrUnavailable
			}
			if decision.Restricts() {
				result, e = s.processState(ctx, tx, source, op, limits, descriptor, proof, handler, decision, declared, exists, fresh)
				return e
			}
		}
		if e := handler.Admit(ctx, db, source, op, app.Write); e != nil {
			return guardError(e)
		}
		if !exists {
			n, e := queries.ReserveOperation(ctx, q.ReserveOperationParams{OrgID: v.OrgID, OperationID: op.ID(), OwnerAccountID: v.OwnerAccountID, ApiOrigin: v.APIOrigin, MembershipID: v.MembershipID, EnrollmentID: v.EnrollmentID, OperationType: v.Type, OperationSchema: v.OperationSchema, EntityType: v.Entity.Type, EntityID: v.Entity.ID, PayloadDigest: v.PayloadDigest})
			if e != nil {
				return e
			}
			if n != 1 {
				return app.ErrUnavailable
			}
		}
		if len(v.DependsOn) > 0 {
			ids := make([]pgtype.UUID, len(v.DependsOn))
			for i, id := range v.DependsOn {
				if e := ids[i].Scan(id); e != nil {
					return app.ErrUnavailable
				}
			}
			ready, e := queries.ReadyDependencies(ctx, q.ReadyDependenciesParams{OrgID: v.OrgID, OperationIds: ids})
			if e != nil {
				return e
			}
			if ready != int64(len(ids)) {
				outcome := app.Outcome{Result: protocol.Retry, Code: "DEPENDENCY_PENDING"}
				if e := handler.Confirm(ctx, db, source, op, app.Write, outcome); e != nil {
					return guardError(e)
				}
				if _, e := fresh(); e != nil {
					return e
				}
				result, e = ackFor(op, outcome, time.Time{}, limits)
				return e
			}
		}
		outcome := app.Outcome{Result: protocol.Rejected, Code: "MALFORMED"}
		if op.SupportsSchema() {
			outcome, e = handler.Apply(ctx, db, source, op)
			if e != nil {
				return e
			}
		}
		if !slices.Contains(descriptor.Results(), outcome.Result) {
			return app.ErrUnavailable
		}
		// Validate shape without exposing or persisting this provisional time.
		if validation, e := ackFor(op, outcome, admittedAt, limits); e != nil || !validation.IsFinal() {
			return app.ErrUnavailable
		}
		var final protocol.Acknowledgement
		plan, bound, e := s.plan(source, op, descriptor, outcome.Result, proof)
		if e != nil {
			return e
		}
		replay, e := s.config.Audit.RecordChangeTx(ctx, tx, source.Scope, bound, func(ctx context.Context, tx pgx.Tx) error {
			for _, consumer := range plan.Consumers {
				if e := s.config.EventWriter.Enqueue(ctx, source.Scope, tx, event.Envelope{Version: event.Version, OrgID: v.OrgID, Consumer: consumer, Event: plan.Event}, bound.RequestHash); e != nil {
					return e
				}
			}
			if outcome.Result == protocol.AcceptedForReview {
				if nilPort(proof) {
					return proofError(app.ErrUnavailable)
				}
				if e := proof.CheckHeldTx(ctx, app.Borrow(db), source, op, outcome.Copy()); e != nil {
					return proofError(e)
				}
			}
			at, e := fresh()
			if e != nil {
				return e
			}
			skewWarnings, e := assessSkewTx(ctx, tx, v.OrgID, source.DeviceSentAt, at)
			if e != nil {
				return e
			}
			outcome = withSkewWarning(outcome, skewWarnings)
			final, e = ackFor(op, outcome, at, limits)
			if e != nil || !final.IsFinal() {
				return app.ErrUnavailable
			}
			snap := final.Snapshot()
			revision := pgtype.Int8{}
			if snap.EntityRevision != nil {
				revision = pgtype.Int8{Int64: *snap.EntityRevision, Valid: true}
			}
			if e := queries.InsertAcknowledgement(ctx, q.InsertAcknowledgementParams{OrgID: v.OrgID, OperationID: op.ID(), Result: snap.Result, Code: snap.Code, EntityRevision: revision, ReviewItemID: snap.ReviewItemID, ReceivedAt: pgtype.Timestamptz{Time: at, Valid: true}, Warnings: append([]string{}, snap.Warnings...), CanonicalAck: final.CanonicalBytes(), AuditHash: bound.RequestHash}); e != nil {
				return e
			}
			if outcome.EffectReady() {
				if snap.EntityRevision == nil {
					return app.ErrUnavailable
				}
				return queries.InsertEffect(ctx, q.InsertEffectParams{OrgID: v.OrgID, OperationID: op.ID(), EntityRevision: *snap.EntityRevision})
			}
			return nil
		})
		if e != nil {
			return e
		}
		if replay {
			return app.ErrUnavailable
		}
		if e := handler.Confirm(ctx, db, source, op, app.Write, outcome); e != nil {
			return guardError(e)
		}
		if _, e := fresh(); e != nil {
			return e
		}
		result = final.WithNewReceipt()
		return nil
	})
	if !errors.Is(e, app.ErrSourceDenied) && errors.Is(e, errPendingRollback) && ctx.Err() == nil {
		return ackFor(op, app.Outcome{Result: protocol.Retry, Code: "DEPENDENCY_PENDING"}, time.Time{}, limits)
	}

	if e != nil {
		if errors.Is(e, app.ErrSourceDenied) {
			return protocol.Acknowledgement{}, e
		}
		return protocol.Acknowledgement{}, app.ErrUnavailable
	}
	if ctx.Err() != nil {
		return protocol.Acknowledgement{}, app.ErrUnavailable
	}
	return result, nil
}

var _ app.Store = (*Store)(nil)
