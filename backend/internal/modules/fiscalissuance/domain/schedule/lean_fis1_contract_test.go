package schedule

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanLine struct {
	Day    []int `json:"day"`
	Amount int64 `json:"amount"`
}

func leanDay(d []int) string { return fmt.Sprintf("%04d-%02d-%02d", d[0], d[1], d[2]) }

func leanLines(in []leanLine) []Line {
	if in == nil {
		return nil
	}
	lines := make([]Line, len(in))
	for i, l := range in {
		lines[i] = Line{DueDate: leanDay(l.Day), Amount: l.Amount}
	}
	return lines
}

func TestLeanContractFis1Plan(t *testing.T) {
	type in struct {
		Face  int64
		Lines []leanLine
	}
	leancontract.Replay(t, "fis1/schedule-plan", func(c in) bool {
		err := Validate(c.Face, leanLines(c.Lines))
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("unexpected refusal: %v", err)
		}
		return err == nil
	})
}

func TestLeanContractFis1Cover(t *testing.T) {
	type in struct {
		Face, Paid int64
		Corrected  bool
		Today      []int
		Lines      []leanLine
	}
	type out struct {
		Day   []int   `json:"day"`
		N     []int64 `json:"n"`
		State string  `json:"state"`
	}
	leancontract.Replay(t, "fis1/schedule-cover", func(c in) []out {
		got, err := Allocate(c.Face, c.Paid, c.Corrected, leanDay(c.Today), leanLines(c.Lines))
		if err != nil {
			if got != nil || !errors.Is(err, ErrUnavailable) {
				t.Errorf("unexpected refusal: %v, %v", got, err)
			}
			return nil
		}
		answer := []out{}
		for i, one := range got {
			if one.Number != i+1 {
				t.Errorf("line %d has the number %d", i+1, one.Number)
			}
			day := make([]int, 3)
			if _, err := fmt.Sscanf(one.DueDate, "%d-%d-%d", &day[0], &day[1], &day[2]); err != nil {
				t.Errorf("line %d: %v", i+1, err)
			}
			answer = append(answer, out{day, []int64{one.Amount, one.Paid, one.Balance}, one.State})
		}
		return answer
	})
}
