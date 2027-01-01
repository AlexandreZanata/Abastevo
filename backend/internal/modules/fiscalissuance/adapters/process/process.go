// Package process connects the private journals to the operator process.
// Only cmd/fiscal-operator may import it. The serving application must not
// (B-BR-FIS-240): TestServingBinariesCannotSubmit reads the build graph.
package process

import (
	"context"
	"log/slog"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	member "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func jobs(list []fiscal.DueAttempt, err error) ([]app.ProcessJob, error) {
	out := make([]app.ProcessJob, 0, len(list))
	for _, d := range list {
		out = append(out, app.ProcessJob(d))
	}
	return out, err
}

// NFe is the model 55 journal of one company.
type NFe struct {
	Scope  kernel.OrgScope
	Worker fiscal.NFeWorker
}

func (NFe) Family() string { return "NFE" }

func (n NFe) Due(ctx context.Context, after string, limit int) ([]app.ProcessJob, error) {
	return jobs(n.Worker.Due(ctx, n.Scope, after, limit))
}

// Step uses the lookup-only path for every attempt that was already sent, so
// a suspended company needs no other treatment (B-BR-FIS-243).
func (n NFe) Step(ctx context.Context, job app.ProcessJob) (dispatch.State, error) {
	step := n.Worker.Advance
	if job.Stage.Sent() {
		step = n.Worker.Recover
	}
	got, err := step(ctx, job.Principal, job.OperationID)
	return got.Stage, err
}

// DPS is the service declaration journal of one company.
type DPS struct {
	Scope  kernel.OrgScope
	Worker fiscal.DPSWorker
}

func (DPS) Family() string { return "DPS" }

func (d DPS) Due(ctx context.Context, after string, limit int) ([]app.ProcessJob, error) {
	return jobs(d.Worker.Due(ctx, d.Scope, after, limit))
}

func (d DPS) Step(ctx context.Context, job app.ProcessJob) (dispatch.State, error) {
	step := d.Worker.Advance
	if job.Stage.Sent() {
		step = d.Worker.Recover
	}
	got, err := step(ctx, job.Principal, job.OperationID)
	return got.Stage, err
}

// Leases holds a PostgreSQL session lock on its own connection for one step.
// The pool therefore needs at least one connection more than the leases.
type Leases struct{ Pool *pgxpool.Pool }

func (l Leases) Take(ctx context.Context, name string) (func(), bool, error) {
	if l.Pool == nil || name == "" {
		return nil, false, app.ErrUnavailable
	}
	conn, err := l.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, app.ErrUnavailable
	}
	q := db.New(conn)
	taken, err := q.TakeFiscalLease(ctx, "fiscal.process:"+name)
	if err != nil {
		// The answer is unknown, so the lock may exist. Drop the session.
		discard(conn)
		return nil, false, app.ErrUnavailable
	}
	if !taken {
		conn.Release()
		return nil, false, nil
	}
	return func() {
		end, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if dropped, err := q.DropFiscalLease(end, "fiscal.process:"+name); err != nil || !dropped {
			discard(conn)
			return
		}
		conn.Release()
	}, true, nil
}

func discard(conn *pgxpool.Conn) {
	end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = conn.Conn().Close(end)
	conn.Release()
}

// Options is everything that one process needs. It serves one company.
type Options struct {
	Pool       *pgxpool.Pool
	Scope      kernel.OrgScope
	Credential *rehearsal.Credential
	Goods      *dpsvault.GoodsVault
	Services   *dpsvault.Vault
	Exchange   *rehearsal.Exchange
	// TestBilling applies the term of the signed test evidence. Without it
	// the company writes under the open beta.
	TestBilling bool
	Log         *slog.Logger
	Poll        time.Duration
	Batch       int
	StepTimeout time.Duration
}

func (o Options) store(definitions []audit.Definition) (fiscal.Store, error) {
	catalog, err := audit.NewCatalog(definitions)
	if err != nil {
		return fiscal.Store{}, err
	}
	codes, err := capability.NewCatalog([]string{"organizations"})
	if err != nil {
		return fiscal.Store{}, err
	}
	events := auditpg.NewStore(o.Pool, catalog)
	rights := orgpg.FiscalAuthority{Memberships: member.NewStore(o.Pool), Roles: accesspg.NewStore(o.Pool), Capabilities: cappg.NewStore(o.Pool, codes, events)}
	s := fiscal.Store{Pool: o.Pool, Audit: events, BetaWrites: true, Authority: orgpg.NewFiscalProcessAuthority(rights)}
	if o.TestBilling {
		s.Billing = billing.Observer(o.Pool)
	}
	return s, nil
}

// New builds the only composition that can submit, and it can submit only to
// the loopback exchange.
func New(o Options) (*app.Process, error) {
	if o.Pool == nil || o.Pool.Config().MaxConns < 2 || o.Scope.Validate() != nil || o.Credential == nil || o.Goods == nil || o.Services == nil || o.Exchange == nil {
		return nil, app.ErrInvalid
	}
	goods, err := o.store(fiscal.NFeDefinitions())
	if err != nil {
		return nil, err
	}
	services, err := o.store(fiscal.DPSDefinitions())
	if err != nil {
		return nil, err
	}
	c := o.Credential
	return &app.Process{
		Log: o.Log, Poll: o.Poll, Batch: o.Batch, StepTimeout: o.StepTimeout, Leases: Leases{Pool: o.Pool},
		Journals: []app.ProcessJournal{
			NFe{Scope: o.Scope, Worker: fiscal.NFeWorker{Store: goods, Vault: o.Goods, LeafDER: c.Leaf(), Policy: c,
				Sign: c.SignNFe, Submit: o.Exchange.SubmitNFe, Lookup: o.Exchange.LookupNFe,
				Authorize: func(_ context.Context, _ pgx.Tx, p app.Principal, _ fiscal.NFeApproval, in app.GoodsPreviewInput, action string) error {
					if in.Model != "55" {
						return app.ErrLegalDenied
					}
					return o.admits(p, action)
				}}},
			DPS{Scope: o.Scope, Worker: fiscal.DPSWorker{Store: services, Vault: o.Services, LeafDER: c.Leaf(), Transport: o.Exchange,
				Signer: c.Key(), ApproveSignature: c.ApproveDPS,
				Authorize: func(_ context.Context, _ pgx.Tx, p app.Principal, _ fiscal.DPSApproval, _ app.DPSPreviewInput, action string) error {
					return o.admits(p, action)
				}}},
		},
	}, nil
}

// admits allows the automatic steps of the one configured company. It never
// reserves, abandons or reopens: those stay decisions of a person.
func (o Options) admits(p app.Principal, action string) error {
	if p.Scope != o.Scope {
		return app.ErrLegalDenied
	}
	switch action {
	case "SIGN", "SUBMIT", "LOOKUP", "ESCALATE", "WAIT", "STOP", "OBSERVE":
		return nil
	}
	return app.ErrLegalDenied
}
