//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbstationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	profileadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	profileapplication "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
)

const (
	// The station that pays is the last one of every tie, so a gain shows.
	payingStation = "a0000000-0000-4000-8000-000000000002"
	freeStation   = "a0000000-0000-4000-8000-000000000001"
	payingAccount = "20000000-0000-4000-8000-0000000000a1"
)

// neutralSeed gives both stations the same official prices and the same
// comments, and one of them an operator.
const neutralSeed = `
INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row) VALUES
 ('d0000000-0000-4000-8000-000000000011', 'c0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000002', 'GASOLINE_REGULAR', 'L', 6190, '6,19', '2026-01-06', 5),
 ('d0000000-0000-4000-8000-000000000012', 'c0000000-0000-4000-8000-000000000002', 'a0000000-0000-4000-8000-000000000002', 'ETHANOL', 'L', 4190, '4,19', '2026-01-13', 5);
INSERT INTO map_generations(id,generation_key,format,product_class,visibility,profile_id,profile_sha256,rights_sha256,source_revision,assertions_sha256,content_sha256,input_count,accepted_count,duplicate_count,quarantined_count,status,activated_at)
 VALUES ('40000000-0000-4000-8000-000000000001','synthetic','abastevo.map-prepared-v1','PUBLIC_OVERLAY','PUBLIC','test',repeat('a',64),repeat('b',64),'test',repeat('c',64),repeat('d',64),2,2,0,0,'ACTIVE',now());
INSERT INTO map_assertions(generation_id,assertion_id,source,kind,name,station_id,latitude_deg,longitude_deg,point,quality,services,clocks,rights,capabilities,assertion_sha256)
 SELECT '40000000-0000-4000-8000-000000000001',id,'ANP','FUEL_STATION',display_name,id,-12.54,-55.71,current_point,'reviewed','{}','{}','{}','{"pin_eligible":true}',repeat('e',64) FROM directory_stations WHERE current_point IS NOT NULL;
INSERT INTO accounts (id, alias, status) VALUES ('20000000-0000-4000-8000-0000000000a1', 'representante', 'active');
INSERT INTO station_operator_revisions(id,station_id,cnpj,source) VALUES (gen_random_uuid(),'a0000000-0000-4000-8000-000000000002','11222333000262','registry');
INSERT INTO station_profiles(station_id,policy_version) VALUES ('a0000000-0000-4000-8000-000000000001','profile-v1'),('a0000000-0000-4000-8000-000000000002','profile-v1');
`

// neutralReads are the public answers that hold an order, a count, a mean, a
// confidence or an opinion about one of the two stations.
var neutralReads = []string{
	"/v1/stations?state=MT&municipality_code=5107925",
	"/v1/stations?q=posto",
	"/v1/stations/nearby?lat=-12.54&lon=-55.715&radius_m=3000",
	"/v1/map/assertions?min_lat=-13&min_lon=-56&max_lat=-12&max_lon=-55&source=ANP",
	"/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC",
	"/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=AREA_MEAN&group_by=STATE&sort=ASC",
	"/v1/public/fuel-prices?fuel=gasolina&city=5107925",
	"/v1/community/summary?state=MT&municipality_code=5107925",
	"/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR",
	"/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR&sort=cheapest",
	"/v1/stations/" + payingStation, "/v1/stations/" + freeStation,
	"/v1/stations/" + payingStation + "/prices", "/v1/stations/" + freeStation + "/prices",
	"/v1/stations/" + payingStation + "/prices?fuel_product=GASOLINE_REGULAR", "/v1/stations/" + freeStation + "/prices?fuel_product=GASOLINE_REGULAR",
	"/v1/stations/" + payingStation + "/official-prices", "/v1/stations/" + freeStation + "/official-prices",
	"/v1/feedback/ratings/stats?station_id=" + payingStation + "&product=GASOLINE_REGULAR", "/v1/feedback/ratings/stats?station_id=" + freeStation + "&product=GASOLINE_REGULAR",
	"/v1/feedback/comments?product=GASOLINE_REGULAR&station_id=" + payingStation, "/v1/feedback/comments?product=GASOLINE_REGULAR&station_id=" + freeStation,
}

