package adapters

import (
	"context"
	"strings"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgdelegation"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/jackc/pgx/v5"
)

// NoteDelegationsTx names the delegations that allow the actor's action, for
// this transaction only. Every audit event the same account records in it then
// carries the first one (B-BR-EMP-726). It is written only when a delegation is
// used, so a member without one pays nothing.
func NoteDelegationsTx(ctx context.Context, tx pgx.Tx, account string, used []d.DelegationOrigin) error {
	if len(used) == 0 {
		return nil
	}
	ids := make([]string, len(used))
	for i, origin := range used {
		ids[i] = origin.ID
	}
	return note(ctx, tx, account, ids)
}
func note(ctx context.Context, tx pgx.Tx, account string, ids []string) error {
	for _, id := range append([]string{account}, ids...) {
		if parsed, err := kernel.ParseOrgID(id); err != nil || parsed.String() != id {
			return app.ErrUnavailable
		}
	}
	return safe(ctx, q.New(tx).NoteDelegations(ctx, q.NoteDelegationsParams{AccountID: account, Ids: ids}))
}

// SettleDelegationsTx answers whether the noted delegations may decide one
// record (B-BR-EMP-725): the ones given by a person with a part in it are
// dropped, and false means that none is left. people names memberships or
// employees with a part that only the owner of the record knows. Without a
// noted delegation the actor decides by their own right and the owner's own
// checks are enough.
func SettleDelegationsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, record string, people ...string) (bool, error) {
	if err := validateID(scope, record); err != nil {
		return false, err
	}
	noted, err := q.New(tx).NotedDelegations(ctx)
	if err != nil {
		return false, safe(ctx, err)
	}
	if noted == "" {
		return true, nil
	}
	account, list, ok := strings.Cut(noted, "|")
	if !ok || list == "" {
		return false, app.ErrUnavailable
	}
	known := make([]string, 0, len(people))
	for _, id := range people {
		if id == "" {
			continue
		}
		if err := validateID(scope, id); err != nil {
			return false, app.ErrUnavailable
		}
		known = append(known, id)
	}
	ids := strings.Split(list, ",")
	free, err := q.New(tx).DelegationsFreeOfRecord(ctx, q.DelegationsFreeOfRecordParams{OrgID: scope.OrgID().String(), Ids: ids, RecordID: record, People: known})
	if err != nil {
		return false, safe(ctx, err)
	}
	if len(free) == 0 {
		return false, nil
	}
	if len(free) == len(ids) {
		return true, nil
	}
	return true, note(ctx, tx, account, free)
}

// NotedDelegationTx is the delegation this transaction uses, empty when the
// actor's own roles are enough. A sensitive read recorded in its own
// transaction afterwards carries it.
func NotedDelegationTx(ctx context.Context, tx pgx.Tx) (string, error) {
	noted, err := q.New(tx).NotedDelegations(ctx)
	if err != nil {
		return "", safe(ctx, err)
	}
	_, list, _ := strings.Cut(noted, "|")
	first, _, _ := strings.Cut(list, ",")
	return first, nil
}

// AlsoDelegatedTx settles a second right of one action, apart from the first
// one, and answers the delegation that gives it, empty for an own right. The
// audit event names one delegation: the one of the first right stays, and the
// second takes its place only when the first is the member's own.
func AlsoDelegatedTx(ctx context.Context, tx pgx.Tx, settle func() error) (string, error) {
	queries := q.New(tx)
	first, err := queries.NotedDelegations(ctx)
	if err != nil {
		return "", safe(ctx, err)
	}
	if first != "" {
		if err := queries.RestoreDelegations(ctx, ""); err != nil {
			return "", safe(ctx, err)
		}
	}
	if err := settle(); err != nil {
		return "", err
	}
	second, err := NotedDelegationTx(ctx, tx)
	if err != nil || first == "" {
		return second, err
	}
	return second, safe(ctx, queries.RestoreDelegations(ctx, first))
}
