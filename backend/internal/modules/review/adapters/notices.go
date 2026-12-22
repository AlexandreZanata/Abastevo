package adapters

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/jackc/pgx/v5"
)

const decisionNotice = "appr.record.decided"

var (
	decisionRecords  = map[string]string{app.FuelingApproval: "fueling.review", app.ExpenseApproval: "expense.review", app.TripRecord: "trip"}
	decisionOutcomes = map[review.Kind]string{review.Return: "RETURNED", review.Reject: "REJECTED"}
)

// DecisionNoticeKind tells the author that a record came back or was refused.
// The reason, the amount and the vehicle stay in the record itself. It needs
// no permission, because the recipient is always the author.
func DecisionNoticeKind() notice.Kind {
	return notice.Kind{Name: decisionNotice, Templates: []string{decisionNotice}, Params: map[string]notice.Param{
		"record":  {Type: notice.ParamCode, Codes: []string{app.FuelingApproval, app.ExpenseApproval, app.TripRecord}},
		"outcome": {Type: notice.ParamCode, Codes: []string{decisionOutcomes[review.Return], decisionOutcomes[review.Reject]}},
	}}
}

// DecisionNotices is the producer of the decisions of the three reviews.
type DecisionNotices struct {
	Notices interface {
		RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error)
		Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error
	}
}

var _ app.DecisionNotices = DecisionNotices{}

func (n DecisionNotices) DecidedTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, d app.Decision) error {
	target, outcome := decisionRecords[d.Record], decisionOutcomes[d.Kind]
	if n.Notices == nil || target == "" || outcome == "" {
		return review.ErrInvalid
	}
	source := event.Event{ID: d.Operation, Name: decisionNotice, TargetType: target, TargetID: d.ID, Revision: d.Sequence}
	if _, err := n.Notices.RequestTx(ctx, tx, scope, source, []notice.Request{{Key: "decision:" + d.Operation, Kind: decisionNotice, Template: decisionNotice,
		Params: map[string]string{"record": d.Record, "outcome": outcome}, Recipients: []string{d.Author}}}); err != nil {
		return err
	}
	return n.Notices.Dispatch(ctx, scope, tx, source)
}
