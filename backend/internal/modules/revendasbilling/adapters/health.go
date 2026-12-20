package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/revendasbilling"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HealthCounts limits the operator report to aggregate information.
type HealthCounts struct {
	UnmatchedPaidInvoicesOver30m int64 `json:"unmatched_paid_invoices_over_30m"`
	DeletedAccountRenewals       int64 `json:"deleted_account_renewals"`
	LinkExceptionsTotal          int64 `json:"link_exceptions_total"`
}

func PaymentHealth(ctx context.Context, pool *pgxpool.Pool) (HealthCounts, error) {
	row, err := db.New(pool).RevendasHealth(ctx)
	if err != nil {
		return HealthCounts{}, ErrUnavailable
	}
	return HealthCounts{
		UnmatchedPaidInvoicesOver30m: row.UnmatchedPaidInvoicesOver30m,
		DeletedAccountRenewals:       row.DeletedAccountRenewals,
		LinkExceptionsTotal:          row.LinkExceptionsTotal,
	}, nil
}
