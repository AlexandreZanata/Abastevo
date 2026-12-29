package adapters

import (
	"context"
	"sync"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/jackc/pgx/v5"
)

// B-BR-FIS-192. A journal read walks the history of one company. Bound how
// many run at once, in the process and per company, and how long each may run,
// so that they cannot take the connections that every other product shares.
const (
	readsPerCompany = 2
	readsInProcess  = 6
	// A signed read waits with its transaction open. Few may do so.
	readsQueued = 4

	companyReadWait = 2 * time.Second
	signedReadWait  = 500 * time.Millisecond

	journalReadTimeout = "4s"
)

// ReadSlots is shared by every copy of a Store.
type ReadSlots struct {
	perCompany, inProcess, queued int

	mu      sync.Mutex
	held    map[string]int
	total   int
	waiting int
	freed   chan struct{}
}

func NewReadSlots() *ReadSlots { return newReadSlots(readsPerCompany, readsInProcess, readsQueued) }

func newReadSlots(perCompany, inProcess, queued int) *ReadSlots {
	return &ReadSlots{perCompany: perCompany, inProcess: inProcess, queued: queued, held: map[string]int{}, freed: make(chan struct{})}
}

// enter takes one slot of the company or answers app.ErrBusy. With connected,
// the caller already holds a database connection and shares a short queue.
func (r *ReadSlots) enter(ctx context.Context, company string, wait time.Duration, connected bool) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	queued := false
	r.mu.Lock()
	for {
		if r.held[company] < r.perCompany && r.total < r.inProcess {
			r.held[company]++
			r.total++
			if queued {
				r.waiting--
			}
			r.mu.Unlock()
			return nil
		}
		if connected && !queued {
			if r.waiting >= r.queued {
				r.mu.Unlock()
				return app.ErrBusy
			}
			r.waiting++
			queued = true
		}
		freed := r.freed
		r.mu.Unlock()
		var failure error
		select {
		case <-freed:
		case <-timer.C:
			failure = app.ErrBusy
		case <-ctx.Done():
			failure = ctx.Err()
		}
		r.mu.Lock()
		if failure != nil {
			if queued {
				r.waiting--
			}
			r.mu.Unlock()
			return failure
		}
	}
}

func (r *ReadSlots) leave(company string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.held[company]--; r.held[company] == 0 {
		delete(r.held, company)
	}
	r.total--
	close(r.freed)
	r.freed = make(chan struct{})
}

// journal runs a read of the company journal inside its limits. A company
// session was verified by the gateway and waits before opening a transaction.
// A signed request is only known after its proof, so it waits inside.
func (s Store) journal(ctx context.Context, p app.Principal, policy access.Policy, work func(pgx.Tx, site.Directory) error) error {
	if p.Scope.Validate() != nil {
		return app.ErrUnavailable
	}
	company := p.Scope.OrgID().String()
	if s.admitted == nil && s.Reads != nil {
		if err := s.Reads.enter(ctx, company, companyReadWait, false); err != nil {
			return err
		}
		defer s.Reads.leave(company)
	}
	return s.located(ctx, p, policy, func(tx pgx.Tx, dir site.Directory) error {
		if s.admitted != nil && s.Reads != nil {
			if err := s.Reads.enter(ctx, company, signedReadWait, true); err != nil {
				return err
			}
			defer s.Reads.leave(company)
		}
		// Local to this transaction, or to the savepoint of a signed request.
		if err := db.New(tx).LimitFiscalRead(ctx, journalReadTimeout); err != nil {
			return err
		}
		return work(tx, dir)
	})
}
