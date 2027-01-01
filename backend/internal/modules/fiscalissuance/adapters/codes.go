package adapters

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/codes"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/jackc/pgx/v5"
)

// SearchCodes answers members of the company only, although the tables are
// public. The transaction reads and keeps nothing of the query.
func (s Store) SearchCodes(ctx context.Context, p app.Principal, in app.CodeQuery) (app.CodeCandidates, error) {
	if s.admitted != nil {
		return app.CodeCandidates{}, app.ErrUnavailable
	}
	if !in.Valid() {
		return app.CodeCandidates{}, app.ErrInvalid
	}
	if err := s.transaction(ctx, p, app.Policy(false), func(pgx.Tx) error { return nil }); err != nil {
		return app.CodeCandidates{}, err
	}
	out, ok := codes.Search(in)
	if !ok {
		return app.CodeCandidates{}, app.ErrUnavailable
	}
	return out, nil
}
