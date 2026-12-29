package application

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
)

// MovementFilter selects money recorded in a company month across all
// source accounts. Absent optional filters include both matching states.
type MovementFilter struct {
	Month     string `json:"month"`
	Status    string `json:"status,omitempty"`
	Method    string `json:"method,omitempty"`
	Direction string `json:"direction,omitempty"`

	EstablishmentID string `json:"establishment_id,omitempty"`
}

func (f MovementFilter) Start() (time.Time, bool) {
	month, err := time.Parse("2006-01", f.Month)
	return month, err == nil && month.Year() >= 2000 && month.Year() <= 2099 && ValidEstablishment(f.EstablishmentID, true) &&
		(f.Status == "" || f.Status == "PENDING") &&
		(f.Direction == "" || f.Direction == "IN" || f.Direction == "OUT") &&
		(f.Method == "" || cash.ValidMethod(f.Method))
}

type CashMovement struct {
	EntryID      string    `json:"entry_id"`
	EntryKind    string    `json:"entry_kind"`
	SKU          string    `json:"sku"`
	OriginDay    string    `json:"origin_day"`
	ReportingDay string    `json:"reporting_day"`
	Event        CashEvent `json:"event"`
}

type CashMovements struct {
	CashPage
	Month     string         `json:"month"`
	Items     []CashMovement `json:"items"`
	Inflow    string         `json:"inflow_centavos"`
	Outflow   string         `json:"outflow_centavos"`
	Net       string         `json:"net_centavos"`
	Unmatched int64          `json:"unmatched"`
}
