package application

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CodeWorkspace shows candidates from dated public tables (B-BR-FIS-269).
type CodeWorkspace interface {
	SearchCodes(context.Context, Principal, CodeQuery) (CodeCandidates, error)
}

const (
	CodeService = "NATIONAL_SERVICE"
	CodeNBS     = "NBS"
	CodeCity    = "IBGE_CITY"

	MaxCandidates = 20
	maxCodeQuery  = 80
)

// CodeQuery holds what the operator typed. It may repeat the text of a real
// service, so it never reaches a log.
type CodeQuery struct {
	productPrivate
	Table string `json:"table"`
	Query string `json:"query"`
}

func (q CodeQuery) Valid() bool {
	n := utf8.RuneCountInString(q.Query)
	return (q.Table == CodeService || q.Table == CodeNBS || q.Table == CodeCity) && utf8.ValidString(q.Query) &&
		n >= 2 && n <= maxCodeQuery && strings.TrimSpace(q.Query) == q.Query && strings.IndexFunc(q.Query, unicode.IsControl) < 0
}

type CodeCandidate struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// CodeCandidates is ordered by code. It carries no score, default or tax
// effect, so no candidate can be read as a recommendation.
type CodeCandidates struct {
	Table      string          `json:"table"`
	Edition    string          `json:"edition"`
	SourceHash string          `json:"source_sha256"`
	Currency   string          `json:"currency"`
	Candidates []CodeCandidate `json:"candidates"`
	More       bool            `json:"more"`
}
