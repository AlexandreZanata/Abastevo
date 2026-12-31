//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const alice = "aaaa-2222-aaaa"
const bob = "bbbb-3333-bbbb"
const aliceAccount = "aaaaaaaa-0000-4000-8000-00000000000a"

func upgrade(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	previous := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name >= "000308" {
			continue
		}
		data, err := dbmigrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	f := orgtest.NewWithMigrations(t, previous)
	var rolledBack bool
	// An existing account with multiple bound contributors gets just one
	// random pseudonym. A failed backfill must roll back its table and trigger.
	exec(t, f.Admin, `INSERT INTO accounts(id,alias,status)
 VALUES ('aaaaaaaa-0000-4000-8000-000000000099','synthetic-private','active');
 INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint)
 SELECT id, 'old-'||n, 'fp-'||n FROM accounts CROSS JOIN generate_series(1,2) n`)
	for _, name := range files {
		if name < "000308" || name >= "000309" {
			continue
		}
		data, err := dbmigrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(name, "000308") {
			data = append(data, []byte("\nSELECT 1/0;")...)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	if _, err := migratetest.Apply(ctx, f.AdminDSN, previous); err == nil {
		t.Fatal("injected backfill failure committed")
	}
	if err := f.Admin.QueryRow(ctx, "SELECT to_regclass('community_driver_aliases') IS NULL").Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("partial alias upgrade: %v", err)
	}
	// Build a conflict after CREATE TABLE and prove a rollback leaves no
	// table behind. Remove only this test's synthetic conflict and retry.
	exec(t, f.Admin, "CREATE INDEX community_driver_photo_cleanup ON accounts (status)")
	if _, err := migratetest.Apply(ctx, f.AdminDSN, dbmigrations.Files); err == nil {
		t.Fatal("upgrade unexpectedly succeeded")
	}
	if err := f.Admin.QueryRow(ctx, "SELECT to_regclass('community_driver_photos') IS NULL").Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("partial migration left behind: %v", err)
	}
	exec(t, f.Admin, "DROP INDEX community_driver_photo_cleanup")
	if versions, err := migratetest.Apply(ctx, f.AdminDSN, dbmigrations.Files); err != nil || len(versions) == 0 || versions[0] != "000309" {
		t.Fatalf("retry photo migration: %v %v", versions, err)
	}
	var valid bool
	if err := f.Admin.QueryRow(ctx, "SELECT count(*) = 1 AND bool_and(alias <> 'synthetic-private') FROM community_driver_aliases").Scan(&valid); err != nil || !valid {
		t.Fatalf("backfill: %v", err)
	}
	exec(t, f.Admin, "UPDATE accounts SET status='deleted' WHERE alias='synthetic-private'")
	if err := f.Admin.QueryRow(ctx, "SELECT NOT EXISTS(SELECT 1 FROM community_driver_aliases)").Scan(&valid); err != nil || !valid {
		t.Fatalf("forget alias: %v", err)
	}
	if versions, err := migratetest.Apply(ctx, f.AdminDSN, dbmigrations.Files); err != nil || len(versions) != 0 {
		t.Fatalf("replay: %v %v", versions, err)
	}
	cfg, err := pgxpool.ParseConfig(f.AdminDSN)
	if err != nil {
		t.Fatal("test pool configuration")
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Password = f.ProvisionScriptRole(t)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test runtime pool")
	}
	t.Cleanup(pool.Close)
	return f.Admin, pool
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

const fixtures = `
INSERT INTO accounts (id,alias,status) VALUES
 ('aaaaaaaa-0000-4000-8000-00000000000a','aaaa-2222-aaaa','active'),
 ('aaaaaaaa-0000-4000-8000-00000000000b','bbbb-3333-bbbb','active'),
 ('aaaaaaaa-0000-4000-8000-00000000000c','cccc-4444-cccc','suspended'),
 ('aaaaaaaa-0000-4000-8000-00000000000d','dddd-5555-dddd','deleted'),
 ('aaaaaaaa-0000-4000-8000-00000000000e','eeee-6666-eeee','active'),
 ('aaaaaaaa-0000-4000-8000-00000000000f','ffff-7777-ffff','active');
INSERT INTO identity_contributors(id,attribution_token,status)
 SELECT gen_random_uuid(), 'synthetic-' || left(alias,1), CASE left(alias,1) WHEN 'e' THEN 'blocked' ELSE 'active' END FROM accounts WHERE status<>'deleted' OR alias='dddd-5555-dddd';
INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint)
 SELECT a.id,i.id::text,i.attribution_token FROM accounts a JOIN identity_contributors i ON i.attribution_token='synthetic-'||left(a.alias,1);
-- Fix the synthetic pseudonyms for deterministic tie ordering while the
-- private aliases differ and must never enter a public response.
UPDATE community_driver_aliases p SET alias=a.alias FROM accounts a WHERE p.account_id=a.id;
UPDATE accounts SET alias='synthetic-private-' || alias;
-- Only a confirmed public name is shown; the login alias never is.
UPDATE accounts SET display_name='Alice Teste' WHERE id='aaaaaaaa-0000-4000-8000-00000000000a';
INSERT INTO directory_stations (id,display_name,state,municipality_code) VALUES
 ('11111111-0000-4000-8000-000000000001','A','MT','5103403'),
 ('11111111-0000-4000-8000-000000000002','B','MT','5108402'),
 ('11111111-0000-4000-8000-000000000003','C','SP','3550308');
INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,policy_version,hidden_at,deleted_at)
 SELECT gen_random_uuid(),'synthetic-'||author,seq::text,('11111111-0000-4000-8000-00000000000'||station)::uuid,
 'GASOLINE_REGULAR','L',5990,'STANDARD','','test', CASE WHEN seq=4 THEN now() END,CASE WHEN seq=5 THEN now() END
 FROM (VALUES ('a',1,1),('a',2,2),('a',3,3),('a',4,1),('a',5,1),('a',6,1),
 ('b',1,1),('c',1,1),('d',1,1),('e',1,1),('f',6,1)) p(author,seq,station);
INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
 SELECT gen_random_uuid(),id,seq,CASE WHEN seq=2 AND client_submission_id='6' THEN 'REJECTED' ELSE 'VALIDATED' END,'test'
 FROM community_observations CROSS JOIN generate_series(1,2) AS seq;`

type memoryPhotos struct {
	objects    sync.Map
	beforePut  func() error
	beforeGet  func()
	failDelete bool
}

func (m *memoryPhotos) Put(_ context.Context, key string, data []byte) error {
	if m.beforePut != nil {
		if err := m.beforePut(); err != nil {
			return err
		}
	}
	m.objects.Store(key, data)
	return nil
}
func (m *memoryPhotos) Get(_ context.Context, key string) ([]byte, error) {
	data, ok := m.objects.Load(key)
	if !ok {
		return nil, ErrStorage
	}
	if m.beforeGet != nil {
		m.beforeGet()
	}
	return data.([]byte), nil
}
func (m *memoryPhotos) Delete(_ context.Context, key string) error {
	if m.failDelete {
		return ErrStorage
	}
	m.objects.Delete(key)
	return nil
}

func TestDriverProfilesWithRuntimeGrants(t *testing.T) {
	ctx := t.Context()
	admin, pool := upgrade(t)
	exec(t, admin, fixtures)
	// A second device binding may neither replace the alias nor duplicate
	// existing observations. Exercise the trigger with the runtime grants.
	exec(t, pool, `INSERT INTO identity_contributors(id,status,attribution_token)
 VALUES ('aaaaaaaa-1111-4000-8000-000000000002','active','synthetic-extra');
 INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint)
 VALUES ('aaaaaaaa-0000-4000-8000-00000000000a','aaaaaaaa-1111-4000-8000-000000000002','synthetic-extra')`)
	photos := &memoryPhotos{}
	store := Store{Pool: pool, Photos: photos}
	owner := Owner{ID: aliceAccount, Guard: func(context.Context, pgx.Tx) error { return nil }}
	r := chi.NewRouter()
	Handler{Store: store, Authenticate: func(*http.Request, string, string) (Owner, error) { return owner, nil }}.RegisterRoutes(r)
	a := `{"public_alias":"aaaa-2222-aaaa","public_name":"Alice Teste","contributions":3,"has_photo":false}`
	b := `{"public_alias":"bbbb-3333-bbbb","public_name":null,"contributions":1,"has_photo":false}`
	for path, want := range map[string]string{
		"/ranking":                  `{"items":[` + a + "," + b + "]}",
		"/ranking?state=MT&limit=1": `{"items":[` + strings.Replace(a, ":3", ":2", 1) + "]}",
		"/ranking?state=MT&municipality_code=5103403": `{"items":[` + strings.Replace(a, ":3", ":1", 1) + "," + b + "]}",
		"/ranking?state=SP":                           `{"items":[` + strings.Replace(a, ":3", ":1", 1) + "]}",
		"/ranking?state=RJ":                           `{"items":[]}`,
		"/" + alice:                                   a, "/" + bob: b, "/ffff-7777-ffff": `{"public_alias":"ffff-7777-ffff","public_name":null,"contributions":0,"has_photo":false}`,
	} {
		if got := request(t, r, "GET", path, "", 200).Body.String(); got != want {
			t.Errorf("%s: %s want %s", path, got, want)
		}
	}
	for _, alias := range []string{"cccc-4444-cccc", "dddd-5555-dddd", "eeee-6666-eeee", aliceAccount} {
		request(t, r, "GET", "/"+alias, "", 404)
	}
	if got := request(t, r, "POST", "/me", "{"+session+"}", 200).Body.String(); got != a {
		t.Fatal(got)
	}
	var imageBytes bytes.Buffer
	if err := jpeg.Encode(&imageBytes, image.NewGray(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	img := imageBytes.Bytes()
	upload := "{" + session + `,"publish":true,"jpeg_base64":"` + base64.StdEncoding.EncodeToString(img) + `"}`
	request(t, r, "POST", "/me/photo", upload, 200)
	verify := func() {
		w := request(t, r, "GET", "/"+alice+"/photo", "", 200)
		if !bytes.Equal(w.Body.Bytes(), img) || w.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatal("photo mismatch")
		}
		request(t, r, "GET", "/"+bob+"/photo", "", 404)
	}
	verify()
	photos.beforePut = func() error { return ErrStorage }
	request(t, r, "POST", "/me/photo", upload, 503)
	verify()
	photos.beforePut = nil
	checks := 0
	revoked := Owner{ID: owner.ID, Guard: func(context.Context, pgx.Tx) error {
		checks++
		if checks > 1 {
			return ErrUnauthorized
		}
		return nil
	}}
	if _, err := store.Publish(ctx, revoked, img); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("key revocation: %v", err)
	}
	verify()
	started, resume := make(chan struct{}), make(chan struct{})
	photos.beforePut = func() error { close(started); <-resume; return nil }
	finished := make(chan error, 1)
	go func() { _, err := store.Publish(ctx, owner, img); finished <- err }()
	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("upload failed before transfer: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("transfer did not start")
	}
	request(t, r, "POST", "/me/photo/remove", "{"+session+"}", 200)
	close(resume)
	if err := <-finished; !errors.Is(err, ErrSuperseded) {
		t.Fatalf("late PUT: %v", err)
	}
	photos.beforePut = nil
	request(t, r, "GET", "/"+alice+"/photo", "", 404)
	request(t, r, "POST", "/me/photo", upload, 200)
	request(t, r, "POST", "/me/photo", upload, 200)
	verify()
	photos.beforeGet = func() {
		exec(t, pool, "UPDATE accounts SET status='deleted' WHERE alias='synthetic-private-aaaa-2222-aaaa'")
	}
	request(t, r, "GET", "/"+alice+"/photo", "", 404)
	request(t, r, "GET", "/"+alice, "", 404)
	if strings.Contains(request(t, r, "GET", "/ranking", "", 200).Body.String(), alice) {
		t.Fatal("deleted account still ranked")
	}
	photos.failDelete = true
	if err := store.Sweep(ctx); !errors.Is(err, ErrStorage) {
		t.Fatalf("storage outage: %v", err)
	}
	photos.failDelete = false
	exec(t, admin, "UPDATE community_driver_photos SET cleanup_after=now() WHERE state='retired'")
	errorsOut := make(chan error, 2)
	for range 2 {
		go func() { errorsOut <- store.Sweep(ctx) }()
	}
	for range 2 {
		if err := <-errorsOut; err != nil {
			t.Fatal(err)
		}
	}
	photos.objects.Range(func(_, _ any) bool { t.Error("object retained"); return false })
	var count int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM community_driver_photos").Scan(&count); err != nil || count != 0 {
		t.Fatalf("cleanup count %d: %v", count, err)
	}
}
