package adapters

import (
	"context"
	"strconv"
	"strings"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/jackc/pgx/v5"
)

// orderPayments records the observed settlements against the first sale.
// The order, all its lines and the draft already share this transaction and
// reporting instant. Each settlement gets its own receipt (B-BR-FIS-279).
func (s Store) orderPayments(ctx context.Context, tx pgx.Tx, p app.Principal, j journalist, id string, payments []app.OrderPayment) error {
	total, err := j.q.FiscalOrderPaymentFace(ctx, db.FiscalOrderPaymentFaceParams{OrgID: j.org, OrderID: id})
	if err != nil {
		return err
	}
	source := cash.Account{Kind: "SALE", Face: total, Revision: 1}
	for i, payment := range payments {
		method := payment.Method
		if method == "CREDIT_CARD" || method == "DEBIT_CARD" {
			method = "CARD"
		}
		ref, err := s.statementDigests(j.org, "ORDER-"+strings.ToUpper(id)+"-"+strconv.Itoa(i+1))
		if err != nil {
			return err
		}
		digest := ref.current
		event, err := cash.Apply(source, cash.Command{Kind: "SETTLE", Method: method, Amount: payment.Amount, Digest: digest, Revision: source.Revision})
		if err != nil {
			return err
		}
		binding := []any{"fiscal.order.payment.v1", j.org, j.member, id, i + 1, payment.Method, payment.Amount, digest}
		err = s.child(ctx, tx, p, id, cashAction, "fiscal.cash", binding, func(q *db.Queries, child string) error {
			use, allocated, err := allocate(ctx, q, j.org, event, ref)
			if err != nil {
				return err
			}
			err = q.FiscalCashRecord(ctx, db.FiscalCashRecordParams{
				OrgID: j.org, OperationID: child, Member: j.member, EntryID: id, SourceRevision: source.Revision,
				Kind: event.Kind, AmountCentavos: event.Amount, Method: event.Method, Direction: event.Direction,
				ReferenceDigest: event.Digest, ReferenceUse: use, StatementCentavos: event.Whole(), AllocatedCentavos: allocated,
				RecordedAt: j.at, ReportingDay: j.period.Day, ReportingZone: j.period.Zone, OccurredOn: j.in.OccurredOn,
			})
			if err != nil {
				return err
			}
			return q.FiscalRecordOrderPayment(ctx, db.FiscalRecordOrderPaymentParams{
				OrgID: j.org, OrderID: id, PaymentNo: int32(i + 1), CashID: child, Method: payment.Method, AmountCentavos: event.Amount,
			})
		})
		if err != nil {
			return err
		}
		source.Paid += event.Amount
		source.Unmatched++
		source.Revision++
	}
	if source.Paid != total {
		return app.ErrConflict
	}
	return nil
}
