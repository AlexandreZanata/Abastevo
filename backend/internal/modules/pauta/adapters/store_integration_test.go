//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type editorialPlan struct {
	app.Billing
	state plan.Status
}

func (p *editorialPlan) LockedStatus(context.Context, pgx.Tx, string) (plan.Status, error) {
	return p.state, nil
}

func TestEditorialSelectionWithPublishedSurvey(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	role, key := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, key, 8)
	defer pool.Close()
	const owner = "c0000000-0000-4000-8000-000000000362"
	const revision = "f0000000-0000-4000-8000-000000000002"
	const seed = `
INSERT INTO accounts(id,alias,status) VALUES ('c0000000-0000-4000-8000-000000000362','pauta362','active');
INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status)
VALUES ('f0000000-0000-4000-8000-000000000001','https://www.gov.br/anp/synthetic.xlsx',repeat('f',64),'synthetic','completed');
INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status) VALUES
 ('f0000000-0000-4000-8000-000000000002','f0000000-0000-4000-8000-000000000001','2026-12-13','2026-12-19',now(),'published');
INSERT INTO official_current_revisions(survey_start,survey_end,revision_id)
VALUES ('2026-12-13','2026-12-19','f0000000-0000-4000-8000-000000000002');
WITH sample AS (
 INSERT INTO directory_stations(id,display_name,municipality_code,state)
 SELECT gen_random_uuid(),'synthetic',code,'MT'
 FROM unnest(ARRAY['5103403','5108402','5107602','5100250','5102504']) code CROSS JOIN generate_series(1,5) n
 WHERE code<>'5102504' OR n<5 RETURNING id
)
INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
SELECT gen_random_uuid(),'f0000000-0000-4000-8000-000000000002',id,'GASOLINE_REGULAR','L',6590,'synthetic','2026-12-18',row_number() over() FROM sample;
INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
SELECT gen_random_uuid(),'f0000000-0000-4000-8000-000000000002',id,'GASOLINE_REGULAR','L',100,'synthetic','2026-12-15',100+row_number() over()
FROM directory_stations WHERE municipality_code='5103403';
-- The week before has a fifth seller in the city that has four this week, and
-- other prices everywhere. A row dated outside its own week is no sample.
INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status)
VALUES ('f0000000-0000-4000-8000-000000000003','https://www.gov.br/anp/earlier.xlsx',repeat('e',64),'synthetic','completed');
INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status) VALUES
 ('f0000000-0000-4000-8000-000000000004','f0000000-0000-4000-8000-000000000003','2026-12-06','2026-12-12',now(),'published');
INSERT INTO official_current_revisions(survey_start,survey_end,revision_id)
VALUES ('2026-12-06','2026-12-12','f0000000-0000-4000-8000-000000000004');
INSERT INTO directory_stations(id,display_name,municipality_code,state)
VALUES ('f0000000-0000-4000-8000-000000000005','synthetic','5102504','MT');
INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
SELECT gen_random_uuid(),'f0000000-0000-4000-8000-000000000004',id,'GASOLINE_REGULAR','L',9990,'synthetic','2026-12-11',row_number() over() FROM directory_stations;
INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
VALUES (gen_random_uuid(),'f0000000-0000-4000-8000-000000000002','f0000000-0000-4000-8000-000000000005','GASOLINE_REGULAR','L',6590,'synthetic','2026-12-21',900);`
	if _, err := f.Admin.Exec(ctx, seed); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC)
	p := &editorialPlan{state: plan.Status{Start: now.Add(-24 * time.Hour), End: now.AddDate(0, 1, 0)}}
	s := app.Service{Store: Store{Pool: pool, Live: true}, Billing: p, Now: func() time.Time { return now }}
	list, err := s.Catalog(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("catalog %v: %v", list, err)
	}
	for _, c := range list {
		if c.Count != 5 || c.Min != 6590 || c.Max != 6590 || c.Revision != revision || c.Start != "2026-12-13" || c.End != "2026-12-19" || c.ID == "5103403" && (c.Name != "Cuiabá" || c.URL != "https://abastevo.com.br/precos/gasolina-comum/mt/cuiaba/") {
			t.Fatal(c)
		}
	}
	// A delisted station is not in the sample (B-BR-D13): with four listed ones
	// left the city is not offered, until the fifth is active again.
	for _, step := range []struct {
		status string
		cities int
	}{{"suspended", 3}, {"active", 4}, {"revoked", 3}, {"active", 4}} {
		if _, err := f.Admin.Exec(ctx, `UPDATE directory_stations SET status=$1 WHERE id=(SELECT min(id::text)::uuid FROM directory_stations WHERE municipality_code='5108402')`, step.status); err != nil {
			t.Fatal(err)
		}
		fresh := app.Service{Store: s.Store, Billing: p, Now: s.Now}
		if list, err := fresh.Catalog(ctx); err != nil || len(list) != step.cities {
			t.Fatalf("catalog with a station %s: %v, %v", step.status, list, err)
		}
	}
	request := app.Request{City: "5103403", Revision: revision, Brand: "Rádio Centro", Liters: 50}
	if _, err = s.Edition(ctx, owner, request); !errors.Is(err, domain.ErrInactive) {
		t.Fatal(err)
	}
	p.state.Active = true
	stale := request
	stale.Revision = "old"
	if _, err = s.Edition(ctx, owner, stale); !errors.Is(err, domain.ErrScope) {
		t.Fatal(err)
	}
	_, selection, err := s.Status(ctx, owner)
	if err != nil || len(selection.Cities) != 0 {
		t.Fatalf("failed claim consumed slot %v %v", selection, err)
	}
	if _, err = s.Edition(ctx, owner, request); err != nil {
		t.Fatal(err)
	}
	changed := request
	changed.Brand = "Outra Marca"
	if _, err = s.Edition(ctx, owner, changed); !errors.Is(err, domain.ErrScope) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other := request
			other.City = []string{"5108402", "5107602", "5100250"}[i%3]
			_, e := s.Edition(ctx, owner, other)
			results <- e
		}()
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
		} else if !errors.Is(e, domain.ErrScope) {
			t.Fatal(e)
		}
	}
	_, selection, err = s.Status(ctx, owner)
	if wins != 4 || err != nil || len(selection.Cities) != 2 || selection.Cities[0] != request.City {
		t.Fatalf("%d winners %+v %v", wins, selection, err)
	}
	p.state.Start = now
	if _, err = s.Edition(ctx, owner, changed); err != nil {
		t.Fatal(err)
	}
	_, selection, err = s.Status(ctx, owner)
	if err != nil || len(selection.Cities) != 1 || selection.Brand != changed.Brand {
		t.Fatal(selection, err)
	}
	now = now.AddDate(0, 0, 15)
	if _, err = s.Edition(ctx, owner, changed); !errors.Is(err, domain.ErrScope) {
		t.Fatal("stale survey", err)
	}
	if _, err = pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM pauta_selections WHERE account_id=$1", owner).Scan(&count); err != nil || count != 0 {
		t.Fatal(fmt.Sprintf("selection persisted: %d, %v", count, err))
	}
}

