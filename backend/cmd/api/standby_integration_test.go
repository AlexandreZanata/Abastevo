//go:build integration

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	adminstore "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	directoryapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters"
	qualityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
	qualitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/standbytest"
)

// splitSeed adds to expectedReadsSeed what the examples of split_reads.json
// name, so that every one of them reaches the last query of its route.
const splitSeed = `
INSERT INTO accounts (id, alias, status) VALUES ('20000000-0000-4000-8000-000000000001', 'leitor', 'active');
INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,confidence,anchor_received_at,expires_at,algorithm_version,policy_config_version)
 VALUES ('a0000000-0000-4000-8000-000000000001','GASOLINE_REGULAR','L','STANDARD','',6150,'AVAILABLE','HIGH',now(),now()+interval '1 day','test','test');
INSERT INTO station_announced_prices(id,station_id,fuel_product,unit,price_milli_brl,valid_from,valid_until,author_account_id,state)
 VALUES (gen_random_uuid(),'a0000000-0000-4000-8000-000000000001','ETHANOL','L',4090,now()-interval '1 day',now()+interval '1 day',gen_random_uuid(),'ACTIVE');
INSERT INTO station_promotions(id,station_id,label,description,valid_from,valid_until,author_account_id,state)
 VALUES (gen_random_uuid(),'a0000000-0000-4000-8000-000000000001','Semana','Promocao sintetica',now()-interval '1 day',now()+interval '1 day',gen_random_uuid(),'PUBLISHED');
INSERT INTO charging_batches(id,format,profile_id,source_revision,manifest_sha256,input_count,accepted_count)
 VALUES ('aaaaaaaa-1111-4111-8111-000000000001','charging-prepared-v1','ocm-br-20261021-v1','rev1',repeat('a',64),2,2),
        ('aaaaaaaa-1111-4111-8111-000000000002','charging-prepared-v1','charging-br-national-v1',repeat('1',64),repeat('1',64),1,1);
INSERT INTO charging_places(id,batch_id,entity_key,external_id,name,country,latitude,longitude,public_access,reported_points)
 VALUES ('bbbbbbbb-1111-4111-8111-000000000001','aaaaaaaa-1111-4111-8111-000000000001',repeat('b',64),'1','Posto A','BR','-23.5','-46.6','PUBLIC',2),
        ('bbbbbbbb-1111-4111-8111-000000000002','aaaaaaaa-1111-4111-8111-000000000001',repeat('c',64),'2','Posto B','BR','-23.5','-46.6','PUBLIC',2);
INSERT INTO charging_connection_groups(id,batch_id,place_id,entity_key,external_id,connector_code,raw_connector_code,current,power_w,reported_quantity)
 VALUES (gen_random_uuid(),'aaaaaaaa-1111-4111-8111-000000000001','bbbbbbbb-1111-4111-8111-000000000001',repeat('d',64),'1','TYPE2','25','AC',5000,1);
INSERT INTO map_generations(id,generation_key,format,product_class,visibility,profile_id,profile_sha256,rights_sha256,source_revision,assertions_sha256,content_sha256,input_count,accepted_count,duplicate_count,quarantined_count,status,activated_at)
 VALUES ('40000000-0000-4000-8000-000000000001','synthetic','abastevo.map-prepared-v1','PUBLIC_OVERLAY','PUBLIC','test',repeat('a',64),repeat('b',64),'test',repeat('c',64),repeat('d',64),2,2,0,0,'ACTIVE',now());
INSERT INTO map_assertions(generation_id,assertion_id,source,kind,name,station_id,latitude_deg,longitude_deg,point,quality,services,clocks,rights,capabilities,assertion_sha256)
 SELECT '40000000-0000-4000-8000-000000000001',id,'ANP','FUEL_STATION',display_name,id,-12.54,-55.71,current_point,'reviewed','{}','{}','{}','{"pin_eligible":true}',repeat('e',64) FROM directory_stations WHERE current_point IS NOT NULL;
INSERT INTO station_operator_revisions(id,station_id,cnpj,source) VALUES (gen_random_uuid(),'a0000000-0000-4000-8000-000000000001','11222333000181','registry');
INSERT INTO station_profiles(station_id,policy_version) VALUES ('a0000000-0000-4000-8000-000000000001','profile-v1') ON CONFLICT DO NOTHING;
INSERT INTO forum_posts (id, kind, category, title, excerpt, body_text, source_id, publication_state, visibility, first_publication_seq, first_published_at, comments_enabled, revision)
 SELECT '10000000-0000-4000-8000-000000000001', 'EDITORIAL', 'FUELS', 'Etanol ou gasolina', 'Resumo', 'Texto', id, 'PUBLISHED', 'VISIBLE', 1, now(), true, 1 FROM forum_sources WHERE kind = 'ABASTEVO' LIMIT 1;
`

