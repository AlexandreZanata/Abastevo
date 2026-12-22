package adapters

import (
	"context"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pauta"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	Pool *pgxpool.Pool
	Live bool
}

func (s Store) InTransaction(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, fn)
}
func (s Store) Samples(ctx context.Context, tx pgx.Tx, city string) ([]domain.City, error) {
	rows, err := read.GasolineSamples(ctx, tx, city)
	if err != nil {
		return nil, err
	}
	cities := make([]domain.City, 0, len(rows))
	for _, r := range rows {
		name, path := portalgen.GasolineCity(r.IBGE, r.State)
		if name == "" || path == "" {
			continue
		}
		cities = append(cities, domain.City{ID: r.IBGE, UF: r.State, Name: name, URL: "https://abastevo.com.br" + path, Revision: r.Revision,
			Count: r.Count, Min: r.Low, Max: r.High, Start: r.Start.Format(time.DateOnly), End: r.End.Format(time.DateOnly)})
	}
	return cities, nil
}
func (s Store) Read(ctx context.Context, tx pgx.Tx, owner string, start time.Time) (app.Selection, error) {
	var id pgtype.UUID
	if err := id.Scan(owner); err != nil {
		return app.Selection{}, err
	}
	r, err := db.New(tx).ReadPautaSelection(ctx, db.ReadPautaSelectionParams{Owner: id, Live: s.Live, TermStart: pgtype.Timestamptz{Time: start, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Selection{Cities: []string{}}, nil
	}
	return app.Selection{Brand: r.Brand, Cities: r.Cities}, err
}
func (s Store) Claim(ctx context.Context, tx pgx.Tx, owner string, start time.Time, e domain.Edition) error {
	var id pgtype.UUID
	if err := id.Scan(owner); err != nil {
		return err
	}
	_, err := db.New(tx).ClaimPautaCity(ctx, db.ClaimPautaCityParams{Owner: id, Live: s.Live, TermStart: pgtype.Timestamptz{Time: start, Valid: true}, Brand: e.Brand, City: e.City.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrScope
	}
	return err
}