// withoutRecomputeCount takes off how many times the worker computed a price.
func withoutRecomputeCount(value any) any {
	switch v := value.(type) {
	case map[string]any:
		delete(v, "version")
		delete(v, "projection_version")
		for _, item := range v {
			withoutRecomputeCount(item)
		}
	case []any:
		for _, item := range v {
			withoutRecomputeCount(item)
		}
	}
	return value
}

// VAL-33, B-BR-EMP-596, BR-STN-002: two stations with the same official and
// community prices keep the same place, confidence and figures in every public
// answer when one of them gets a representative, a paid plan, an announced
// price below everybody and a promotion, and again when it loses them.
func TestPayingStationGainsNoRank(t *testing.T) {
	ctx := t.Context()
	dsn, owner := migratedDatabase(t, "api_neutral")
	seed := strings.Replace(expectedReadsSeed, "6290, '6,29'", "6090, '6,09'", 1)
	if _, err := owner.Exec(ctx, seed+neutralSeed); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	community, trust := communityadapters.NewStore(pool), trustadapters.NewStore(pool)
	at, keys := time.Now().UTC().Truncate(time.Second).Add(-time.Hour), []domain.PriceKey{}
	for n, station := range []string{payingStation, freeStation} {

		for person := range 3 {
			obs, _, err := domain.NewObservation(domain.Params{ID: fmt.Sprintf("d1000000-0000-4000-8000-%012d", 10*n+person+1), ContributorRef: fmt.Sprintf("person-%d", person),
				ClientSubmissionID: fmt.Sprintf("%d-%d", n, person), StationID: station, Product: "GASOLINE_REGULAR", Unit: "L", AmountMilli: 6050, RawText: "6,05", ConditionKind: "STANDARD", ReceivedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := community.Submit(ctx, obs, func(context.Context, pgx.Tx, string, []byte, string) error { return nil }); err != nil {
				t.Fatal(err)
			}
			claim, err := domain.ClaimValidation(obs, domain.StateReceived, "synthetic-job", domain.ActorWorker, at, 1)
			if err != nil {
				t.Fatal(err)
			}
			admit, err := domain.Admit(obs, domain.StateValidating, domain.ActorWorker, at, 2)
			if err != nil {
				t.Fatal(err)
			}
			if person == 0 {
				keys = append(keys, domain.PriceKey{StationID: station, Product: obs.Product, Unit: obs.Unit, ConditionKind: obs.ConditionKind, Qualifier: obs.QualifierKey})
			}
			for _, decision := range []domain.Decision{claim, admit} {
				if err := community.RecordDecision(ctx, decision); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	// The worker computes the community price of both stations again and a new
	// process, without anything in memory, answers.
	read := func(h apiHarness, path string) any {
		t.Helper()
		response, raw := probe(t, h, http.MethodGet, path, nil)
		var body any
		if response.StatusCode != http.StatusOK || json.Unmarshal(raw, &body) != nil {
			t.Error(path, response.StatusCode, string(raw))
		}
		return withoutRecomputeCount(comparableBody(body))
	}
	answers := func() (apiHarness, map[string]any) {
		t.Helper()
		ports := communityapp.RecomputePorts{Clock: func() time.Time { return at.Add(time.Minute) }, Store: community, Anchors: community.EligibleAnchors, Confirmations: community.ConfirmationsForAnchors,
			Tiers: func(ctx context.Context, refs []string) (map[string]string, error) {
				out := map[string]string{}
				for _, ref := range refs {
					tier, err := trust.Tier(ctx, ref)
					if err != nil {
						return nil, err
					}
					out[ref] = tier
				}
				return out, nil
			},
			Photo: func(context.Context, domain.Observation) (communityapp.PhotoInfo, error) {
				return communityapp.PhotoInfo{}, nil
			},
			Moderation: func(context.Context, domain.PriceKey) (bool, error) { return false, nil }}
		for _, key := range keys {
			if got, err := communityapp.RecomputeKey(ctx, ports, key); err != nil || got.AmountMilli != 6050 {
				t.Fatal("community price", got, err)
			}
		}
		h, _ := startAPIProcess(t, dsn)
		out := map[string]any{}
		for _, path := range neutralReads {
			out[path] = read(h, path)
		}
		return h, out
	}
	announced := func(h apiHarness, station string) []any {
		t.Helper()
		body := read(h, "/v1/stations/"+station+"/announced-prices").(map[string]any)
		if body["source"] != "STATION_ANNOUNCED" {
			t.Fatal("source of an announced price", body)
		}
		return body["announced_prices"].([]any)
	}
	same := func(when string, want, got map[string]any) {
		t.Helper()
		for _, path := range neutralReads {
			if !reflect.DeepEqual(want[path], got[path]) {
				before, _ := json.Marshal(want[path])
				after, _ := json.Marshal(got[path])
				t.Errorf("%s: %s\n before %s\n  after %s", when, path, before, after)
			}
		}
	}

	h, free := answers()
	text, _ := json.Marshal(free)
	for _, seen := range []string{"6050", "6090", payingStation, freeStation} {
		if !strings.Contains(string(text), seen) {
			t.Fatal("the answers do not hold", seen)
		}
	}
	if len(announced(h, payingStation)) != 0 {
		t.Fatal("an announced price before the announcement")
	}

	commerce := profileadapters.CommerceStore{Q: dbstationprofile.New(pool)}
	from := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	price, err := commerce.InsertAnnouncedPrice(ctx, payingStation, "00000000-0000-4000-8000-0000000000b1", profileapplication.StoredAnnouncedPrice{AuthorAccountID: payingAccount,
		Product: "GASOLINE_REGULAR", Unit: "L", PriceMilliBRL: 5990, Conditions: "Pix", ValidFrom: from, ValidUntil: from.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	promotion, err := commerce.InsertPromotion(ctx, payingStation, "00000000-0000-4000-8000-0000000000b2", profileapplication.StoredPromotion{AuthorAccountID: payingAccount,
		Label: "Semana", Description: "Promocao sintetica", ValidFrom: from, ValidUntil: from.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `
INSERT INTO profile_claims(id,account_id,station_id,role,state) VALUES ('30000000-0000-4000-8000-000000000001','`+payingAccount+`','`+payingStation+`','administrator','approved');
INSERT INTO claim_decisions(id,claim_id,reviewer,decision,policy_version) VALUES ('30000000-0000-4000-8000-000000000002','30000000-0000-4000-8000-000000000001','synthetic','approved','profile-v1');
INSERT INTO representation_grants(id,account_id,station_id,operator_cnpj,role,scopes,claim_id,decision_id) VALUES ('30000000-0000-4000-8000-000000000003','`+payingAccount+`','`+payingStation+`','11222333000262','administrator','price.publish','30000000-0000-4000-8000-000000000001','30000000-0000-4000-8000-000000000002');
INSERT INTO entitlement_grants(id,account_id,tier,policy_version,state,start_at,reason) VALUES ('30000000-0000-4000-8000-000000000004','`+payingAccount+`','PRO',1,'ACTIVE',now(),'synthetic paid plan');`); err != nil {
		t.Fatal(err)
	}
	h, paying := answers()
	same("the station pays", free, paying)
	shown := announced(h, payingStation)
	if len(shown) != 1 || len(announced(h, freeStation)) != 0 {
		t.Fatal("announced prices", shown)
	}
	if one := shown[0].(map[string]any); one["price_milli_brl"] != float64(5990) || one["conditions"] != "Pix" || one["valid_until"] == "" || one["display_state"] != "ACTIVE" {
		t.Fatal("announced price", one)
	}

	if _, err := commerce.WithdrawAnnouncedPrice(ctx, payingStation, price.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := commerce.WithdrawPromotion(ctx, payingStation, promotion.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE entitlement_grants SET state='REVOKED',revoked_at=now(),revoke_reason='synthetic end of plan';UPDATE representation_grants SET status='revoked',valid_to=now()`); err != nil {
		t.Fatal(err)
	}
	_, ended := answers()
	same("the plan ended", free, ended)
}
