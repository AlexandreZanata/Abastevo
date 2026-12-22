package inmet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

const document = `{"hoje":[
 {"id":56784,"descricao":"Chuvas Intensas","severidade":"Perigo Potencial","inicio":"2026-12-21 09:03","fim":"2026-12-21 23:59",
  "riscos":["Chuva entre 20 e 30 mm/h."],"instrucoes":"['Em caso de rajadas de vento: não se abrigue. ', \"Evite usar 'aparelhos'. \"]","geocodes":"1600105, 1600204,x","encerrado":false},
 {"id":2,"descricao":"Tempestade","severidade":"Outra","inicio":"2026-12-21 09:03","fim":"2026-12-21 23:59","geocodes":"1600105"},
 {"id":3,"descricao":"Tempestade","severidade":"Perigo","inicio":"2026-12-21 23:59","fim":"2026-12-21 09:00","geocodes":"1600105"},
 {"id":4,"descricao":"Tempestade","severidade":"Perigo","inicio":"2026-12-21 09:00","fim":"2026-12-21 10:00","geocodes":"1600105","encerrado":true}],
 "futuro":[{"id":56784,"descricao":"Chuvas Intensas","severidade":"Perigo Potencial","inicio":"2026-12-21 09:03","fim":"2026-12-21 23:59","geocodes":"1600105"},
 {"id":9,"descricao":"Tempestade","severidade":"Grande Perigo","inicio":"2026-12-22 00:00","fim":"2026-12-22 10:00","geocodes":"4106902"}]}`

func TestParseKeepsOnlyKnownAlerts(t *testing.T) {
	alerts, err := Parse([]byte(document))
	if err != nil || len(alerts) != 2 {
		t.Fatalf("%+v %v", alerts, err)
	}
	first := alerts[0]
	if first.ID != "56784" || first.Severity != "POTENTIAL_DANGER" || !slices.Equal(first.Municipalities, []string{"1600105", "1600204"}) {
		t.Errorf("%+v", first)
	}
	if want := time.Date(2026, 12, 21, 12, 3, 0, 0, time.UTC); !first.StartsAt.Equal(want) {
		t.Errorf("start %v", first.StartsAt)
	}
	if !slices.Equal(first.Instructions, []string{"Em caso de rajadas de vento: não se abrigue.", "Evite usar 'aparelhos'."}) {
		t.Errorf("%q", first.Instructions)
	}
	if alerts[1].Severity != "GREAT_DANGER" {
		t.Errorf("%+v", alerts[1])
	}
	for _, bad := range []string{"", "[]", `{"hoje":[]}`} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrSource) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestActiveRefusesErrorsAndRedirects(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusFound {
			http.Redirect(w, r, "/elsewhere", status)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(document))
	}))
	defer server.Close()
	client := New()
	client.URL = server.URL
	if alerts, err := client.Active(context.Background()); err != nil || len(alerts) != 2 {
		t.Fatalf("%d %v", len(alerts), err)
	}
	for _, status = range []int{http.StatusInternalServerError, http.StatusFound} {
		if _, err := client.Active(context.Background()); !errors.Is(err, ErrSource) {
			t.Errorf("%d: %v", status, err)
		}
	}
}
