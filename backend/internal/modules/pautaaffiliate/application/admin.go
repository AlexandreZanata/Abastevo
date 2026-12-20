// Package application runs partner changes through the existing audited
// administrative transaction, including live proof checks for retries.
package application

import (
	"context"
	"encoding/json"
	"strings"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	"github.com/jackc/pgx/v5"
)

type Partner struct {
	Code      string `json:"code"`
	PartnerID string `json:"partner_id"`
	BPS       int32  `json:"bps"`
	Active    bool   `json:"active"`
	Revision  int64  `json:"revision"`
}

type Summary struct {
	Partner
	Checkouts  int64 `json:"checkouts"`
	ViaCode    int64 `json:"via_code"`
	ViaCookie  int64 `json:"via_cookie"`
	Invoices   int64 `json:"invoices"`
	Gross      int64 `json:"gross"`
	Refunded   int64 `json:"refunded"`
	Commission int64 `json:"commission"`
}

type Page struct {
	Enabled bool      `json:"enabled"`
	Live    bool      `json:"live"`
	Items   []Summary `json:"items"`
	Next    string    `json:"next"`
}

type PartnerStore interface {
	Save(context.Context, pgx.Tx, Partner) (*Partner, error)
	Summary(context.Context, pgx.Tx, string, bool) ([]Summary, error)
}

type FreshRunner interface {
	MutateFresh(context.Context, admin.Mutation, func(context.Context, pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error)) (admin.MutationResult, error)
}

type Service struct {
	Enabled  bool
	Admin    admin.Store
	Partners PartnerStore
}

func (s Service) List(ctx context.Context, after string, live bool) (Page, error) {
	if after != "" {
		normalized, err := domain.Code(after)
		if err != nil || after != normalized {
			return Page{}, auth.ErrInvalid
		}
	}
	page := Page{Enabled: s.Enabled, Live: live}
	err := s.Admin.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := s.Partners.Summary(ctx, tx, after, live)
		if err != nil {
			return err
		}
		if len(rows) > 50 {
			rows = rows[:50]
			page.Next = rows[49].Code
		}
		page.Items = rows
		return nil
	})
	return page, err
}

// A zero expected revision is a create, a positive revision is an update
// bound to both the exact code and the same partner account.
func (s Service) Change(ctx context.Context, mutation admin.Mutation, in Partner) (admin.MutationResult, error) {
	if !s.Enabled {
		return admin.MutationResult{}, auth.ErrNotFound
	}
	code, err := domain.Code(in.Code)
	mutation.Reason = strings.TrimSpace(mutation.Reason)
	if err != nil || !domain.ValidRate(in.BPS) || in.Revision < 0 || !auth.ValidUUID(in.PartnerID) || !auth.ValidReason(mutation.Reason) {
		return admin.MutationResult{}, auth.ErrInvalid
	}
	in.Code = code
	mutation.TargetID = in.PartnerID
	runner, ok := s.Admin.(FreshRunner)
	if !ok {
		return admin.MutationResult{}, auth.ErrUnavailable
	}
	return runner.MutateFresh(ctx, mutation, func(ctx context.Context, tx pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error) {
		before, err := s.Partners.Save(ctx, tx, in)
		if err != nil {
			return admin.MutationResult{}, nil, err
		}
		in.Revision++
		body, err := json.Marshal(in)
		if err != nil {
			return admin.MutationResult{}, nil, auth.ErrUnavailable
		}
		event := admin.AuditEvent{Action: mutation.Action, TargetID: mutation.TargetID, TargetType: mutation.TargetType, Reason: mutation.Reason, After: body}
		if before != nil {
			event.Before, err = json.Marshal(before)
			if err != nil {
				return admin.MutationResult{}, nil, auth.ErrUnavailable
			}
		}
		return admin.MutationResult{Status: 200, Body: body}, []admin.AuditEvent{event}, nil
	})
}
