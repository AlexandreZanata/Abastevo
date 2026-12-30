package adapters

import (
	"context"
	"errors"
	"slices"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/schedule"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// owed is the amount a plan must add up to. A corrected purchase owes its
// adjusted value, and an older plan stops applying (B-BR-FIS-131).
func owed(row db.FiscalCashAccountsRow) int64 {
	if row.Adjustments > 0 {
		return row.CurrentFace
	}
	return row.Face
}

func latestTerms(ctx context.Context, q *db.Queries, org string, row db.FiscalCashAccountsRow, at pgtype.Timestamptz) (int64, []schedule.Line, error) {
	data, err := q.FiscalLatestSchedule(ctx, db.FiscalLatestScheduleParams{OrgID: org, EntryID: row.EntryID, AsOf: at})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, []schedule.Line{}, nil
	}
	if err != nil {
		return 0, nil, err
	}
	if row.Adjustments > 0 && (data.FaceCentavos != owed(row) || !row.Corrected && row.Paid > owed(row)) {
		return data.ScheduleRevision, []schedule.Line{}, nil
	}
	if data.FaceCentavos != owed(row) || len(data.DueDates) != len(data.Amounts) {
		return 0, nil, app.ErrUnavailable
	}
	lines := make([]schedule.Line, len(data.Amounts))
	for i, n := range data.Amounts {
		lines[i] = schedule.Line{DueDate: data.DueDates[i].Time.Format(time.DateOnly), Amount: n}
	}
	return data.ScheduleRevision, lines, nil
}

