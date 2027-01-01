package adapters

import (
	"context"
	"encoding/binary"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

const openLimit = 100

// JournalAttempt is one attempt without a terminal stage (B-BR-FIS-126).
// Lot is zero and Model is empty for a DPS.
type JournalAttempt struct {
	OperationID, DraftID string
	Model                string
	Attempt, Series      int
	Number, Lot          int64
	Stage                dispatch.State
	Revision, Checks     int
	Since                time.Time
}

// JournalSeries accounts for one series: Reserved = Used + Open + Unused.
// UnusedNumbers holds at most the first 500. The gap is Reserved - Used.
type JournalSeries struct {
	EstablishmentID                           string
	Model                                     string // Empty for a DPS.
	Series                                    int
	First, Last, Reserved, Used, Open, Unused int64
	UnusedNumbers                             []int64
}

// JournalReply holds the codes of one sealed reply (B-BR-FIS-127). At is the
// authority time and is zero when the reply had none.
type JournalReply struct {
	Revision          int
	Stage             dispatch.State
	Lookup            bool
	HTTPStatus        int
	Codes, AlertCodes []string
	OmittedCodes      int
	At, RecordedAt    time.Time
}

// series refuses a sequence with missing rows instead of reporting it.
func series(establishment string, number int32, first, last, reserved, used, unused int64, numbers []int64) (JournalSeries, error) {
	open := reserved - used - unused
	if last-first+1 != reserved || open < 0 {
		return JournalSeries{}, app.ErrUnavailable
	}
	return JournalSeries{EstablishmentID: establishment, Series: int(number), First: first, Last: last,
		Reserved: reserved, Used: used, Open: open, Unused: unused, UnusedNumbers: numbers}, nil
}

// Open lists the attempts without a terminal stage, oldest step first. The
// second result says that the list was cut.
func (w DPSWorker) Open(ctx context.Context, p app.Principal) (out []JournalAttempt, more bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "DPS"); err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalOpenDPS(ctx, db.FiscalOpenDPSParams{OrgID: p.Scope.OrgID().String(), RowLimit: openLimit + 1})
		if err != nil {
			return err
		}
		more = len(rows) > openLimit
		for _, r := range rows[:min(len(rows), openLimit)] {
			out = append(out, JournalAttempt{OperationID: r.OperationID, DraftID: r.DraftID, Attempt: int(r.Attempt), Series: int(r.Series),
				Number: r.DpsNo, Stage: dispatch.State(r.Stage), Revision: int(r.Revision), Checks: int(r.Checks), Since: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, more, nil
}

// Open is the NF-e form of the same list.
func (w NFeWorker) Open(ctx context.Context, p app.Principal) (out []JournalAttempt, more bool, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "NFE"); err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalOpenNFe(ctx, db.FiscalOpenNFeParams{OrgID: p.Scope.OrgID().String(), RowLimit: openLimit + 1})
		if err != nil {
			return err
		}
		more = len(rows) > openLimit
		for _, r := range rows[:min(len(rows), openLimit)] {
			out = append(out, JournalAttempt{OperationID: r.OperationID, DraftID: r.DraftID, Model: r.Model, Attempt: int(r.Attempt), Series: int(r.Series),
				Number: r.NfeNo, Lot: r.LotNo, Stage: dispatch.State(r.Stage), Revision: int(r.Revision), Checks: int(r.Checks), Since: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, more, nil
}

// Numbers accounts for every reserved number of the selected company.
func (w DPSWorker) Numbers(ctx context.Context, p app.Principal) (out []JournalSeries, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "DPS"); err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalNumbersDPS(ctx, p.Scope.OrgID().String())
		for _, r := range rows {
			s, e := series(r.EstablishmentID, r.Series, r.FirstNo, r.LastNo, r.Reserved, r.Used, r.Unused, r.UnusedNumbers)
			if e != nil {
				return e
			}
			out = append(out, s)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Numbers is the NF-e form of the same report.
func (w NFeWorker) Numbers(ctx context.Context, p app.Principal) (out []JournalSeries, err error) {
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, "NFE"); err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalNumbersNFe(ctx, p.Scope.OrgID().String())
		for _, r := range rows {
			s, e := series(r.EstablishmentID, r.Series, r.FirstNo, r.LastNo, r.Reserved, r.Used, r.Unused, r.UnusedNumbers)
			if e != nil {
				return e
			}
			s.Model = r.Model
			out = append(out, s)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Replies opens every sealed reply of one attempt and returns codes only.
func (w DPSWorker) Replies(ctx context.Context, p app.Principal, op string) (out []JournalReply, err error) {
	if !audit.ValidID(op) {
		return nil, app.ErrInvalid
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		j, err := w.read(ctx, tx, p, op)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, copyDPSInput(j.source.Input), actionInspect) != nil {
			return app.ErrLegalDenied
		}
		org := p.Scope.OrgID().String()
		rows, err := db.New(tx).FiscalRepliesDPS(ctx, db.FiscalRepliesDPSParams{OrgID: org, OperationID: op})
		if err != nil {
			return err
		}
		for _, r := range rows {
			stage := dispatch.State(r.Stage)
			raw, err := w.Vault.Open(org, op, observationKind(stage), r.EvidenceBox)
			if err != nil {
				return app.ErrUnavailable
			}
			e, ok := nfse.ReadEvidence(j.signed, stage, raw)
			if !ok {
				return app.ErrUnavailable
			}
			out = append(out, JournalReply{Revision: int(r.Revision), Stage: stage, Lookup: r.Checks > 0, HTTPStatus: e.Status,
				Codes: e.Codes, AlertCodes: e.AlertCodes, OmittedCodes: e.Omitted, At: e.ProcessedAt, RecordedAt: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Replies is the NF-e form. Codes holds the service status, then the
// document status, if any.
func (w NFeWorker) Replies(ctx context.Context, p app.Principal, op string) (out []JournalReply, err error) {
	if !audit.ValidID(op) {
		return nil, app.ErrInvalid
	}
	err = w.scoped(ctx, p, func(tx pgx.Tx) error {
		j, err := w.read(ctx, tx, p, op)
		if err != nil {
			return err
		}
		if w.Authorize(ctx, tx, p, j.source.Approval, j.source.Input, actionInspect) != nil {
			return app.ErrLegalDenied
		}
		org := p.Scope.OrgID().String()
		rows, err := db.New(tx).FiscalRepliesNFe(ctx, db.FiscalRepliesNFeParams{OrgID: org, OperationID: op})
		if err != nil {
			return err
		}
		for _, r := range rows {
			stage, lookup := dispatch.State(r.Stage), r.Checks > 0
			raw, err := w.Vault.ForModel(j.row.Model).Open(org, op, nfeEvidenceKind(stage), r.EvidenceBox)
			// Judge the reply on the route of its own step, not the latest one.
			j.row.Checks = r.Checks
			if err != nil || !validNFeEvidence(ctx, j, stage, raw) {
				return app.ErrUnavailable
			}
			var soap []byte
			if raw[0] == 1 {
				soap = raw[receiptHeader : receiptHeader+int(binary.BigEndian.Uint32(raw[replyHeader:receiptHeader]))]
			} else {
				_, soap, _ = openNFeReply(raw)
			}
			// A verified match whose reply has another shape shows no codes.
			seen, _ := nfe.Observe55(soap, j.snapshot.AccessKey(), lookup)
			out = append(out, JournalReply{Revision: int(r.Revision), Stage: stage, Lookup: lookup, Codes: seen.Codes, At: seen.ReceivedAt, RecordedAt: r.RecordedAt.Time})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
