package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/jackc/pgx/v5"
)

// ReturnPolicy binds a source to its own-record permission. A user with
// only one permission must never see a mixed queue (B-BR-EMP-870).
func ReturnPolicy(record string) access.Policy {
	p := access.Policy{Capability: "organizations", Effect: access.Read}
	switch record {
	case FuelingApproval:
		p.Permission = "fuel.fueling.read"
	case ExpenseApproval:
		p.Permission = "exp.expense.read"
	case TripRecord:
		p.Permission = "trip.trip.start"
	default:
		return access.Policy{}
	}
	return p
}

type ReturnFilter struct {
	private
	Record, AfterID, NoticeID string
	Limit                     int
}

func (f ReturnFilter) Valid() bool {
	return ReturnPolicy(f.Record).Validate() == nil && f.Limit >= 1 && f.Limit <= 100 &&
		(f.AfterID == "" || canonicalID(f.AfterID)) &&
		(f.NoticeID == "" || f.AfterID == "" && canonicalID(f.NoticeID))
}

type OwnReturn struct {
	private
	RecordID, Reason string
	ReturnedAt       time.Time
}

type ReturnReader interface {
	OwnReturns(context.Context, kernel.OrgScope, PeriodActor, access.Decision, ReturnFilter) ([]OwnReturn, error)
}

type ReturnAuthority interface {
	CheckReturnsTx(context.Context, pgx.Tx, kernel.OrgScope, PeriodActor, string, string) error
}
