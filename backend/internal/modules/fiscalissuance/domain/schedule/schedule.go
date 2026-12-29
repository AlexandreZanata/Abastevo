// Package schedule validates Fiscal payment terms and derives their
// remaining installments from an account's net cash position.
package schedule

import (
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

var (
	ErrInvalid     = errors.New("fiscal schedule: invalid terms")
	ErrUnavailable = errors.New("fiscal schedule: inconsistent records")
)

type Line struct {
	DueDate string `json:"due_date"`
	Amount  int64  `json:"amount_centavos"`
}

type Installment struct {
	Number  int    `json:"number"`
	DueDate string `json:"due_date"`
	Amount  int64  `json:"amount_centavos"`
	Paid    int64  `json:"paid_centavos"`
	Balance int64  `json:"balance_centavos"`
	State   string `json:"state"`
}

func validDay(day string) bool {
	if len(day) != len(time.DateOnly) || day < "2000-01-01" || day > "2099-12-31" {
		return false
	}
	_, err := time.Parse(time.DateOnly, day)
	return err == nil
}

// Validate checks a proposed plan against the full original face. A present
// empty slice requests a clear. The caller checks eligibility and revisions.
func Validate(face int64, lines []Line) error {
	if face < 1 || face > ledger.MaxValueCentavos || lines == nil || len(lines) > 60 {
		return ErrInvalid
	}
	remaining, last := face, ""
	for _, line := range lines {
		// Subtract only after checking the bound, even for untrusted int64s.
		if line.Amount < 1 || line.Amount > remaining || !validDay(line.DueDate) || line.DueDate <= last {
			return ErrInvalid
		}
		remaining -= line.Amount
		last = line.DueDate
	}
	if len(lines) != 0 && remaining != 0 {
		return ErrInvalid
	}
	return nil
}

// Allocate applies net payments to the earliest due dates first. Today is
// the caller's frozen organization-local calendar day. Correcting the source
// leaves any refund on the cash account outside the cancelled schedule.
func Allocate(face, paid int64, corrected bool, today string, lines []Line) ([]Installment, error) {
	if lines == nil {
		lines = []Line{} // No plan has been recorded yet.
	}
	if paid < 0 || paid > face || !validDay(today) || Validate(face, lines) != nil {
		return nil, ErrUnavailable
	}
	out := make([]Installment, len(lines))
	for i, line := range lines {
		item := Installment{Number: i + 1, DueDate: line.DueDate, Amount: line.Amount}
		if corrected {
			item.State = "CANCELLED"
		} else {
			item.Paid = min(paid, line.Amount)
			paid -= item.Paid
			item.Balance = line.Amount - item.Paid
			switch {
			case item.Balance == 0:
				item.State = "PAID"
			case line.DueDate < today:
				item.State = "OVERDUE"
			case line.DueDate == today:
				item.State = "TODAY"
			default:
				item.State = "UPCOMING"
			}
		}
		out[i] = item
	}
	return out, nil
}