func (s Store) Terms(ctx context.Context, p app.Principal, entryID string) (app.Terms, error) {
	if !audit.ValidID(entryID) {
		return app.Terms{}, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	var out app.Terms
	err := s.located(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		snap, e := cashSnapshot(ctx, q, org, app.CashPosition{})
		if e != nil {
			return e
		}
		source, e := cashSource(ctx, q, dir, org, entryID, snap.AsOf)
		if e != nil {
			return e
		}
		if out.Item, e = cashItem(source); e != nil {
			return e
		}
		if out.Today, e = q.FiscalToday(ctx, org); e != nil {
			return e
		}
		rev, lines, e := latestTerms(ctx, q, org, source, cashAt(snap.AsOf))
		if e != nil {
			return e
		}
		out.Revision = rev
		if len(lines) == 0 {
			// Nothing is planned, including on a purchase corrected to zero.
			out.Installments = []schedule.Installment{}
			return nil
		}
		out.Installments, e = schedule.Allocate(owed(source), min(source.Paid, owed(source)), source.Corrected, out.Today, lines)
		if e != nil {
			return app.ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return app.Terms{}, err
	}
	return out, nil
}

func (s Store) RecordSchedule(ctx context.Context, p app.Principal, id string, revision int64, in app.ScheduleInput) (bool, error) {
	if !audit.ValidID(in.EntryID) || revision < 1 || revision >= afterLastRevision || in.RevisionOfTerms < 0 || in.RevisionOfTerms >= afterLastRevision || in.Installments == nil || len(in.Installments) > 60 {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	return s.changeWithEntries(ctx, p, id, scheduleAction, []any{revision, in}, []string{in.EntryID}, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		at, period, err := s.postingTime(ctx, q, tx, p)
		if err != nil {
			return err
		}
		if !period.Writable() {
			return app.ErrPeriodLocked
		}
		source, err := cashSource(ctx, q, dir, org, in.EntryID, at.Time)
		if err != nil {
			return err
		}
		state, err := cashAccount(source).Position()
		if err != nil {
			return err
		}
		if source.Revision != revision || (state.State != "OPEN" && state.State != "PARTIAL") {
			return app.ErrConflict
		}
		if schedule.Validate(owed(source), in.Installments) != nil {
			return app.ErrInvalid
		}
		rev, lines, err := latestTerms(ctx, q, org, source, at)
		if err != nil {
			return err
		}
		if rev != in.RevisionOfTerms || rev >= afterLastRevision-1 || slices.Equal(lines, in.Installments) {
			return app.ErrConflict
		}
		n := len(in.Installments)
		params := db.FiscalScheduleRecordParams{OrgID: org, EntryID: in.EntryID, OperationID: id, Member: p.Member, SourceRevision: revision, ScheduleRevision: rev + 1,
			FaceCentavos: owed(source), DueDates: make([]pgtype.Date, n), Amounts: make([]int64, n), Cumulative: make([]int64, n),
			RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone}
		var total int64
		for i, line := range in.Installments {
			day, _ := time.Parse(time.DateOnly, line.DueDate) // Already validated by the domain.
			total += line.Amount
			params.DueDates[i] = pgtype.Date{Time: day, Valid: true}
			params.Amounts[i], params.Cumulative[i] = line.Amount, total
		}
		return q.FiscalScheduleRecord(ctx, params)
	})
}

func agendaRange(period, today string) (time.Time, time.Time, error) {
	first := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	switch period {
	case "UNDATED":
		return first, first, nil
	case "OVERDUE":
		end, err := time.Parse(time.DateOnly, today)
		if err != nil {
			return first, first, app.ErrUnavailable
		}
		return first, end, nil
	default:
		start, err := time.Parse("2006-01", period)
		if err != nil || start.Year() < 2000 || start.Year() > 2099 {
			return first, first, app.ErrInvalid
		}
		return start, start.AddDate(0, 1, 0), nil
	}
}

func forecast(row db.FiscalAgendaRow, today string) app.AgendaItem {
	item := app.AgendaItem{EntryID: row.EntryID, Kind: row.Kind, SKU: row.Sku, Number: row.Installment, Direction: "IN", Balance: row.Net, State: "UNDATED"}
	if row.Net < 0 {
		item.Direction, item.Balance = "OUT", -row.Net
	}
	if row.Installment > 0 {
		item.DueDate = row.Due.Time.Format(time.DateOnly)
		switch {
		case item.DueDate < today:
			item.State = "OVERDUE"
		case item.DueDate == today:
			item.State = "TODAY"
		default:
			item.State = "UPCOMING"
		}
	}
	return item
}

func (s Store) Agenda(ctx context.Context, p app.Principal, in app.AgendaQuery, pos app.AgendaPosition) (app.Agenda, error) {
	period := in.Period
	if !app.ValidEstablishment(in.EstablishmentID, true) {
		return app.Agenda{}, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	out := app.Agenda{Period: period, Items: []app.AgendaItem{}}
	err := s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		of, e := choose(dir, in.EstablishmentID)
		if e != nil {
			return e
		}
		first := pos.AsOf.IsZero()
		if first {
			snap, e := cashSnapshot(ctx, q, org, app.CashPosition{})
			if e != nil {
				return e
			}
			today, e := q.FiscalToday(ctx, org)
			if e != nil {
				return e
			}
			pos = app.AgendaPosition{AsOf: snap.AsOf, Today: today, ID: zeroUUID, Due: "0001-01-01", Receivable: "0", Payable: "0"}
		}
		start, end, e := agendaRange(period, pos.Today)
		if e != nil {
			return e
		}
		after, e := time.Parse(time.DateOnly, pos.Due)
		if e != nil {
			return app.ErrInvalid
		}
		rows, e := q.FiscalAgenda(ctx, db.FiscalAgendaParams{
			OrgID: org, Every: of.every, EstablishmentID: of.key, AsOf: cashAt(pos.AsOf), Undated: period == "UNDATED", Continuation: !first,
			StartDay: pgtype.Date{Time: start, Valid: true}, EndDay: pgtype.Date{Time: end, Valid: true}, AfterDay: pgtype.Date{Time: after, Valid: true},
			AfterID: pos.ID, AfterNumber: pos.Number})
		if e != nil {
			return e
		}
		if first && len(rows) > 0 {
			pos.Receivable, pos.Payable = rows[0].Receivable, rows[0].Payable
		}
		out.Today, out.Receivable, out.Payable = pos.Today, pos.Receivable, pos.Payable
		for _, row := range rows[:min(len(rows), cashPageSize)] {
			out.Items = append(out.Items, forecast(row, pos.Today))
		}
		if len(rows) > cashPageSize {
			last := rows[cashPageSize-1]
			pos.Due, pos.ID, pos.Number = last.Due.Time.Format(time.DateOnly), last.EntryID, last.Installment
			out.More, out.Next = true, pos
		}
		return nil
	})
	if err != nil {
		return app.Agenda{}, err
	}
	return out, nil
}
