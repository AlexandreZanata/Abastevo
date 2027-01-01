// Package adapters persists the beta operating journal inside the Empresas
// root lock. Neither a sale nor a draft may dispatch a tax document.
package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	productAction   = "fiscal.product.declared"
	reconcileAction = "fiscal.cash.reconciled"
	cashAction      = "fiscal.cash.recorded"
	scheduleAction  = "fiscal.schedule.recorded"
	entryAction     = "fiscal.entry.posted"
	draftAction     = "fiscal.draft.prepared"
	defaultAction   = "fiscal.establishment.default"
)

func Definitions() []audit.Definition {
	return append(ArchiveDefinitions(), []audit.Definition{
		{Action: productAction, TargetType: "fiscal.product"},
		{Action: "fiscal.client.granted", TargetType: "fiscal.client"},
		{Action: "fiscal.client.revoked", TargetType: "fiscal.client"},
		{Action: "fiscal.checkout.started", TargetType: "fiscal.checkout"},
		{Action: entryAction, TargetType: "fiscal.entry"},
		{Action: cashAction, TargetType: "fiscal.cash"},
		{Action: reconcileAction, TargetType: "fiscal.cash"},
		{Action: scheduleAction, TargetType: "fiscal.schedule"},
		{Action: draftAction, TargetType: "fiscal.draft"},
		{Action: defaultAction, TargetType: "fiscal.establishment"},
		{Action: partyAction, TargetType: "fiscal.party"},
		{Action: partyEraseAction, TargetType: "fiscal.party"},
		{Action: partyChoiceAction, TargetType: "fiscal.draft"},
	}...)
}

type Store struct {
	statementMAC func(org, reference string) string
	admitted     *admission
	Pool         *pgxpool.Pool
	Authority    app.Authority
	Audit        app.Audit
	Billing      app.Billing
	BetaWrites   bool
	Periods      review.PeriodGate
	Reads        *ReadSlots
}

var _ app.Workspace = Store{}

// transaction needs the role for the whole company. See located for the rest.
func (s Store) transaction(ctx context.Context, p app.Principal, policy access.Policy, work func(pgx.Tx) error) error {
	return s.open(ctx, p, policy, func(tx pgx.Tx) error { return s.Authority.CheckFiscalTx(ctx, tx, p, policy) }, work)
}

func (s Store) open(ctx context.Context, p app.Principal, policy access.Policy, prove, work func(pgx.Tx) error) error {
	if s.admitted != nil {
		return s.admitted.once(p, policy, work)
	}
	if s.Authority == nil || s.Audit == nil || s.Pool == nil || p.Scope.Validate() != nil || !s.known(p) || !audit.ValidID(p.Member) {
		return app.ErrUnavailable
	}
	return database.WithOrgTx(ctx, s.Pool, p.Scope, func(tx pgx.Tx) error {
		if err := prove(tx); err != nil {
			return err
		}
		return work(tx)
	})
}

func (s Store) known(p app.Principal) bool {
	if process, ok := s.Authority.(app.ProcessAuthority); ok {
		return process.AdmitsProcess(p.Actor)
	}
	return p.Actor.Validate() == nil
}

func (s Store) status(ctx context.Context, tx pgx.Tx, p app.Principal) (app.Status, error) {
	if s.admitted != nil {
		return s.admitted.status, nil
	}
	if s.Billing == nil {
		return app.Status{State: "DISABLED", CanWrite: s.BetaWrites || orgapi.InPilot(ctx)}, nil
	}
	return s.Billing.StatusTx(ctx, tx, p.Scope)
}

func (s Store) change(ctx context.Context, p app.Principal, id, action string, value any, run func(*db.Queries, pgx.Tx, site.Directory) error) (bool, error) {
	return s.changeWithEntries(ctx, p, id, action, value, nil, run)
}

