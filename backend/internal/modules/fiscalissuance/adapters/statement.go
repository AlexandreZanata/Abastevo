package adapters

import (
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

// Resolve up to twenty statement lines with two bounded queries, regardless
// of the month in which the original obligations were recorded. Ordering is
// reconstructed from the request, never the database response. A payment of an
// establishment that admit refuses stays unresolved, like an unknown one.
func resolveStatement(ctx context.Context, q *db.Queries, admit func(string) bool, org string, at time.Time, lines []app.StatementLine, refs []statementReference) (app.StatementReview, []cash.Observation, error) {
	empty := app.StatementReview{}
	digests := make([]string, 0, 2*len(refs))
	for _, r := range refs {
		digests = append(digests, r.current, r.legacy)
	}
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
		sources, err := q.FiscalCashAccounts(ctx, db.FiscalCashAccountsParams{OrgID: org, EntryIds: entries, EstablishmentID: site.Default, AsOf: cashAt(at), BeforeAt: cashAt(at.Add(time.Microsecond)), BeforeID: zeroUUID})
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
		r, ok := byDigest[refs[i].current]
		if prior, legacy := byDigest[refs[i].legacy]; legacy {
			if ok {
				return empty, nil, app.ErrUnavailable
			}
			r, ok = prior, true
		}
		if !ok || r.AmountCentavos != line.Amount || r.Direction != line.Direction {
			continue
		}
		source, ok := accounts[r.EntryID]
		if !ok || !r.RecordedAt.Valid {
			return empty, nil, app.ErrUnavailable
		}
		if !admit(source.EstablishmentID) {
			continue
		}
		item, err := cashItem(source)
		if err != nil {
			return empty, nil, err
		}
		original := cash.Event{Components: cash.Components{Principal: r.PrincipalCentavos, Interest: r.InterestCentavos, Discount: r.DiscountCentavos, Fee: r.FeeCentavos, Reason: r.WriteOffReason}, Kind: r.Kind, Amount: r.AmountCentavos, Total: r.StatementCentavos, Method: r.Method, Direction: r.Direction, Digest: r.ReferenceDigest}
		cmd := cash.Command{Kind: "MATCH", Amount: line.Amount, Direction: line.Direction, Digest: r.ReferenceDigest, Revision: item.Revision, Original: &original}
		account := cashAccount(source)
		if _, err := cash.Apply(account, cmd); err != nil {
			return empty, nil, app.ErrUnavailable
		}
		facts[i] = cash.Observation{EntryID: r.EntryID, OriginalID: r.OperationID, Account: account, Command: cmd}
		event := app.CashEvent{Components: componentView(r.PrincipalCentavos, r.InterestCentavos, r.DiscountCentavos, r.FeeCentavos, r.WriteOffReason), ID: r.OperationID, Kind: r.Kind, Amount: r.AmountCentavos, Direction: r.Direction, Method: r.Method, At: r.RecordedAt.Time.UTC()}
		report.Items[i] = app.StatementResult{Status: "READY", Item: &item, Event: &event}
	}
	return report, facts, nil
}

func (s Store) statementReferences(org string, lines []app.StatementLine) ([]statementReference, error) {
	refs := make([]statementReference, len(lines))
	for i, line := range lines {
		ref, err := s.statementDigests(org, line.Reference)
		if err != nil {
			return nil, err
		}
		refs[i] = ref
	}
	return refs, nil
}

func (s Store) CompareStatement(ctx context.Context, p app.Principal, establishment string, lines []app.StatementLine) (app.StatementReview, error) {
	if s.admitted != nil || !app.ValidStatement(lines, false) || !app.ValidEstablishment(establishment, true) {
		return app.StatementReview{}, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	refs, err := s.statementReferences(org, lines)
	if err != nil {
		return app.StatementReview{}, err
	}
	var report app.StatementReview
	err = s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		of, err := choose(dir, establishment)
		if err != nil {
			return err
		}
		pos, err := cashSnapshot(ctx, q, org, app.CashPosition{})
		if err != nil {
			return err
		}
		report, _, err = resolveStatement(ctx, q, func(place string) bool { return of.every || place == of.key }, org, pos.AsOf, lines, refs)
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
	refs, err := s.statementReferences(org, lines)
	if err != nil {
		return false, err
	}
	legacy := make([][]any, len(lines))
	binding := make([][]any, len(lines))
	entries := make([]string, len(lines))
	for i, line := range lines {
		entries[i] = line.EntryID
		binding[i] = []any{line.EntryID, line.OriginalID, line.Revision, line.Amount, line.Direction, refs[i].current}
		legacy[i] = []any{line.EntryID, line.OriginalID, line.Revision, line.Amount, line.Direction, refs[i].legacy}
	}
	return s.changeWithEntries(ctx, p, id, reconcileAction, statementBinding{current: binding, legacy: legacy}, entries, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		at, period, err := s.postingTime(ctx, q, tx, p)
		if err != nil {
			return err
		}
		if !period.Writable() {
			return app.ErrPeriodLocked
		}
		_, facts, err := resolveStatement(ctx, q, func(place string) bool { return dir.Record(place, "") == nil }, org, at.Time, lines, refs)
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
			err := s.child(ctx, tx, p, id, cashAction, "fiscal.cash", []any{"fiscal.statement.match.v1", org, p.Member, id, i, binding[i], post.Revision},
				func(q *db.Queries, child string) error {
					return q.FiscalCashRecord(ctx, db.FiscalCashRecordParams{
						OrgID: org, EntryID: facts[i].EntryID, OperationID: child, Member: p.Member, SourceRevision: post.Revision,
						Kind: post.Event.Kind, OriginalID: facts[i].OriginalID, AmountCentavos: post.Event.Amount, Direction: post.Event.Direction, Method: post.Event.Method,
						RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone, ReferenceUse: 1,
					})
				})
			if err != nil {
				return err
			}
		}
		return nil
	})
}
