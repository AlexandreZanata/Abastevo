package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgtype"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
)

// ErrLocalityConflict is what the Locality port answers for a city that was
// corrected by hand and that no source ever published.
var ErrLocalityConflict = errors.New("registry: locality projection conflict")

// ErrCityConflicts holds a whole edition: more than 1% of its stations have
// another city here, corrected by hand.
var ErrCityConflicts = fmt.Errorf("%w in more than 1%% of the stations", ErrLocalityConflict)

// ErrUnpublished is the answer of a verification that finds stations without the
// facts of the edition. Publishing the same files again completes them.
var ErrUnpublished = errors.New("registry: unpublished prepared rows")

// PreparedPublicationPorts keeps Directory and StationProfile ownership explicit.
// Composition roots supply these ports; registry never imports either adapter.
type PreparedPublicationPorts struct {
	Canonical     Canonicalizer
	Locality      func(context.Context, string, string, string) error
	EnsureProfile func(context.Context, string) error
}

// PublishPreparedRegistry publishes only the bound complete registry input, in
// pages of at most 100. PMQC input/candidates are never publication inputs.
// Restart reuses canonical IDs and profiles. No authorization/badge is inferred.
// A station whose city was corrected by hand keeps the city, name and address that
// it has: the address of the edition is of the other city.
func PublishPreparedRegistry(ctx context.Context, store *PGStore, ports PreparedPublicationPorts, raw []byte) (ReconReport, error) {
	if ports.Canonical == nil || ports.Locality == nil || ports.EnsureProfile == nil {
		return ReconReport{}, fmt.Errorf("registry: publication ports missing")
	}
	run, uid, err := preparedPublicationRun(ctx, store, raw)
	if err != nil {
		return ReconReport{}, err
	}
	report := ReconReport{RunID: run.RunID}
	if _, err := cityConflicts(ctx, store, uid); err != nil {
		return report, err
	}
	// Not with the load: a refused edition says nothing about the lines of a station.
	if _, err := store.Q.LinkPreparedSupersedes(ctx, uid); err != nil {
		return report, err
	}
	if _, err := store.Q.RestorePreparedAssertions(ctx, uid); err != nil {
		return report, err
	}
	after, _ := mustUUID("00000000-0000-0000-0000-000000000000")
	for {
		page, err := store.Q.ListPreparedRegistryPage(ctx, directory.ListPreparedRegistryPageParams{RunID: uid, AfterID: after})
		if err != nil {
			return report, err
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			address := map[string]string{}
			if err := json.Unmarshal(row.Address, &address); err != nil {
				return report, err
			}
			stationID, err := ports.Canonical.ResolveStation(ctx, row.SourceKey, row.DisplayName, address)
			if err != nil {
				return report, err
			}
			err = ports.Locality(ctx, stationID, row.MunicipalityCode.String, row.State.String)
			corrected := errors.Is(err, ErrLocalityConflict)
			if err != nil && !corrected {
				return report, err
			}
			if err := ports.EnsureProfile(ctx, stationID); err != nil {
				return report, err
			}
			if err := store.SetAssertionStation(ctx, uuidString(row.ID), stationID); err != nil {
				return report, err
			}
			after = row.ID
			if corrected {
				continue
			}
			if err := ports.Canonical.ProjectSourceFacts(ctx, stationID, uuidString(row.ID)); err != nil {
				return report, err
			}
			report.Reconciled++
		}
	}
	return VerifyPreparedPublication(ctx, store, raw)
}

// VerifyPreparedPublication checks the immutable manifest binding and that every
// eligible assertion has completed the identity/profile publication sequence,
// except the few stations whose city was corrected by hand, which it counts.
// It performs no writes and never replaces missing evidence with local state.
func VerifyPreparedPublication(ctx context.Context, store *PGStore, raw []byte) (ReconReport, error) {
	run, uid, err := preparedPublicationRun(ctx, store, raw)
	if err != nil {
		return ReconReport{}, err
	}
	missing, err := store.Q.CountUnpublishedPreparedRows(ctx, uid)
	if err != nil {
		return ReconReport{}, err
	}
	kept, err := cityConflicts(ctx, store, uid)
	if err != nil {
		return ReconReport{}, err
	}
	if missing != kept {
		return ReconReport{}, fmt.Errorf("%w: %d", ErrUnpublished, missing-kept)
	}
	count, err := store.Q.CountPreparedPublicationRows(ctx, uid)
	if err != nil {
		return ReconReport{}, err
	}
	preserved, err := store.Q.CountPreparedCuratedFacts(ctx, uid)
	if err != nil {
		return ReconReport{}, err
	}
	return ReconReport{RunID: run.RunID, Reconciled: count, Skipped: preserved, KeptCities: kept}, nil
}

// cityConflicts counts the published stations of the run whose city was corrected
// by hand. With more than 1% of all of them the edition is held.
func cityConflicts(ctx context.Context, store *PGStore, run pgtype.UUID) (int64, error) {
	conflicts, err := store.Q.CountPreparedCityConflicts(ctx, run)
	if err != nil {
		return 0, err
	}
	total, err := store.Q.CountPreparedPublicationRows(ctx, run)
	if err != nil {
		return 0, err
	}
	if conflicts.Stations*100 > total {
		return 0, ErrCityConflicts
	}
	return conflicts.Linked, nil
}

func preparedPublicationRun(ctx context.Context, store *PGStore, raw []byte) (Report, pgtype.UUID, error) {
	if len(raw) > preparedMaxManifest {
		return Report{}, pgtype.UUID{}, fmt.Errorf("registry: oversized publication manifest")
	}
	manifest, err := validateBatchManifest(raw)
	if err != nil {
		return Report{}, pgtype.UUID{}, err
	}
	found := false
	for _, input := range manifest.Inputs {
		if input.Key == "registry-13col" {
			found = true
		}
	}
	if !found {
		return Report{}, pgtype.UUID{}, fmt.Errorf("registry: no registry input to publish")
	}
	run, err := store.GetRun(ctx, SourcePrep, "station-prep:"+manifest.RunID+":registry-13col")
	if err != nil {
		return Report{}, pgtype.UUID{}, err
	}
	if run.State != "complete" {
		return Report{}, pgtype.UUID{}, fmt.Errorf("registry: publication requires complete input")
	}
	uid, err := mustUUID(run.RunID)
	if err != nil {
		return Report{}, pgtype.UUID{}, err
	}
	binding, err := store.Q.GetPreparedRunBinding(ctx, uid)
	if err != nil {
		return Report{}, pgtype.UUID{}, err
	}
	sum := sha256.Sum256(raw)
	if binding != hex.EncodeToString(sum[:]) {
		return Report{}, pgtype.UUID{}, fmt.Errorf("registry: publication manifest binding mismatch")
	}
	return run, uid, nil
}
