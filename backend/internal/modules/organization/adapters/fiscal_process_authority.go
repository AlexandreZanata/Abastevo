package adapters

import (
	"context"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// FiscalProcessAuthority admits the operator process on behalf of the person
// who reserved a document (B-BR-FIS-242). It never invents a browser session.
// Every step proves under the root lock that this person still holds the
// rights directly. A delegation is not enough, because nobody is present.
type FiscalProcessAuthority struct{ rights FiscalAuthority }

var (
	_ fiscal.ProcessAuthority = FiscalProcessAuthority{}
	_ fiscal.ProviderReader   = FiscalProcessAuthority{}
)

func NewFiscalProcessAuthority(rights FiscalAuthority) FiscalProcessAuthority {
	return FiscalProcessAuthority{rights: rights}
}

func (FiscalProcessAuthority) AdmitsProcess(actor org.CompanyActor) bool {
	id, err := kernel.ParseOrgID(actor.AccountID)
	return err == nil && id.String() == actor.AccountID && actor.SessionID == ""
}

func (g FiscalProcessAuthority) check(ctx context.Context, tx pgx.Tx, p fiscal.Principal, policy access.Policy) error {
	r := g.rights
	if tx == nil || r.Memberships == nil || r.Roles == nil || r.Capabilities == nil || !g.AdmitsProcess(p.Actor) || legalIdentity(p.Scope, p.Member) != nil {
		return fiscal.ErrUnavailable
	}
	if err := database.ValidateOrgTx(ctx, tx, p.Scope); err != nil {
		return err
	}
	return r.mandate(ctx, tx, p.Scope, p.Actor.AccountID, p.Member, policy.Effect, policy.Permission)
}

// CheckFiscalTx accepts only the two journal policies.
func (g FiscalProcessAuthority) CheckFiscalTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, policy access.Policy) error {
	if policy != fiscal.Policy(true) && policy != fiscal.LookupPolicy() {
		return fiscal.ErrForbidden
	}
	return g.check(ctx, tx, p, policy)
}

// The operator cannot act on a unit or use the panel's ledger operations.
func (FiscalProcessAuthority) FiscalReachTx(context.Context, pgx.Tx, fiscal.Principal, access.Policy) (site.Reach, error) {
	return site.Reach{}, fiscal.ErrForbidden
}

// issuedBy reads the declared establishments after CheckFiscalTx has
// proved a direct company-wide grant under the organization lock.
func (g FiscalProcessAuthority) FiscalEstablishmentsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) ([]fiscal.Declared, error) {
	return g.rights.FiscalEstablishmentsTx(ctx, tx, scope)
}

// CheckMandateTx serves signed machine requests, which are not a process.
func (FiscalProcessAuthority) CheckMandateTx(context.Context, pgx.Tx, kernel.OrgScope, string, string, access.Policy) error {
	return fiscal.ErrForbidden
}

func (g FiscalProcessAuthority) FiscalProviderTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, establishmentID string) (fiscal.Provider, error) {
	if err := g.check(ctx, tx, p, org.LegalPolicy(false, false)); err != nil {
		return fiscal.Provider{}, err
	}
	return fiscalProviderTx(ctx, tx, p, establishmentID)
}
