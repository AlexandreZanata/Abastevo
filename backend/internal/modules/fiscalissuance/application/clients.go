package application

import (
	"context"
	"errors"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/jackc/pgx/v5"
	"time"
)

var (
	ErrUnauthorized = errors.New("fiscal: invalid client proof")
	ErrForbidden    = errors.New("fiscal: unauthorized scope")
	ErrRate         = errors.New("fiscal: retry budget exhausted")
	ErrQuota        = errors.New("fiscal: term exhausted")
	ErrBusy         = errors.New("fiscal: too many journal reads at once")
)

// QuotaRefusal discloses the allowance only to the verified client that
// exhausted it (B-BR-FIS-115). Now is the database clock of the admission.
type QuotaRefusal struct {
	Usage Usage
	Now   int64
	// KeyEnd is the second when the signing key ends (B-BR-FIS-238).
	KeyEnd int64
}

func (QuotaRefusal) Error() string { return ErrQuota.Error() }
func (QuotaRefusal) Unwrap() error { return ErrQuota }

// RetryAfter waits for the next possible term. The renewal is confirmed by a
// delayed provider event, so never suggest less than one minute.
func (q QuotaRefusal) RetryAfter() int64 { return max(60, q.Usage.TermEnd-q.Now) }

func ClientPolicy(action string) access.Policy {
	p := access.Policy{Permission: "subs.plan.manage", Capability: "organizations", Fresh: true}
	switch action {
	case "grant":
		p.Effect = access.ConfigurationWrite
	case "list":
		p.Effect = access.Read
	case "revoke":
		p.Effect = access.ReduceAccess
	default:
		return access.Policy{}
	}
	return p
}

type ClientGrant struct {
	PublicKey string   `json:"public_key"`
	Scopes    []string `json:"scopes"`
	Days      int      `json:"days"`
	// Establishments limits the grant. Without it, only the default one.
	Establishments []string `json:"establishment_ids,omitempty"`
}

func (ClientGrant) String() string     { return "[private fiscal grant]" }
func (g ClientGrant) GoString() string { return g.String() }

type ClientView struct {
	ID          string   `json:"client_id"`
	Fingerprint string   `json:"fingerprint"`
	Scopes      []string `json:"scopes"`
	// Establishments is absent on a grant for the default one alone.
	Establishments []string  `json:"establishment_ids,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}
type Usage struct {
	Enabled   bool   `json:"enabled"`
	Plan      string `json:"plan"`
	TermStart int64  `json:"term_start"`
	TermEnd   int64  `json:"term_end"`
	AccessEnd int64  `json:"-"`
	Limit     int64  `json:"limit"`
	Used      int64  `json:"used"`
}
type ClientList struct {
	Usage
	Activity *client.Activity `json:"activity,omitempty"`
	Clients  []ClientView     `json:"clients"`
}

type ClientAuthority interface {
	CheckMandateTx(context.Context, pgx.Tx, kernel.OrgScope, string, string, access.Policy) error
}
type ClientWorkspace interface {
	Clients(context.Context, Principal) (ClientList, error)
	Grant(context.Context, Principal, string, ClientGrant) (bool, error)
	Revoke(context.Context, Principal, string, string) (bool, error)
	Execute(context.Context, SignedRequest, Invoke) (MachineResult, error)
}

// SignedRequest binds the proof to the validated wire request. The
// operation is selected by the server route, never by a body field.
type SignedRequest struct {
	Scope          kernel.OrgScope
	Proof          client.Proof
	Origin, Action string
	Body           []byte
}

func (SignedRequest) String() string     { return "[private fiscal machine request]" }
func (c SignedRequest) GoString() string { return c.String() }
func (c SignedRequest) Path() string {
	return "/v1/fiscal/organizations/" + c.Scope.OrgID().String() + "/" + c.Action
}

type MachineResult struct {
	Usage  Usage
	KeyEnd int64
	JSON   []byte
}

func (MachineResult) String() string     { return "[private fiscal machine result]" }
func (r MachineResult) GoString() string { return r.String() }

// Invoke decodes the signed bytes and runs exactly one operating method.
// It has no checkout, billing or client-management port.
type Invoke func(context.Context, Operations, Principal) ([]byte, error)