// A Checkout completion can interleave with deletion after the earlier
// application-level cancellation check. The final transaction must refuse it.
func TestPautaAccountClosureRechecksRenewal(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	role, key := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, key, 4)
	defer pool.Close()
	const owner = "c0000000-0000-4000-8000-000000000364"
	const closeOwner = "UPDATE accounts SET status='deleted' WHERE id=$1"
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'pauta364','active')", owner); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM accounts WHERE id=$1 AND status='active' FOR SHARE", owner); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO pauta_checkouts(account_id,live,price,payment_link,subscription_digest,session_digest,customer_digest,initial_invoice_digest)
 VALUES ($1,true,'price','plink','sub','session','customer','invoice')`, owner); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, e := pool.Exec(ctx, closeOwner, owner); result <- e }()
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var blocked *pgconn.PgError
	if err = <-result; !errors.As(err, &blocked) || blocked.ConstraintName != "pauta_renewal_open" {
		t.Fatal("unresolved completion bypassed cancellation", err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO pauta_contracts VALUES ('sub','customer','price','active',false,1,1)"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, closeOwner, owner); !errors.As(err, &blocked) || blocked.ConstraintName != "pauta_renewal_open" {
		t.Fatal("active renewal", err)
	}
	if _, err = pool.Exec(ctx, "UPDATE pauta_contracts SET cancelling=true WHERE subscription_digest='sub'"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, closeOwner, owner); err != nil {
		t.Fatal(err)
	}
}