func (s Store) changeWithEntries(ctx context.Context, p app.Principal, id, action string, value any, entries []string, run func(*db.Queries, pgx.Tx, site.Directory) error) (bool, error) {
	if !audit.ValidID(id) {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	versions, compat := value.(statementBinding)
	if compat {
		value = versions.current
	}
	binding := []any{1, org, p.Member, action, value}
	if s.admitted != nil {
		binding = append(binding, "fiscal.client.v1", s.admitted.clientID)
		s.admitted.operation = id
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return false, app.ErrUnavailable
	}
	digest := sha256.Sum256(raw)
	policy := app.Policy(true)
	target := "fiscal.entry"
	begin := s.located
	if action == productAction || action == partyAction || action == partyChoiceAction {
		// Product and party records serve every establishment. Check the
		// company role even when recovering a receipt (B-BR-FIS-232).
		begin = func(ctx context.Context, p app.Principal, policy access.Policy, work func(pgx.Tx, site.Directory) error) error {
			return s.transaction(ctx, p, policy, func(tx pgx.Tx) error { return work(tx, site.Directory{}) })
		}
	}
	if action == productAction {
		target = "fiscal.product"
	} else if action == defaultAction {
		target = "fiscal.establishment"
	} else if action == partyAction {
		target = "fiscal.party"
	} else if action == draftAction || action == partyChoiceAction {
		target = "fiscal.draft"
	} else if action == cashAction || action == reconcileAction {
		policy, target = app.CashPolicy(true), "fiscal.cash"
	} else if action == scheduleAction {
		policy, target = app.CashPolicy(true), "fiscal.schedule"
	}
	event := audit.Event{OperationID: id, ActorID: p.Actor.AccountID, Action: action, TargetID: id, TargetType: target, RequestHash: hex.EncodeToString(digest[:])}
	var replay bool
	err = begin(ctx, p, policy, func(tx pgx.Tx, dir site.Directory) error {
		var e error
		replay, e = s.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			// Only a new operation reaches this callback. An exact
			// recovery or a conflicting identity was resolved by audit.
			if s.admitted != nil && s.admitted.exhausted {
				return app.ErrQuota
			}
			state, err := s.status(ctx, tx, p)
			if err != nil {
				return err
			}
			if !state.CanWrite {
				return access.ErrEntitlementRequired
			}
			return run(db.New(tx), tx, dir)
		})
		if compat && errors.Is(e, audit.ErrReused) {
			// Recheck the same immutable event in the same transaction.
			// The old receipt format may never authorize a new write.
			binding[4] = versions.legacy
			old, err := json.Marshal(binding)
			if err != nil {
				return app.ErrUnavailable
			}
			h := sha256.Sum256(old)
			event.RequestHash = hex.EncodeToString(h[:])
			replay, e = s.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(context.Context, pgx.Tx) error { return audit.ErrReused })
		}
		if e == nil && replay {
			if err := s.authorizeReceipt(ctx, tx, p, dir, id, action, entries); err != nil {
				replay = false
				return err
			}
		}
		return e
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && (pg.TableName == "org_fiscal_orders" || pg.TableName == "org_fiscal_entries" || pg.TableName == "org_fiscal_drafts" || pg.TableName == "org_fiscal_cash" || pg.TableName == "org_fiscal_schedules" || pg.TableName == "org_fiscal_products" || pg.TableName == "org_fiscal_default_establishments") {
		return false, app.ErrConflict
	}
	if s.admitted != nil {
		s.admitted.replayed = replay
	}
	return replay, err
}

