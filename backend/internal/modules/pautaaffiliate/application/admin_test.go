package application

import (
	"context"
	"errors"
	"fmt"
	"testing"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/jackc/pgx/v5"
)

type pagedStore struct {
	admin.Store
	seen string
}

func (s *pagedStore) RunInTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	return fn(ctx, nil)
}

type summaries struct {
	PartnerStore
	reader *pagedStore
}

func (s summaries) Summary(_ context.Context, _ pgx.Tx, after string, live bool) ([]Summary, error) {
	if !live {
		return nil, auth.ErrUnavailable
	}
	s.reader.seen = after
	rows := make([]Summary, 51)
	for i := range rows {
		rows[i].Code = fmt.Sprintf("LOCAL-%02d", i)
	}
	return rows, nil
}

func TestAdminPaginationAndProofFailClosed(t *testing.T) {
	store := &pagedStore{}
	svc := Service{Admin: store, Partners: summaries{reader: store}}
	page, err := svc.List(t.Context(), "LOCAL-00", true)
	if err != nil || store.seen != "LOCAL-00" || page.Enabled || !page.Live || len(page.Items) != 50 || page.Next != "LOCAL-49" {
		t.Fatalf("wrong page: %v", err)
	}
	if _, err := svc.List(t.Context(), "bad cursor", true); !errors.Is(err, auth.ErrInvalid) {
		t.Fatalf("invalid cursor: %v", err)
	}
	if _, err := svc.List(t.Context(), "", false); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("storage outage: %v", err)
	}
	change := Partner{Code: "TEST", PartnerID: "30000000-0000-4000-8000-000000000001", BPS: 250}
	mutation := admin.Mutation{Reason: "synthetic reason"}
	if _, err := svc.Change(t.Context(), mutation, change); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("disabled: %v", err)
	}
	svc.Enabled = true
	if _, err := svc.Change(t.Context(), mutation, change); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("missing fresh runner: %v", err)
	}
	if _, err := svc.Change(t.Context(), admin.Mutation{}, change); !errors.Is(err, auth.ErrInvalid) {
		t.Fatalf("no reason: %v", err)
	}
}
