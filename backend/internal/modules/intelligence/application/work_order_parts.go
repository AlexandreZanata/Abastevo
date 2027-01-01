package application

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

type PartBalance struct {
	Enabled  bool   `json:"enabled"`
	Code     string `json:"part_code"`
	Name     string `json:"part_name"`
	Unit     string `json:"part_unit"`
	Quantity int64  `json:"quantity_milli"`
	Value    int64  `json:"value_centavos"`
	Revision int64  `json:"revision"`
}

// ValidPartCode keeps the exact catalogue identity, including letter case.
func ValidPartCode(code string) bool {
	return strings.TrimSpace(code) != "" && utf8.RuneCountInString(code) <= 64 && !strings.ContainsFunc(code, unicode.IsControl)
}

func (s Service) Part(ctx context.Context, scope kernel.OrgScope, actor Actor, member, code string) (PartBalance, error) {
	if !s.ready() {
		return PartBalance{}, ErrUnavailable
	}
	if code != "" && !ValidPartCode(code) {
		return PartBalance{}, ErrInvalid
	}
	return s.Repository.Part(ctx, scope, actor, member, code)
}
