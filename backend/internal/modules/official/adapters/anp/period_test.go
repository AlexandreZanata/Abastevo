package anp

import (
	"errors"
	"testing"
)

func TestPeriodComesFromTheSheetTitle(t *testing.T) {
	good := Sheet{Titles: []string{"SISTEMA DE LEVANTAMENTO DE PREÇOS", "INTERVALO DE TEMPO: SEMANAL", "PERÍODO: 13/12/2026 A 19/12/2026"}}
	start, end, err := good.Period()
	if err != nil || start.Format("2006-01-02") != "2026-12-13" || end.Format("2006-01-02") != "2026-12-19" {
		t.Fatalf("period = %s..%s, %v", start, end, err)
	}
	for name, titles := range map[string][]string{
		"no title":           nil,
		"other text":         {"PERÍODO: SEMANAL"},
		"a month":            {"PERÍODO: 01/12/2026 A 31/12/2026"},
		"starts on a Monday": {"PERÍODO: 14/12/2026 A 20/12/2026"},
		"backwards":          {"PERÍODO: 19/12/2026 A 13/12/2026"},
		"no such day":        {"PERÍODO: 31/02/2026 A 06/03/2026"},
	} {
		if _, _, err := (Sheet{Titles: titles}).Period(); !errors.Is(err, ErrNoPeriod) {
			t.Errorf("%s: %v, want ErrNoPeriod", name, err)
		}
	}
}
