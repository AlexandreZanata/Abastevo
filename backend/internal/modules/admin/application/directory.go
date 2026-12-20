package application

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

type AccountFilter struct {
	Query, Status, Access string
	BeforeCreated         time.Time
	BeforeID              string
	Limit                 int
}

type AccountRow struct {
	Account
	Granted bool
	Paid    bool
}

// Other admin surfaces use session-only stores without directory access.
type AccountDirectory interface {
	ListAccounts(context.Context, AccountFilter) ([]AccountRow, error)
}

func (s *Service) ListAccounts(ctx context.Context, filter AccountFilter) ([]AccountRow, error) {
	if s == nil || s.Store == nil {
		return nil, domain.ErrUnavailable
	}
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.Query != "" && (utf8.RuneCountInString(filter.Query) < 3 || len(filter.Query) > 254 ||
		!utf8.ValidString(filter.Query) || strings.ContainsFunc(filter.Query, unicode.IsControl)) {
		return nil, domain.ErrInvalid
	}
	switch filter.Status {
	case "", "active", "suspended", "deleted":
	default:
		return nil, domain.ErrInvalid
	}
	switch filter.Access {
	case "", "paid", "granted", "none":
	default:
		return nil, domain.ErrInvalid
	}
	if filter.Limit < 1 || filter.Limit > 101 || filter.BeforeCreated.IsZero() != (filter.BeforeID == "") ||
		(filter.BeforeID != "" && !domain.ValidUUID(filter.BeforeID)) {
		return nil, domain.ErrInvalid
	}
	directory, ok := s.Store.(AccountDirectory)
	if !ok {
		return nil, domain.ErrUnavailable
	}
	return directory.ListAccounts(ctx, filter)
}
