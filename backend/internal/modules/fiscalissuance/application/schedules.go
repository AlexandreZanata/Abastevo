package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/schedule"
)

type ScheduleInput struct {
	EntryID         string          `json:"entry_id"`
	RevisionOfTerms int64           `json:"schedule_revision"`
	Installments    []schedule.Line `json:"installments"`
}

type Terms struct {
	Item         CashItem               `json:"item"`
	Today        string                 `json:"today"`
	Revision     int64                  `json:"schedule_revision"`
	Installments []schedule.Installment `json:"installments"`
}

type AgendaItem struct {
	EntryID   string `json:"entry_id"`
	Kind      string `json:"kind"`
	SKU       string `json:"sku"`
	Direction string `json:"direction"`
	Number    int32  `json:"number"`
	DueDate   string `json:"due_date"`
	Balance   int64  `json:"balance_centavos"`
	State     string `json:"state"`
}

// AgendaQuery selects one period of one establishment or the company.
type AgendaQuery struct {
	Period          string `json:"period"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}

type AgendaPosition struct {
	AsOf                time.Time
	Today, Due, ID      string
	Number              int32
	Receivable, Payable string
}

type Agenda struct {
	Period     string         `json:"period"`
	Today      string         `json:"today"`
	Items      []AgendaItem   `json:"items"`
	Receivable string         `json:"receivable_centavos"`
	Payable    string         `json:"payable_centavos"`
	More       bool           `json:"more"`
	Cursor     string         `json:"next_cursor"`
	Next       AgendaPosition `json:"-"`
}

type ScheduleWorkspace interface {
	Terms(context.Context, Principal, string) (Terms, error)
	RecordSchedule(context.Context, Principal, string, int64, ScheduleInput) (bool, error)
	Agenda(context.Context, Principal, AgendaQuery, AgendaPosition) (Agenda, error)
}
