package adapters

import (
	"context"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// PriceWriter evaluates the snapshot in the same organization transaction as
// the fueling and its expense. It never uses the amount paid as a reference.
type PriceWriter struct{}

var _ fuel.PriceRecorder = PriceWriter{}

type priceCapture struct {
	q.CapturePriceCandidatesRow
	Methodology    string                    `json:"methodology"`
	MaxAge         int                       `json:"max_age"`
	MinCoverage    int                       `json:"min_coverage"`
	Status         string                    `json:"status"`
	Reason         intel.InsufficiencyReason `json:"reason"`
	Effective      int64                     `json:"effective"`
	ReferenceCents int64                     `json:"reference_cents"`
	Difference     int64                     `json:"difference"`
	UnitDifference int64                     `json:"unit_difference"`
}

func evaluateCapture(row q.CapturePriceCandidatesRow, quantity, paid int64) priceCapture {
	// Conditions that require a named offer are not comparable without
	// its identifier. Free-form commercial terms never become a qualifier.
	switch row.Terms {
	case "STANDARD", "CASH", "CREDIT", "DEBIT":
	default:
		row.Terms = ""
	}
	const maximumAge, minimumCoverage = 14, 3
	age := int(row.Age)
	if row.Source != "OFFICIAL" && age > 0 {
		// For point-in-time offers even the first instant after expiry is stale.
		age = maximumAge + 1
	}
	result := intel.EvaluatePriceComparison(intel.PriceComparisonInput{
		FuelingProduct: row.Product, FuelingUnit: row.Unit, FuelingCondition: row.PriceCondition, PlaceKnown: row.StationID != "", PlaceRule: row.PlaceRule,
		QuantityMilli: quantity, PaidCents: paid, HasReference: row.Price > 0, ReferenceSource: row.Source, ReferenceProduct: row.Product,
		ReferenceUnit: row.Unit, ReferenceCondition: row.Terms, ReferencePriceMilli: row.Price, ReferenceAgeDays: age,
		MaxAgeDays: maximumAge, CoverageStations: int(row.Coverage), MinCoverageStations: minimumCoverage,
	})
	if row.StationID == "" {
		result.Reason = intel.ReasonPlaceUnknown
	}
	return priceCapture{CapturePriceCandidatesRow: row, Methodology: result.MethodologyVersion,
		MaxAge: maximumAge, MinCoverage: minimumCoverage, Status: result.Status, Reason: result.Reason,
		Effective: result.EffectiveUnitMilli, ReferenceCents: result.ReferenceCents,
		Difference: result.DifferenceCents, UnitDifference: result.DifferencePerUnitMilli}
}

func (PriceWriter) CaptureTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, in fuel.PriceBasis) error {
	if database.ValidateOrgDBTX(ctx, db, scope) != nil || in.Revision < 1 {
		return fuel.ErrUnavailable
	}
	repo := q.New(db)
	org := scope.OrgID().String()
	var rows []q.CapturePriceCandidatesRow
	if in.Revision == 1 {
		var err error
		rows, err = repo.CapturePriceCandidates(ctx, q.CapturePriceCandidatesParams{OrgID: org, FuelingID: in.ID, StationID: in.Station, Condition: in.Condition})
		if err != nil {
			return err
		}
	} else {
		frozen, err := repo.FrozenPriceCandidates(ctx, q.FrozenPriceCandidatesParams{OrgID: org, FuelingID: in.ID, PriorRevision: in.Revision - 1})
		if err != nil {
			return err
		}
		if len(frozen) == 0 {
			// A pre-upgrade fueling has no reconstructible acceptance-time price.
			// Read only the product and unit, never match a current station.
			rows, err = repo.CapturePriceCandidates(ctx, q.CapturePriceCandidatesParams{OrgID: org, FuelingID: in.ID})
			if err != nil {
				return err
			}
		}
		for _, r := range frozen {
			rows = append(rows, q.CapturePriceCandidatesRow(r))
		}
	}
	if len(rows) != 4 {
		return errors.New("incomplete fueling reference set")
	}
	captures := make([]priceCapture, 0, 4)
	for _, row := range rows {
		captures = append(captures, evaluateCapture(row, in.Quantity, in.Paid))
	}
	data, err := json.Marshal(captures)
	if err != nil {
		return err
	}
	n, err := repo.InsertPriceCapture(ctx, q.InsertPriceCaptureParams{OrgID: org, FuelingID: in.ID, Revision: in.Revision, Quantity: in.Quantity, Paid: in.Paid, Captures: data})
	if err != nil {
		return err
	}
	if n != 4 {
		return errors.New("incomplete fueling reference write")
	}
	return nil
}
