package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// ReactivationRequest names one station, by its id or by its normalized CNPJ, and
// why it comes back. Without Apply nothing is written.
type ReactivationRequest struct {
	StationID, CNPJ string
	Reason          string
	Against         string // the word of the registry that the operator decides against
	Apply           bool
}

// AuditWriter keeps the decision in the audit trail, in the same transaction.
type AuditWriter func(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error

// ReactivateStation puts a delisted station back in the lists (B-BR-D14). The
// answer is the state that it read; a request that does not apply takes the same
// lock and makes the same checks. A standing word of the registry that the
// request does not name is no error then: the operator reads it in the answer.
func (r *Repository) ReactivateStation(ctx context.Context, in ReactivationRequest, audit AuditWriter) (application.Reactivation, error) {
	var out application.Reactivation
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := directory.New(tx)
	if readOnly, err := q.ReadOnlyTransaction(ctx); err != nil {
		return out, err
	} else if readOnly {
		return out, application.ErrReadOnlyCopy
	}
	if out.StationID = in.StationID; out.StationID == "" {
		if out.StationID, err = stationOfCNPJ(ctx, q, in.CNPJ); err != nil {
			return out, err
		}
	}
	if err := readDelisted(ctx, q, &out); err != nil {
		return out, err
	}
	err = out.Check(in.Against)
	if !in.Apply && in.Against == "" && errors.Is(err, application.ErrRegistryRefuses) {
		return out, nil
	}
	if err != nil || !in.Apply {
		return out, err
	}
	id, err := mustUUID(out.StationID)
	if err != nil {
		return out, err
	}
	if n, err := q.ReactivateStation(ctx, id); err != nil {
		return out, err
	} else if n != 1 {
		return out, errors.New("directory: the station changed under its lock")
	}
	record, err := out.Record(in.Reason)
	if err != nil {
		return out, err
	}
	if err := audit(ctx, tx, record); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, fmt.Errorf("%w: %w", application.ErrNotConfirmed, err)
	}
	return out, nil
}

// stationOfCNPJ refuses a CNPJ that moved: the station that had it before may be
// the one that was delisted by mistake.
func stationOfCNPJ(ctx context.Context, q *directory.Queries, cnpj string) (string, error) {
	rows, err := q.StationsThatHadIdentifier(ctx, directory.StationsThatHadIdentifierParams{Kind: "CNPJ", Value: cnpj})
	switch {
	case err != nil:
		return "", err
	case len(rows) == 0:
		return "", application.ErrUnknownStation
	case len(rows) > 1 || !rows[0].Active:
		return "", application.ErrUnclearStation
	}
	return uuidString(rows[0].StationID), nil
}

// readDelisted locks the station and then reads what the registry says of it, so
// a refresh that held the row is read too.
func readDelisted(ctx context.Context, q *directory.Queries, out *application.Reactivation) error {
	id, err := mustUUID(out.StationID)
	if err != nil {
		return application.ErrBadUUID
	}
	station, err := q.LockStationStatus(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErrUnknownStation
	}
	if err != nil {
		return err
	}
	out.StationID = uuidString(id)
	out.Name = kernel.PublicStationName(station.DisplayName, station.Cnpj)
	out.MunicipalityCode, out.State, out.Status = station.MunicipalityCode.String, station.State.String, station.Status
	out.HasCNPJ = station.Cnpj != ""
	word, err := q.NewestRegistryWord(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	out.Registry = application.RegistryWord{Says: word.AuthState, Source: word.Source, Effective: word.EffectiveDate.Time, ReadAt: word.FinishedAt.Time}
	last, err := q.LastStationReactivation(ctx, out.StationID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	out.LastAt, out.LastReason = last.At.Time, last.Reason
	return nil
}
