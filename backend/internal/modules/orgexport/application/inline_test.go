package application_test

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

type inlineRows struct {
	*rowsFormat
	count int64
	fail  error
	media string
}

func (f inlineRows) MediaType() string { return f.media }
func (f inlineRows) FitsInline(_ context.Context, in app.ProduceInput, limit int64) (bool, error) {
	if in.Requester.MembershipID != id(memberN) || in.Scope.Validate() != nil || in.ExportID != id(50) || in.AsOf.IsZero() || string(in.Parameters) != "{}" {
		return false, errors.New("estimate missing request scope")
	}
	return f.count <= limit, f.fail
}

func TestInlineCSVBoundAndFallbackKeepOneDurableJob(t *testing.T) {
	for _, c := range []struct {
		name  string
		count int64
		media string
		fail  error
		want  bool
	}{
		{"empty", 0, "text/csv", nil, true}, {"at ceiling", 2000, "text/csv", nil, true}, {"above ceiling", 2001, "text/csv", nil, false}, {"estimator failure", 0, "text/csv", errors.New("estimate failed"), false}, {"archive", 1, "application/zip", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, store, _, rows, w := workerFixture(t, "{}")
			f := inlineRows{rows, c.count, c.fail, c.media}
			w.Formats = registry(t, f)
			in := app.ProduceInput{Scope: s, Requester: store.claim.Requester, AsOf: store.claim.AsOf, ExportID: id(50), Parameters: store.claim.Parameters}
			if got := app.NewInlineWorker(w).Try(t.Context(), f, in); got != c.want || (store.state == domain.Ready) != c.want {
				t.Fatal("inline decision", got, store.state)
			}
			if !c.want && (store.claim.Attempts != 0 || store.state != domain.Queued || rows.calls != 0) {
				t.Fatal("fallback consumed a lease")
			}
			if err := w.Build(t.Context(), s, id(50)); err != nil || store.state != domain.Ready || rows.calls != 1 {
				t.Fatal("queue did not deliver exactly once", err, rows.calls)
			}
		})
	}
}

func TestInlineCSVPublicationFailureLeavesTheJobForTheDispatcher(t *testing.T) {
	s, _, store, _, rows, w := workerFixture(t, "{}")
	f := inlineRows{rows, 3, nil, "text/csv"}
	w.Formats = registry(t, f)
	in := app.ProduceInput{Scope: s, Requester: store.claim.Requester, AsOf: store.claim.AsOf, ExportID: id(50), Parameters: store.claim.Parameters}
	store.publishErr = app.ErrUnavailable
	if app.NewInlineWorker(w).Try(t.Context(), f, in) || store.state != domain.Queued || store.published != nil || store.claim.Attempts != 1 {
		t.Fatal("unpublished data was treated as a successful inline build", store.state)
	}
	store.publishErr = nil
	if err := w.Build(t.Context(), s, id(50)); err != nil || store.state != domain.Ready || store.claim.Attempts != 2 {
		t.Fatal("dispatcher could not recover the job", err, store.state)
	}
}

type heldEstimate struct {
	inlineRows
	entered chan struct{}
	release chan struct{}
}

func (f heldEstimate) FitsInline(ctx context.Context, _ app.ProduceInput, _ int64) (bool, error) {
	close(f.entered)
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-f.release:
		return true, nil
	}
}

func TestInlineCSVDoesNotQueueRequestsBehindAnEstimate(t *testing.T) {
	s, _, store, _, rows, w := workerFixture(t, "{}")
	f := heldEstimate{inlineRows{rows, 3, nil, "text/csv"}, make(chan struct{}), make(chan struct{})}
	w.Formats = registry(t, f)
	in := app.ProduceInput{Scope: s, Requester: store.claim.Requester, AsOf: store.claim.AsOf, ExportID: id(50), Parameters: store.claim.Parameters}
	worker := app.NewInlineWorker(w)
	done := make(chan bool, 1)
	go func() { done <- worker.Try(t.Context(), f, in) }()
	<-f.entered
	second := worker.Try(t.Context(), f.inlineRows, in)
	close(f.release)
	if !<-done || second || store.state != domain.Ready || store.claim.Attempts != 1 || rows.calls != 1 {
		t.Fatal("a concurrent estimate blocked or consumed a duplicate lease", second, store.state)
	}
}
