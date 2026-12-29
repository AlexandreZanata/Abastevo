package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/accountant"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

// LedgerReadPolicy is the right to read figures of the journal without posting
// to it (B-BR-FIS-250).
func LedgerReadPolicy() access.Policy {
	return access.Policy{Permission: "fiscal.ledger.read", Capability: "organizations", Effect: access.Read}
}

// IncomeQuery names the first and the last month, both included.
type IncomeQuery struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type IncomeMonth struct {
	Month string `json:"month"`
	accountant.Result
}

// IncomeStatement is the management result of up to twelve months at one
// cutoff (B-BR-FIS-257). AsOf is the last recorded fact, and the epoch when
// the company recorded none.
type IncomeStatement struct {
	AsOf   time.Time         `json:"as_of"`
	From   string            `json:"from"`
	To     string            `json:"to"`
	Months []IncomeMonth     `json:"months"`
	Total  accountant.Result `json:"total"`
}

// Ageing splits what is open by the age of its due date (B-BR-FIS-258).
type Ageing struct {
	AsOf       time.Time       `json:"as_of"`
	Today      string          `json:"today"`
	Receivable accountant.Side `json:"receivable"`
	Payable    accountant.Side `json:"payable"`
}

// Accountant is read only. Files of the same figures leave through the export
// job of the company.
type Accountant interface {
	IncomeStatement(context.Context, Principal, IncomeQuery) (IncomeStatement, error)
	Ageing(context.Context, Principal) (Ageing, error)
}
