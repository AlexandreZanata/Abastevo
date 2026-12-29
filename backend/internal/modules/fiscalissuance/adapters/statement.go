package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

// Resolve up to twenty statement lines with two bounded queries, regardless
// of the month in which the original obligations were recorded. Ordering is
// reconstructed from the request, never the database response.
func resolveStatement(ctx context.Context, q *db.Queries, org string, at time.Time, lines []app.StatementLine, digests []string) (app.StatementReview, []cash.Observation, error) {
	empty := app.StatementReview{}
	rows, err := q.FiscalStatementCandidates(ctx, db.FiscalStatementCandidatesParams{OrgID: org, AsOf: cashAt(at), Digests: digests})
	if err != nil {
		return empty, nil, err
	}
	byDigest := make(map[string]db.FiscalStatementCandidatesRow, len(rows))
	entries := make([]string, 0, len(rows))
	for _, r := range rows {
		// A divided transaction needs one check per account, so leave it for review.
		if r.StatementCentavos != r.AmountCentavos {
			continue
		}
		if _, exists := byDigest[r.ReferenceDigest]; exists {
			return empty, nil, app.ErrUnavailable
		}
		byDigest[r.ReferenceDigest] = r
		entries = append(entries, r.EntryID)
	}
	accounts := make(map[string]db.FiscalCashAccountsRow, len(entries))
	if len(entries) > 0 {
		sources, err := q.FiscalCashAccounts(ctx, db.FiscalCashAccountsParams{OrgID: org, EntryIds: entries, AsOf: cashAt(at), BeforeAt: cashAt(at.Add(time.Microsecond)), BeforeID: zeroUUID})
		if err != nil {
			return empty, nil, err
		}
		for _, r := range sources {
			accounts[r.EntryID] = r
		}
	}
	report := app.StatementReview{Items: make([]app.StatementResult, len(lines))}
	facts := make([]cash.Observation, len(lines))
	for i, line := range lines {
		report.Items[i].Status = "UNRESOLVED"
		r, ok := byDigest[digests[i]]
		if !ok || r.AmountCentavos != line.Amount || r.Direction != line.Direction {
			continue
		}
		source, ok := accounts[r.EntryID]
		if !ok || !r.RecordedAt.Valid {
			return empty, nil, app.ErrUnavailable
		}
		item, err := cashItem(source)
		if err != nil {
			return empty, nil, err
		}
		original := cash.Event{Kind: r.Kind, Amount: r.AmountCentavos, Total: r.StatementCentavos, Method: r.Method, Direction: r.Direction, Digest: r.ReferenceDigest}
		cmd := cash.Command{Kind: "MATCH", Amount: line.Amount, Direction: line.Direction, Digest: digests[i], Revision: item.Revision, Original: &original}
		account := cashAccount(source)
		if _, err := cash.Apply(account, cmd); err != nil {
			return empty, nil, app.ErrUnavailable
		}
		facts[i] = cash.Observation{EntryID: r.EntryID, OriginalID: r.OperationID, Account: account, Command: cmd}
		event := app.CashEvent{ID: r.OperationID, Kind: r.Kind, Amount: r.AmountCentavos, Direction: r.Direction, Method: r.Method, At: r.RecordedAt.Time.UTC()}
		report.Items[i] = app.StatementResult{Status: "READY", Item: &item, Event: &event}
	}
	return report, facts, nil
}

func statementDigests(org string, lines []app.StatementLine) []string {
	digests := make([]string, len(lines))
	for i, line := range lines {
		digests[i] = statementDigest(org, line.Reference)
	}
	return digests
}

func (s Store) CompareStatement(ctx context.Context, p app.Principal, lines []app.StatementLine) (app.StatementReview, error) {
	if s.admitted != nil || !app.ValidStatement(lines, false) {
		return app.StatementReview{}, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	var report app.StatementReview
	err := s.transaction(ctx, p, app.CashPolicy(false), func(tx pgx.Tx) error {
		q := db.New(tx)
		pos, err := cashSnapshot(ctx, q, org, app.CashPosition{})
		if err != nil {
			return err
		}
		report, _, err = resolveStatement(ctx, q, org, pos.AsOf, lines, statementDigests(org, lines))
		return err
	})
	if err != nil {
		return app.StatementReview{}, err
	}
	return report, nil
}

// Reserve the batch receipt before checking current state. A committed replay
// remains identifiable even though all original payments are now matched.
func (s Store) ReconcileStatement(ctx context.Context, p app.Principal, id string, lines []app.StatementLine) (bool, error) {
	if s.admitted != nil || !app.ValidStatement(lines, true) {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	digests := statementDigests(org, lines)
	binding := make([][]any, len(lines))
	for i, line := range lines {
		binding[i] = []any{line.EntryID, line.OriginalID, line.Revision, line.Amount, line.Direction, digests[i]}
	}
	return s.change(ctx, p, id, reconcileAction, binding, func(q *db.Queries, tx pgx.Tx) error {
		at, period, err := s.postingTime(ctx, q, tx, p)
		if err != nil {
			return err
		}
		if !period.Writable() {
			return app.ErrPeriodLocked
		}
		_, facts, err := resolveStatement(ctx, q, org, at.Time, lines, digests)
		if err != nil {
			return err
		}
		for i, line := range lines {
			if facts[i].EntryID != line.EntryID || facts[i].OriginalID != line.OriginalID {
				return app.ErrConflict
			}
			facts[i].Command.Revision = line.Revision
		}
		plan, err := cash.PlanMatches(facts)
		if err != nil {
			return err
		}
		for i, post := range plan {
			// Child audit targets point back to the parent operation. Child IDs
			// are internal, minted only on the first execution of the entire batch.
			child, err := jobs.NewUUIDv4()
			if err != nil {
				return app.ErrUnavailable
			}
			raw, err := json.Marshal([]any{"fiscal.statement.match.v1", org, p.Member, id, i, binding[i], post.Revision})
			if err != nil {
				return app.ErrUnavailable
			}
			hash := sha256.Sum256(raw)
			receipt := audit.Event{OperationID: child, Action: cashAction, ActorID: p.Actor.AccountID, TargetType: "fiscal.cash", TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
			replay, err := s.Audit.RecordChangeTx(ctx, tx, p.Scope, receipt, func(ctx context.Context, tx pgx.Tx) error {
				return db.New(tx).FiscalCashRecord(ctx, db.FiscalCashRecordParams{
					OrgID: org, EntryID: facts[i].EntryID, OperationID: child, Member: p.Member, SourceRevision: post.Revision,
					Kind: post.Event.Kind, OriginalID: facts[i].OriginalID, AmountCentavos: post.Event.Amount, Direction: post.Event.Direction, Method: post.Event.Method,
					RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone, ReferenceUse: 1,
				})
			})
			if err != nil {
				return err
			}
			if replay {
				return app.ErrConflict
			}
		}
		return nil
	})
}
