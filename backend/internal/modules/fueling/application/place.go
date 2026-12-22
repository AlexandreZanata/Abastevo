package application

import (
	"context"

	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
)

// PlacePolicy is the right to maintain the suppliers. Whoever holds it covers
// the whole organization and reads every fueling (EDR-430).
func PlacePolicy(write bool) access.Policy { return fleetapp.SupplierPolicy(write) }

// Place is where a fueling happened: the text the driver typed, which never
// changes, and the supplier the company linked to it. Revision counts the
// links; 0 means that nobody linked one.
type Place struct {
	TypedName    string `json:"typed_name"`
	Revision     int64  `json:"link_revision"`
	SupplierID   string `json:"supplier_id,omitempty"`
	SupplierName string `json:"supplier_name,omitempty"`
}

// PlaceLink names a supplier, or none to remove the link, over the link the
// person read.
type PlaceLink struct {
	Expected   int64  `json:"link_revision"`
	SupplierID string `json:"supplier_id"`
}

// PlaceService links a stored fueling to a private supplier (EMP-FUEL-004).
type PlaceService interface {
	LinkPlace(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, PlaceLink) (int64, bool, error)
}