func seedSplitReads(t *testing.T, dsn string) {
	t.Helper()
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%.80s: %v", sql, err)
		}
	}
	exec(expectedReadsSeed)
	exec(splitSeed)
	const catalog = "aaaaaaaa-1111-4111-8111-000000000002"
	data, notice := "{\"name\":\"Synthetic\",\"id\":1}\n", `{"license":"ODbL-1.0"}`
	hash := func(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }
	exec(`INSERT INTO charging_catalog_generations(batch_id,rights_sha256,offer_sha256,uf_counts) VALUES($1,repeat('a',64),$2,'{"SP":1}')`, catalog, hash(data))
	for kind, raw := range map[string]string{"data": data, "notice": notice} {
		exec("INSERT INTO charging_catalog_offer_artifacts VALUES($1,$2,$3,$4)", catalog, kind, hash(raw), len(raw))
		exec("INSERT INTO charging_catalog_offer_chunks VALUES($1,$2,0,$3)", catalog, kind, []byte(raw))
	}
	exec("INSERT INTO charging_catalog_activations(batch_id) VALUES($1)", catalog)

	ids := 0
	next := func() (string, error) { ids++; return fmt.Sprintf("eeeeeeee-6666-4666-8666-%012d", ids), nil }
	publisher := quality.NewPublisher(pool)
	resources := func(address string) []qualityapp.Resource {
		return []qualityapp.Resource{{URL: address, SHA256: strings.Repeat("a", 64), Bytes: 10}}
	}
	assay := qualityapp.AssayInput{SampleRef: "S-1", AssayRef: "ASPECTO", SourceCNPJ: "11222333000181", ObservedOn: "2026-09-04", Fuel: "ETHANOL",
		ResultText: "92,6", Unit: "%", Conformity: "CONFORMING", EvidenceRef: "f#S-1#ASPECTO", Fingerprint: strings.Repeat("c", 64)}
	second := assay
	second.AssayRef, second.EvidenceRef, second.Fingerprint = "DESTILACAO", "f#S-1#DESTILACAO", strings.Repeat("d", 64)
	if _, err := publisher.Publish(ctx, qualityapp.Input{Source: "pmqc", Stream: "pmqc-assay-v1", Edition: "2026-09",
		Resources: resources("https://www.gov.br/anp/pmqc_2026_09.zip"), Counts: qualitydomain.Counts{Input: 2, Accepted: 2}, ManifestHash: strings.Repeat("b", 64),
		Assays: []qualityapp.AssayInput{assay, second},
		Links:  []qualityapp.LinkInput{{RecordKey: "pmqc-assay-v1:S-1", StationID: "a0000000-0000-4000-8000-000000000001", Automatic: true, Reason: "exact cnpj", Active: true}},
	}, next); err != nil {
		t.Fatal(err)
	}
	inspection := qualityapp.EnforcementSourceRecord{SourceCNPJ: "11222333000181", SubjectKind: "company-shaped", UF: "MT", Municipality: "CIDADE MODELO", Segment: "Revenda de Combustíveis",
		DocumentDate: "2026-10-04", DocumentNumber: "DOC-1", Procedure: "Procedimento sintético", Result: "Resultado um", EvidenceRef: "synthetic.xlsx#row:2"}
	inspection.Fingerprint = inspection.ContentHash()
	inspection.RecordKey = "enforcement-source:" + inspection.Fingerprint
	records := []qualityapp.EnforcementSourceRecord{inspection}
	const station, today = "a0000000-0000-4000-8000-000000000001", "2026-10-22"
	decisions, err := quality.PlanEnforcementCompanyAssociations(ctx, records, today, func(context.Context, []string) (qualityapp.CompanyIdentitySnapshot, error) {
		return qualityapp.CompanyIdentitySnapshot{Evidence: []qualitydomain.IdentityEvidence{{CNPJ: inspection.SourceCNPJ, StationID: station, Current: true, StationActive: true}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := directory.NewSourceIdentityReader(pool)
	guarded := publisher.WithCompanyGuard(func(ctx context.Context, tx pgx.Tx, bindings []qualityapp.CompanyBinding) error {
		expected := make([]directoryapp.SourceBinding, 0, len(bindings))
		for _, b := range bindings {
			expected = append(expected, directoryapp.SourceBinding{CNPJ: b.CNPJ, StationID: b.StationID})
		}
		return identity.Guard(ctx, tx, expected)
	})
	if _, err := guarded.PublishEnforcementSource(ctx, qualityapp.EnforcementSourceInput{
		Context:   qualityapp.EnforcementSourceContext{Profile: qualityapp.EnforcementSourceProfile, SourceFile: "synthetic.xlsx", DateSystem: "EXCEL_1900", FirstDocumentDay: "2026-10-04", LastDocumentDay: "2026-10-04"},
		Resources: resources("https://www.gov.br/synthetic.xlsx"), Counts: qualitydomain.Counts{Input: 1, Accepted: 1}, ManifestHash: strings.Repeat("f", 64), Records: records,
		CompanyAssociations: &qualityapp.CompanyAssociationInput{PolicyVersion: qualitydomain.CompanyObservationPolicyVersion, DecisionDay: today, Decisions: decisions},
	}, next); err != nil {
		t.Fatal(err)
	}
}

// weatherRead is the one split read that asks another site and no database.
const weatherRead = "/v1/road-costs/weather-alerts"

// replayLimit replaces the ten minutes of production in these processes. The
// primary commits twice a second, so only a stopped replay gets this old.
const replayLimit = 8 * time.Second

// One API process beside a real standby through its whole life: it answers the
// split reads like the process of the primary, refuses writes as an outage,
// stops being ready when its copy is incomplete or old, survives the loss of
// its connections and becomes a normal process when the standby is promoted.
func TestAnAPIBesideAStandby(t *testing.T) {
	pair := standbytest.Start(t)
	if _, err := migrate.Apply(t.Context(), pair.Primary, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	seedSplitReads(t, pair.Primary)
	connect := func(dsn string) *pgxpool.Pool {
		t.Helper()
		pool, err := pgxpool.New(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		return pool
	}
	primary, standby := connect(pair.Primary), connect(pair.Standby)
	if _, err := primary.Exec(t.Context(), "CREATE TABLE test_heartbeat(at timestamptz)"); err != nil {
		t.Fatal(err)
	}
	beating, stopBeating := context.WithCancel(t.Context())
	defer stopBeating()
	go func() {
		for beating.Err() == nil {
			_, _ = primary.Exec(beating, "INSERT INTO test_heartbeat VALUES(now())")
			time.Sleep(500 * time.Millisecond)
		}
	}()

	metrics, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	metricsAddr := metrics.Addr().String()
	metrics.Close()
	settings := []string{"ANPFUEL_SHUTDOWN_DRAIN_DELAY=0s", "ANPFUEL_FORUM_ENABLED=true", "ANPFUEL_COINS_ENABLED=true", "ANPFUEL_QUALITY_COMPANY_READS_ENABLED=true"}
	a, _ := startAPIProcess(t, pair.Primary, settings...)
	b, _ := startAPIProcess(t, pair.Standby, append(settings, "ANPFUEL_TEST_MAX_REPLAY_AGE="+replayLimit.String(), "ANPFUEL_METRICS_ADDR="+metricsAddr)...)
	a.becomesReady()
	b.becomesReady()
	t.Cleanup(func() {
		if t.Failed() {
			data, _ := os.ReadFile(b.log)
			t.Logf("warnings of the API beside the standby:\n%s", regexp.MustCompile(`(?m)^.*"level":"INFO".*\n`).ReplaceAll(data, nil))
		}
	})
	ready := func(h apiHarness) bool {
		t.Helper()
		response, _ := probe(t, h, http.MethodGet, "/health/ready", nil)
		return response.StatusCode == http.StatusOK
	}
	eventually := func(what string, limit time.Duration, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(limit); !done(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not in %v", what, limit)
			}
		}
	}
	metric := func(name string) float64 {
		t.Helper()
		response, err := http.Get("http://" + metricsAddr + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		match := regexp.MustCompile(`(?m)^` + name + ` (\S+)$`).FindSubmatch(raw)
		if match == nil {
			t.Fatalf("no metric %s", name)
		}
		value, err := strconv.ParseFloat(string(match[1]), 64)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	list := loadSplitReads(t)

	t.Run("answers every split read like the primary", func(t *testing.T) {
		pair.CatchUp(t)
		for _, split := range list.Either {
			for _, request := range split.Requests {
				if request == weatherRead {
					continue
				}
				for page := 1; request != "" && page <= 3; page++ {
					request = sameAnswer(t, a, b, request, http.StatusOK)
				}
			}
		}
		for request, status := range map[string]int{
			"/v1/stations?limit=0":                                                            http.StatusBadRequest,
			"/v1/stations/a0000000-0000-4000-8000-0000000000ff":                               http.StatusNotFound,
			"/v1/stations/by-cnpj/00000000000000":                                             http.StatusNotFound,
			"/v1/quality/actions?station_id=a0000000-0000-4000-8000-000000000001":             http.StatusBadRequest,
			"/v1/map/assertions?min_lat=0&min_lon=0&max_lat=80&max_lon=80&source=ANP&limit=1": http.StatusBadRequest,
		} {
			sameAnswer(t, a, b, request, status)
		}
	})

	// They lock what they read. When this fails because the standby answers,
	// the two paths can move to the split reads.
	t.Run("needs the primary for the enforcement stations", func(t *testing.T) {
		for _, request := range []string{"/v1/quality/enforcement/stations?state=MT", "/v1/quality/enforcement/stations/coverage"} {
			onPrimary, _ := probe(t, a, http.MethodGet, request, nil)
			onStandby, body := probe(t, b, http.MethodGet, request, nil)
			if onPrimary.StatusCode != http.StatusOK || onStandby.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("%s: primary %d, standby %d %s", request, onPrimary.StatusCode, onStandby.StatusCode, body)
			}
		}
	})

	// A person whom the primary knows: to refuse the session or the signature
	// itself would tell the app to forget it.
	newAccount := []byte(`{"username":"leitora"}`)
	key := a.enroll(newAPIKey(t))
	account := a.call(a.req(http.MethodPost, "/v1/accounts/keys", []byte(`{"username":"motorista"}`)), http.StatusCreated)
	login, _ := json.Marshal(map[string]any{"account_key": account["account_key"]})
	session := a.call(a.req(http.MethodPost, "/v1/accounts/keys/login", login), http.StatusOK)["session"].(map[string]any)
	refresh, _ := json.Marshal(map[string]any{"family_id": session["family_id"], "refresh_token": session["refresh_token"]})
	proof := map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]}
	wallet, _ := json.Marshal(proof)
	proof["installation_id"], proof["terms_version"] = "c0000000-0000-4000-8000-000000000001", coinsdomain.CurrentTermsVersion
	join, _ := json.Marshal(proof)
	t.Run("refuses writes as an outage", func(t *testing.T) {
		pair.CatchUp(t)
		signed := a.signed(key, http.MethodGet, "/v1/contributors/me/observations", nil)
		// B-BR-COIN-01: the 401 of a coins command would sign the driver out.
		joining := a.signed(key, http.MethodPost, "/v1/coins/join", join)
		pair.CatchUp(t)
		signed.URL.Host = strings.TrimPrefix(b.base, "http://")
		joining.URL.Host = signed.URL.Host
		for name, request := range map[string]*http.Request{
			"signed read":     signed,
			"coins join":      joining,
			"challenge":       b.req(http.MethodPost, "/v1/identity/challenges", []byte(`{"fingerprint":"`+key.fp+`","purpose":"SIGN"}`)),
			"new account":     b.req(http.MethodPost, "/v1/accounts/keys", newAccount),
			"login":           b.req(http.MethodPost, "/v1/accounts/keys/login", login),
			"session renewal": b.req(http.MethodPost, "/v1/accounts/sessions/refresh", refresh),
		} {
			response, err := b.client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("%s: %d %s", name, response.StatusCode, body)
			}
		}
	})

	// B-BR-BO-68: the reset has no route, only the ops command beside this API.
	t.Run("sends the second factor reset to the primary", func(t *testing.T) {
		if removed, err := adminstore.NewStore(standby).ResetSecondFactor(t.Context(), "", "synthetic reason"); removed || !errors.Is(err, admindomain.ErrReadOnlyCopy) {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
	})

	// B-BR-D14: the first answer too, because the copy may be late.
	t.Run("sends a station that comes back to the primary", func(t *testing.T) {
		in := directory.ReactivationRequest{StationID: "a0000000-0000-4000-8000-000000000001", Reason: "synthetic reason"}
		if _, err := directory.NewRepository(standby).ReactivateStation(t.Context(), in, nil); !errors.Is(err, directoryapp.ErrReadOnlyCopy) {
			t.Fatalf("err=%v", err)
		}
	})

	visits := func(pool *pgxpool.Pool) (count int64) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT coalesce(sum(count),0)::bigint FROM usage_daily_counts WHERE step='visit:guide'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	own, _ := url.Parse(pair.Standby)
	other, _ := url.Parse(pair.Primary)
	own.Host += "," + other.Host
	own.RawQuery += "&target_session_attrs=read-write"
	// counted starts an API beside the standby, serves n visits and stops it.
	counted := func(t *testing.T, n int) {
		t.Run("process", func(t *testing.T) {
			c, _ := startAPIProcess(t, pair.Standby, "ANPFUEL_SHUTDOWN_DRAIN_DELAY=0s", "ANPFUEL_USAGE_DATABASE_URL="+own.String())
			for range n {
				request := c.req(http.MethodPost, "/v1/usage/web", []byte(`{"event":"visit","page":"guide"}`))
				request.Header.Set("Origin", "https://abastevo.com.br")
				c.call(request, http.StatusNoContent)
			}
		})
	}
	t.Run("stores its usage counts on the primary", func(t *testing.T) {
		counted(t, 2)
		counted(t, 3)
		if got := visits(primary); got != 5 {
			t.Fatalf("%d visits on the primary, want 5", got)
		}
	})

	t.Run("is not ready while a migration is missing", func(t *testing.T) {
		var version, checksum string
		if err := primary.QueryRow(t.Context(), "DELETE FROM schema_migrations WHERE version=(SELECT max(version) FROM schema_migrations) RETURNING version, checksum").Scan(&version, &checksum); err != nil {
			t.Fatal(err)
		}
		eventually("not ready", 10*time.Second, func() bool { return !ready(b) })
		if !ready(a) {
			t.Error("the process of the primary is not ready either")
		}
		if _, err := primary.Exec(t.Context(), "INSERT INTO schema_migrations(version, checksum) VALUES($1,$2)", version, checksum); err != nil {
			t.Fatal(err)
		}
		eventually("ready with the migration", 10*time.Second, func() bool { return ready(b) })
	})

	t.Run("is not ready with an old copy", func(t *testing.T) {
		if role, age := metric("database_in_recovery"), metric("replica_replay_age_seconds"); role != 1 || age < 0 || age > replayLimit.Seconds() {
			t.Fatalf("standby metrics: role %v, age %v", role, age)
		}
		pair.Pause(t)
		eventually("not ready", 3*replayLimit, func() bool { return !ready(b) })
		if age := metric("replica_replay_age_seconds"); age < replayLimit.Seconds() {
			t.Errorf("not ready at an age of %v", age)
		}
		// Reads that arrive anyway get the old answer and not an error.
		if response, body := probe(t, b, http.MethodGet, "/v1/stations?q=alfa", nil); response.StatusCode != http.StatusOK {
			t.Errorf("read with an old copy: %d %s", response.StatusCode, body)
		}
		pair.Resume(t)
		eventually("ready again", 10*time.Second, func() bool { return ready(b) })
	})

	t.Run("recovers from the loss of its connections", func(t *testing.T) {
		pair.RestartStandby(t)
		eventually("ready", 15*time.Second, func() bool { return ready(b) })
		if response, body := probe(t, b, http.MethodGet, "/v1/stations?q=beta", nil); response.StatusCode != http.StatusOK {
			t.Errorf("read after the restart: %d %s", response.StatusCode, body)
		}
	})

	t.Run("becomes the process of a primary", func(t *testing.T) {
		pair.CatchUp(t)
		stopBeating()
		pair.Promote(t)
		created := b.call(b.req(http.MethodPost, "/v1/accounts/keys", newAccount), http.StatusCreated)
		if created["account_key"] == "" {
			t.Fatal("no account key")
		}
		b.call(b.signed(key, http.MethodGet, "/v1/contributors/me/observations", nil), http.StatusOK)
		// Abastevo Coins goes on with the switch and the terms of the first server.
		if coins := b.call(b.req(http.MethodPost, "/v1/coins/wallet", wallet), http.StatusOK); coins["enabled"] != true || coins["current_terms_version"] != coinsdomain.CurrentTermsVersion {
			t.Errorf("wallet after the promotion: %v", coins)
		}

		logged := func(text string) int {
			data, _ := os.ReadFile(b.log)
			return strings.Count(string(data), text)
		}
		eventually("listener", 20*time.Second, func() bool { return logged("forum stream listening") == 1 })
		if quiet := logged("forum stream standby"); quiet != 1 {
			t.Errorf("%d lines about the standby, want one", quiet)
		}
		live, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		request, _ := http.NewRequestWithContext(live, http.MethodGet, b.base+"/v1/forum/posts/10000000-0000-4000-8000-000000000001/stream", nil)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		lines := bufio.NewScanner(response.Body)
		for want := []string{"event: ready", "event: post_reactions"}; len(want) > 0; {
			if !lines.Scan() {
				t.Fatalf("the stream ended before %q: %v", want[0], lines.Err())
			}
			if lines.Text() != want[0] {
				continue
			}
			if want = want[1:]; len(want) == 1 {
				if _, err := standby.Exec(t.Context(), `INSERT INTO forum_post_reactions (post_id, account_id, value) VALUES ('10000000-0000-4000-8000-000000000001', '20000000-0000-4000-8000-000000000001', 1)`); err != nil {
					t.Fatal(err)
				}
			}
		}

		// The last replayed transaction gets old and means nothing any more.
		for end := time.Now().Add(replayLimit + 2*time.Second); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
			if !ready(b) {
				t.Fatal("not ready after the promotion")
			}
		}
		if role, age := metric("database_in_recovery"), metric("replica_replay_age_seconds"); role != 0 || age != 0 {
			t.Errorf("primary metrics: role %v, age %v", role, age)
		}
		before := visits(standby)
		counted(t, 1)
		if got := visits(standby); got != before+1 {
			t.Errorf("%d visits on the promoted server, want %d", got, before+1)
		}
	})
}

// sameAnswer asks both processes and returns the request of the next page,
// with the cursor of the primary, or nothing.
func sameAnswer(t *testing.T, a, b apiHarness, request string, status int) string {
	t.Helper()
	wanted, wantedBody := probe(t, a, http.MethodGet, request, nil)
	got, gotBody := probe(t, b, http.MethodGet, request, nil)
	if wanted.StatusCode != status || got.StatusCode != status {
		t.Errorf("%s: primary %d, standby %d, want %d: %.300s | %.300s", request, wanted.StatusCode, got.StatusCode, status, wantedBody, gotBody)
		return ""
	}
	for _, name := range []string{"Etag", "Cache-Control", "Content-Type"} {
		onPrimary, onStandby := wanted.Header.Get(name), got.Header.Get(name)
		// A tag of the whole body also covers generated_at, in seconds, so two
		// reads around the turn of a second differ. The bodies are compared below.
		ofWholeBody := name == "Etag" && onPrimary == httpapi.ETag(wantedBody) && onStandby == httpapi.ETag(gotBody)
		if onPrimary != onStandby && !ofWholeBody {
			t.Errorf("%s: %s %q on the primary, %q on the standby", request, name, onPrimary, onStandby)
		}
	}
	if !strings.HasPrefix(wanted.Header.Get("Content-Type"), "application/json") {
		if string(wantedBody) != string(gotBody) {
			t.Errorf("%s: different bytes", request)
		}
		return ""
	}
	var wantedJSON, gotJSON any
	if json.Unmarshal(wantedBody, &wantedJSON) != nil || json.Unmarshal(gotBody, &gotJSON) != nil {
		t.Fatalf("%s: not JSON", request)
	}
	cursor := ""
	if page, ok := wantedJSON.(map[string]any); ok {
		cursor, _ = page["next_cursor"].(string)
	}
	if !reflect.DeepEqual(comparableBody(wantedJSON), comparableBody(gotJSON)) {
		t.Errorf("%s:\n primary %.1000s\n standby %.1000s", request, wantedBody, gotBody)
	}
	if cursor == "" {
		return ""
	}
	base := regexp.MustCompile(`&cursor=[^&]*`).ReplaceAllString(request, "")
	return base + "&cursor=" + url.QueryEscape(cursor)
}
