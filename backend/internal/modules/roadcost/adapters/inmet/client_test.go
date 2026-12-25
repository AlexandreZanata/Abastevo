package inmet

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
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
	reading, err := Parse([]byte(document))
	alerts := reading.Alerts
	if err != nil || len(alerts) != 2 || reading.Unreadable != 2 {
		t.Fatalf("%+v %v", reading, err)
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

const (
	readable   = `{"id":%d,"descricao":"Tempestade","severidade":"Perigo","inicio":"2026-12-21 09:00","fim":"2026-12-21 10:00","geocodes":"1600105"}`
	closed     = `{"id":%d,"descricao":"Tempestade","severidade":"Perigo","inicio":"2026-12-21 09:00","fim":"2026-12-21 10:00","geocodes":"1600105","encerrado":true}`
	closedBare = `{"id":%d,"encerrado":true}`
	undated    = `{"id":%d,"descricao":"Tempestade","severidade":"Perigo","data_inicio":"2026-12-21","geocodes":"1600105"}`
	otherType  = `{"id":"A%d","descricao":"Tempestade","severidade":"Perigo","inicio":"2026-12-21 09:00","fim":"2026-12-21 10:00","geocodes":"1600105"}`
)

func documentOf(forms ...string) []byte {
	items := make([]string, len(forms))
	for i, form := range forms {
		items[i] = fmt.Sprintf(form, i+1)
	}
	return []byte(`{"hoje":[` + strings.Join(items, ",") + `],"futuro":[]}`)
}

// B-BR-ROAD-09: closed alerts are normal, unreadable ones are not.
func TestParseTellsClosedFromUnreadable(t *testing.T) {
	for name, c := range map[string]struct {
		body           []byte
		alerts, unread int
		changed        bool
	}{
		"no alert at all":        {body: documentOf()},
		"only closed":            {body: documentOf(closed, closed, closedBare)},
		"only without dates":     {body: documentOf(undated, undated), changed: true},
		"one without dates":      {body: documentOf(undated), changed: true},
		"another type of number": {body: documentOf(otherType, otherType, readable), changed: true},
		"most without dates":     {body: documentOf(undated, undated, readable, closed, closed), changed: true},
		"half without dates":     {body: documentOf(undated, readable), alerts: 1, unread: 1},
		"one of another type":    {body: documentOf(otherType, readable, readable), alerts: 2, unread: 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(c.body)
			if c.changed {
				if !errors.Is(err, ErrSource) || !strings.Contains(err.Error(), "unreadable") {
					t.Fatalf("error = %v, want the unreadable alerts told", err)
				}
				return
			}
			if err != nil || len(got.Alerts) != c.alerts || got.Unreadable != c.unread {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

func TestParseIgnoresKeysItDoesNotKnow(t *testing.T) {
	want, err := Parse([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{`"atualizado":"2026-12-21 09:00"`, `"total":4`, `"meta":{"fonte":"INMET"}`, `"ontem":[1,2]`} {
		got, err := Parse([]byte(strings.Replace(document, "{", "{"+extra+",", 1)))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v %v", extra, got, err)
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
	if reading, err := client.Active(context.Background()); err != nil || len(reading.Alerts) != 2 {
		t.Fatalf("%+v %v", reading, err)
	}
	for _, status = range []int{http.StatusInternalServerError, http.StatusFound} {
		if _, err := client.Active(context.Background()); !errors.Is(err, ErrSource) {
			t.Errorf("%d: %v", status, err)
		}
	}
}
