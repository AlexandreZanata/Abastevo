//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/correction"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/intake"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

type ownerPlan struct {
	transactional
	t *testing.T
}

func (p ownerPlan) Query(ctx context.Context, q string, args ...any) (pgx.Rows, error) {
	var raw []byte
	if err := p.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+q, args...).Scan(&raw); err != nil {
		return nil, err
	}
	var plans []struct {
		Plan struct {
			Hit  int `json:"Shared Hit Blocks"`
			Read int `json:"Shared Read Blocks"`
		}
		Millis float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil {
		return nil, err
	}
	reads := plans[0].Plan.Hit + plans[0].Plan.Read
	p.t.Logf("owner page blocks=%d time=%.3f ms", reads, plans[0].Millis)
	if reads > 85 {
		p.t.Error("scanned a long prefix")
	}
	return p.transactional.Query(ctx, q, args...)
}

func TestOwnerPagesSeekPastTiesWithinAccount(t *testing.T) {
	service, s := freshIntake(t)
	ctx := t.Context()
	const a = "11111111-1111-4111-8111-111111111111"
	const b = "22222222-2222-4222-8222-222222222222"
	exec := func(sql string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO directory_stations(id,display_name) VALUES (gen_random_uuid(),'Fixture');
 INSERT INTO station_suggestions(id,account_id,client_submission_id,proposal)
 SELECT ('00000000-0000-4000-8000-' || lpad(n::text,12,'0'))::uuid,
 CASE WHEN n<=5000 THEN '` + a + `'::uuid ELSE '` + b + `'::uuid END,n::text,'{}'
 FROM generate_series(1,5001)n;
 INSERT INTO station_corrections(id,account_id,client_submission_id,station_id,field,proposed_value,status,decided_at)
 SELECT o.id,o.account_id,o.client_submission_id,s.id,'display_name','{}','cancelled',now() FROM station_suggestions o,directory_stations s;
 ANALYZE station_corrections; ANALYZE station_suggestions`)
	validator := func(_ context.Context, _, session string) (string, error) {
		switch session {
		case "one":
			return a, nil
		case "other":
			return b, nil
		}
		return "", errors.New("expired")
	}
	plan := ownerPlan{s.Pool, t}
	s.Q = directory.New(plan)
	r := chi.NewRouter()
	intake.Handler{Service: service, Sessions: validator}.RegisterRoutes(r)
	correction.Handler{Service: application.CorrectionService{Store: CorrectionStore{Pool: plan}}, Sessions: validator}.RegisterRoutes(r)
	id := func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
	for _, kind := range []string{"corrections", "suggestions"} {
		type page struct {
			Items []struct{ ID string }
			Next  string `json:"next_cursor"`
		}
		call := func(owner, cursor string, status int) page {
			t.Helper()
			data := map[string]string{"family_id": "family", "access_token": owner}
			if cursor != "" {
				data["cursor"] = cursor
			}
			raw, _ := json.Marshal(data)
			req := httptest.NewRequest("POST", "/v1/stations/"+kind+"/mine", strings.NewReader(string(raw)))
			req.Header.Set("Content-Type", "application/json")
			out := httptest.NewRecorder()
			r.ServeHTTP(out, req)
			if out.Code != status || out.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s status=%d headers=%v", kind, out.Code, out.Header())
			}
			var p page
			if err := json.Unmarshal(out.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			return p
		}
		first := call("one", "", 200)
		if len(first.Items) != 20 || first.Next != id(4981) {
			t.Fatalf("%s first page length=%d cursor=%q", kind, len(first.Items), first.Next)
		}
		if kind == "suggestions" {
			exec(`INSERT INTO station_suggestions(id,account_id,client_submission_id,proposal) VALUES(gen_random_uuid(),'` + a + `','new','{}')`)
		} else {
			exec(`INSERT INTO station_corrections(id,account_id,client_submission_id,station_id,field,proposed_value)
     SELECT gen_random_uuid(),'` + a + `','new',id,'display_name','{}' FROM directory_stations`)
		}
		second := call("one", first.Next, 200)
		if len(second.Items) != 20 || second.Items[0].ID != id(4980) {
			t.Fatal("changed continuation")
		}
		last := call("one", id(21), 200)
		if len(last.Items) != 20 || last.Items[19].ID != id(1) || last.Next != "" {
			t.Fatal("last page")
		}
		if other := call("other", first.Next, 200); len(other.Items) != 0 || other.Next != "" {
			t.Fatal("foreign cursor")
		}
		call("one", "bad", 400)
		call("expired", first.Next, 401)
	}
}