// original finds an earlier posting inside the reach of the caller. One of
// another establishment answers the same as one that does not exist.
func original(ctx context.Context, q *db.Queries, dir site.Directory, org, id string) (db.FiscalOriginalRow, error) {
	row, err := q.FiscalOriginal(ctx, db.FiscalOriginalParams{OrgID: org, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && dir.Record(row.EstablishmentID, "") != nil {
		return db.FiscalOriginalRow{}, app.ErrMissing
	}
	if err == nil && row.Corrected {
		return row, app.ErrConflict
	}
	return row, err
}

// writableDay applies the period gate to the declared day of the fact, or to
// today without one. The zone always comes from the organization.
func (s Store) writableDay(ctx context.Context, q *db.Queries, tx pgx.Tx, p app.Principal, occurred string) (pgtype.Timestamptz, review.PeriodFact, error) {
	at, period, err := s.postingTime(ctx, q, tx, p)
	if err != nil {
		return at, period, err
	}
	if occurred != "" {
		if err := app.CheckOccurrence(occurred, "", period.Day); err != nil {
			return at, period, err
		}
		zone, source := period.Zone, period.ZoneSource
		period, err = s.Periods.StateForDayTx(ctx, tx, p.Scope, occurred)
		if err != nil || period.Validate() != nil || period.Day != occurred {
			return at, review.PeriodFact{}, app.ErrUnavailable
		}
		period.Zone, period.ZoneSource = zone, source
	}
	if !period.Writable() {
		return at, period, app.ErrPeriodLocked
	}
	return at, period, nil
}

// afterSource refuses a declared day before the record it depends on.
func afterSource(occurred, source string) error {
	if occurred == "" {
		return nil
	}
	return app.CheckOccurrence(occurred, source, occurred)
}

func originalPosting(r db.FiscalOriginalRow) ledger.Posting {
	return withAcquired(ledger.Posting{Kind: ledger.Kind(r.Kind), Before: ledger.Balance{QuantityMilli: r.QuantityBefore, ValueCentavos: r.ValueBefore},
		After: ledger.Balance{QuantityMilli: r.QuantityAfter, ValueCentavos: r.ValueAfter}, QuantityDeltaMilli: r.QuantityAfter - r.QuantityBefore,
		ValueDeltaCentavos: r.ValueAfter - r.ValueBefore, RevenueCentavos: r.Revenue, CostCentavos: r.Cost, ExpenseCentavos: r.Expense, AdjustmentCentavos: r.Adjustment, OpeningCentavos: r.Opening},
		r.CorrectsID, r.AcquiredQuantity, r.AcquiredValue)
}

// The journal stores the purchase state after each correction. The state
// before it follows from the declared difference in the same row.
func withAcquired(p ledger.Posting, correctsID string, quantity, value int64) ledger.Posting {
	if correctsID != "" {
		p.AcquiredAfter = ledger.Balance{QuantityMilli: quantity, ValueCentavos: value}
		p.AcquiredBefore = ledger.Balance{QuantityMilli: quantity - p.QuantityDeltaMilli, ValueCentavos: value - p.ValueDeltaCentavos + p.AdjustmentCentavos}
		if p.Kind == ledger.CustomerReturn {
			p.AcquiredBefore = ledger.Balance{QuantityMilli: quantity + p.QuantityDeltaMilli, ValueCentavos: value - p.RevenueCentavos}
		}
	}
	return p
}

// postingTime freezes the calendar attribution checked by the period gate.
// An organization time zone change must not reclassify older journal rows.
func (s Store) postingTime(ctx context.Context, q *db.Queries, tx pgx.Tx, p app.Principal) (pgtype.Timestamptz, review.PeriodFact, error) {
	if s.Periods == nil {
		return pgtype.Timestamptz{}, review.PeriodFact{}, app.ErrUnavailable
	}
	mark, err := q.FiscalWatermark(ctx, p.Scope.OrgID().String())
	at := mark.AtTime
	if err != nil || !at.Valid || !mark.LastPost.Valid || !at.Time.After(mark.LastPost.Time) {
		return at, review.PeriodFact{}, app.ErrUnavailable
	}
	period, err := s.Periods.StateForOccurrenceTx(ctx, tx, p.Scope, at.Time, "")
	if err != nil || period.Validate() != nil || period.Zone == "" {
		return at, review.PeriodFact{}, app.ErrUnavailable
	}
	return at, period, nil
}

// panelCash checks the finance grant for a panel-only opening balance
// or a commercial sale with immediate payments at this establishment.
func (s Store) panelCash(ctx context.Context, tx pgx.Tx, p app.Principal, key string) error {
	if s.admitted != nil {
		return app.ErrMissing
	}
	reach, err := s.Authority.FiscalReachTx(ctx, tx, p, app.CashPolicy(true))
	if errors.Is(err, permissions.ErrPermissionDenied) {
		return app.ErrCashDenied
	}
	if err != nil {
		return err
	}
	dir, _, err := s.directory(ctx, tx, p.Scope, reach)
	if err != nil {
		return err
	}
	if dir.Record(key, "") != nil {
		return app.ErrCashDenied
	}
	return nil
}

// original has already checked the sale against the ledger grant. The
// separate preparation right must cover the same establishment (B-BR-FIS-250).
func (s Store) mayPrepare(ctx context.Context, tx pgx.Tx, p app.Principal, key string) error {
	policy := app.DocumentPolicy(app.PrepareDocument)
	if s.admitted != nil {
		// The signed client's grant limits the sale. Its owner must still
		// have the direct company-wide right, without a browser session.
		return s.Authority.CheckMandateTx(ctx, tx, p.Scope, p.Actor.AccountID, p.Member, policy)
	}
	reach, err := s.Authority.FiscalReachTx(ctx, tx, p, policy)
	if errors.Is(err, permissions.ErrPermissionDenied) {
		return app.ErrDocumentDenied
	}
	if err != nil {
		return err
	}
	dir, _, err := s.directory(ctx, tx, p.Scope, reach)
	if err != nil {
		return err
	}
	if dir.Record(key, "") != nil {
		return app.ErrDocumentDenied
	}
	return nil
}

func (s Store) PrepareDraft(ctx context.Context, p app.Principal, id string, in app.Prepare) (bool, error) {
	if !in.Valid() {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	return s.changeWithEntries(ctx, p, id, draftAction, in, []string{in.SaleID}, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		r, err := original(ctx, q, dir, org, in.SaleID)
		if err != nil {
			return err
		}
		if r.Returned || r.InOrder {
			return app.ErrConflict
		}
		if err := s.mayPrepare(ctx, tx, p, r.EstablishmentID); err != nil {
			return err
		}
		if (in.Model == "NFSE" && ledger.Kind(r.Kind) != ledger.Service) || (in.Model != "NFSE" && ledger.Kind(r.Kind) != ledger.Sale) {
			return app.ErrInvalid
		}
		if in.ReplacesID != "" {
			current, err := q.FiscalDraftCurrent(ctx, db.FiscalDraftCurrentParams{OrgID: org, SaleID: in.SaleID})
			if errors.Is(err, pgx.ErrNoRows) {
				return app.ErrMissing
			}
			if err != nil {
				return err
			}
			if current.Reserved {
				return app.ErrDraftReserved
			}
			if current.OperationID != in.ReplacesID || current.Model == in.Model {
				return app.ErrConflict
			}
		}
		at, period, err := s.postingTime(ctx, q, tx, p)
		if err != nil {
			return err
		}
		return q.FiscalDraft(ctx, db.FiscalDraftParams{OrgID: org, ReplacesID: in.ReplacesID, OperationID: id, Member: p.Member, SaleID: in.SaleID, Model: in.Model,
			RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone})
	})
}

func (s Store) Read(ctx context.Context, p app.Principal, establishment string, position app.Position) (app.Overview, error) {
	out := app.Overview{Items: []app.Item{}, Entries: []app.Entry{}, Drafts: []app.Draft{}}
	if !app.ValidEstablishment(establishment, false) {
		return app.Overview{}, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	err := s.journal(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		place, err := dir.Select(establishment)
		if err != nil {
			return err
		}
		var state app.Status
		if s.admitted == nil && s.Billing != nil {
			state, err = s.Billing.OverviewTx(ctx, tx, p)
		} else {
			state, err = s.status(ctx, tx, p)
		}
		if err != nil {
			return err
		}
		out.Billing = state
		if position.AsOf.IsZero() {
			mark, err := q.FiscalWatermark(ctx, org)
			if err != nil || !mark.LastPost.Valid {
				return app.ErrUnavailable
			}
			position.AsOf = mark.LastPost.Time.UTC()
			position.BeforeEntry, position.BeforeDraft = position.AsOf.Add(time.Microsecond), position.AsOf.Add(time.Microsecond)
			const zeroID = "00000000-0000-0000-0000-000000000000"
			position.EntryID, position.DraftID = zeroID, zeroID
		}
		asOf := pgtype.Timestamptz{Time: position.AsOf, Valid: true}
		var items []db.FiscalItemsRow
		var entries []db.FiscalRecentRow
		var drafts []db.FiscalDraftsRow
		if !position.ItemsDone {
			items, err = q.FiscalItems(ctx, db.FiscalItemsParams{OrgID: org, EstablishmentID: place, AsOf: asOf, AfterSku: position.SKU})
			if err != nil {
				return err
			}
		}
		if !position.EntriesDone {
			entries, err = q.FiscalRecent(ctx, db.FiscalRecentParams{OrgID: org, EstablishmentID: place, AsOf: asOf, BeforeAt: pgtype.Timestamptz{Time: position.BeforeEntry, Valid: true}, BeforeID: position.EntryID})
			if err != nil {
				return err
			}
		}
		if !position.DraftsDone {
			drafts, err = q.FiscalDrafts(ctx, db.FiscalDraftsParams{OrgID: org, EstablishmentID: place, AsOf: asOf, BeforeAt: pgtype.Timestamptz{Time: position.BeforeDraft, Valid: true}, BeforeID: position.DraftID})
			if err != nil {
				return err
			}
		}
		const limit = 100
		position.ItemsDone, position.EntriesDone, position.DraftsDone = len(items) <= limit, len(entries) <= limit, len(drafts) <= limit
		if !position.ItemsDone {
			position.SKU = items[limit-1].Sku
		}
		if !position.EntriesDone {
			row := entries[limit-1]
			position.EntryID, position.BeforeEntry = row.OperationID, row.RecordedAt.Time.UTC()
		}
		if !position.DraftsDone {
			row := drafts[limit-1]
			position.DraftID, position.BeforeDraft = row.OperationID, row.RecordedAt.Time.UTC()
		}
		out.Next = position
		out.More = len(items) > limit || len(entries) > limit || len(drafts) > limit
		for _, r := range items[:min(limit, len(items))] {
			out.Items = append(out.Items, app.Item{Revision: r.SequenceNo, SKU: r.Sku, Unit: r.Unit, Quantity: r.QuantityAfter, Value: r.ValueAfter})
		}
		for _, r := range entries[:min(limit, len(entries))] {
			entry := app.Entry{ID: r.OperationID, DocumentID: r.DocumentID, LineNumber: r.LineNumber, ExpenseCategory: r.ExpenseCategory, SKU: r.Sku, Unit: r.Unit, Kind: ledger.Kind(r.Kind), Quantity: r.QuantityAfter - r.QuantityBefore, Value: r.ValueAfter - r.ValueBefore, Revenue: r.Revenue, Cost: r.Cost, Expense: r.Expense, Adjustment: r.Adjustment, Opening: r.Opening, OccurredOn: r.OccurredOn, At: r.RecordedAt.Time.UTC(), OriginalID: r.OriginalID, TransferID: r.TransferID, Corrected: r.Corrected, Returned: r.Returned, DraftModel: r.DraftModel, CorrectsID: r.CorrectsID}
			if r.Adjusted {
				entry.AcquiredQuantity, entry.AcquiredValue = &r.AcquiredQuantity, &r.AcquiredValue
			}
			out.Entries = append(out.Entries, entry)
		}
		for _, r := range drafts[:min(limit, len(drafts))] {
			out.Drafts = append(out.Drafts, app.Draft{ID: r.OperationID, DocumentID: r.DocumentID, Prepare: app.Prepare{SaleID: r.SaleID, Model: r.Model}, At: r.RecordedAt.Time.UTC()})
		}
		return nil
	})
	if err != nil {
		return app.Overview{}, err
	}
	return out, nil
}

func (s Store) Checkout(ctx context.Context, p app.Principal, id, plan string) (string, error) {
	if !audit.ValidID(id) || (plan != "STARTER" && plan != "BUSINESS" && plan != "SCALE") {
		return "", app.ErrInvalid
	}
	var result string
	err := s.transaction(ctx, p, billing.SelectVehiclesPolicy(), func(tx pgx.Tx) error {
		if s.Billing == nil {
			return app.ErrUnavailable
		}
		hash := sha256.Sum256([]byte("fiscal.checkout.v1:" + p.Scope.OrgID().String() + ":" + p.Member + ":" + plan))
		event := audit.Event{OperationID: id, ActorID: p.Actor.AccountID, Action: "fiscal.checkout.started", TargetType: "fiscal.checkout", TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
		replayed, err := s.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			result, err = s.Billing.CheckoutTx(ctx, tx, p, id, plan, false)
			return err
		})
		if err == nil && replayed {
			result, err = s.Billing.CheckoutTx(ctx, tx, p, id, plan, true)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return result, nil
}

func (s Store) Report(ctx context.Context, p app.Principal, in app.ReportQuery) (app.Report, error) {
	month := in.Month
	t, err := time.Parse("2006-01", month)
	if err != nil || t.Year() < 2000 || t.Year() > 2099 {
		return app.Report{}, app.ErrInvalid
	}
	if !app.ValidEstablishment(in.EstablishmentID, true) {
		return app.Report{}, app.ErrInvalid
	}
	var row db.FiscalReportRow
	err = s.journal(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		of, e := choose(dir, in.EstablishmentID)
		if e != nil {
			return e
		}
		row, e = db.New(tx).FiscalReport(ctx, db.FiscalReportParams{Every: of.every, EstablishmentID: of.key, IncludeExpenses: in.IncludeExpenses, OrgID: p.Scope.OrgID().String(), MonthStart: pgtype.Date{Time: t, Valid: true}})
		return e
	})
	if err != nil {
		return app.Report{}, err
	}
	out := app.Report{Month: month, Revenue: row.Revenue, Cost: row.Cost, Expense: row.Expense, Adjustment: row.Adjustment, Result: row.Result, Entries: row.Entries, Sales: row.Sales, OpenDrafts: row.OpenDrafts}
	if in.IncludeExpenses {
		if json.Unmarshal([]byte(row.ExpenseBreakdown), &out.ExpenseBreakdown) != nil || !out.ExpensesReconcile() {
			return app.Report{}, app.ErrUnavailable
		}
	}
	return out, nil
}
