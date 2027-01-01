package application

import (
	"context"
	"slices"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// MaxGrantEstablishments bounds one signed client grant (B-BR-FIS-208).
const MaxGrantEstablishments = 20

// Declared is one establishment as the company declared it. Root groups the
// establishments of one legal entity and never leaves the server.
type Declared struct {
	ID, Root, Suffix, Name, Role string
	Active                       bool
}

// Establishment is the least that tells one place from another in a selector.
type Establishment struct {
	ID     string `json:"establishment_id"`
	Name   string `json:"name"`
	Suffix string `json:"cnpj_suffix"`
	Role   string `json:"role"`
	// Group is equal for the establishments that can exchange stock.
	Group   int  `json:"legal_group"`
	Default bool `json:"default"`
	Active  bool `json:"active"`
}

type Establishments struct {
	Items []Establishment `json:"establishments"`
	// Required tells that a request must name its establishment.
	Required bool `json:"required"`
	// Undecided tells that the default establishment must be chosen first.
	Undecided bool `json:"default_required"`
	// Company tells that the caller may read the sum of all of them.
	Company bool `json:"company"`
}

// SiteAuthority proves the reach of a member inside the company and reads the
// declared establishments in the same transaction (B-BR-FIS-207).
type SiteAuthority interface {
	FiscalReachTx(context.Context, pgx.Tx, Principal, access.Policy) (site.Reach, error)
	FiscalEstablishmentsTx(context.Context, pgx.Tx, kernel.OrgScope) ([]Declared, error)
}

type EstablishmentWorkspace interface {
	Establishments(context.Context, Principal) (Establishments, error)
	ChooseDefault(context.Context, Principal, string, string) (bool, error)
}

// ValidEstablishment accepts an omitted choice, one identifier and, only where
// a sum makes sense, every establishment of the company.
func ValidEstablishment(id string, sum bool) bool {
	return id == "" || id != site.Default && audit.ValidID(id) || sum && id == site.Company
}

// ValidEstablishments checks the shape of the list in a client grant.
func ValidEstablishments(ids []string) bool {
	if len(ids) > MaxGrantEstablishments {
		return false
	}
	for i, id := range ids {
		if id == "" || !ValidEstablishment(id, false) || slices.Contains(ids[:i], id) {
			return false
		}
	}
	return true
}
